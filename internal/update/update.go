// Package update 负责从 GitHub Releases 拉取版本清单、下载校验、停服替换与回滚。
// Win7 兼容要点：只用标准库 HTTPS，不依赖 Docker 或 PowerShell；替换 exe 由独立进程完成。
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"
	"saas_sys_win7/internal/store"
	"saas_sys_win7/internal/winservice"
)

// apiBase 是 GitHub API 地址，测试中可替换为本地 httptest 服务。
// 走 API 而不是网页下载地址：网页地址会跨域名重定向，Go 会剥掉 Authorization 头；
// API 的 asset 接口返回带签名的临时地址，不依赖请求头。
// 仓库已是公开仓库，匿名即可读取；token 只在两种场景下还有用：
// ① 匿名额度不够（每 IP 每小时 60 次）；② 公共源失效时回退到私有备份源。
var apiBase = "https://api.github.com/repos/18696114310/SaaS_Sys_Win7/releases/"

const (
	manifestAssetName = "release-manifest.json"
	acceptJSON        = "application/vnd.github+json"
	acceptOctet       = "application/octet-stream"
)

// ghAsset 是 GitHub release 附件的必要字段。
type ghAsset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ghRelease 是 GitHub latest release 响应的必要字段。
type ghRelease struct {
	TagName string    `json:"tag_name"`
	Assets  []ghAsset `json:"assets"`
}

// assetURL 在 release 中按文件名找附件的 API 地址。
func assetURL(rel *ghRelease, name string) (string, error) {
	for _, a := range rel.Assets {
		if a.Name == name && a.URL != "" {
			return a.URL, nil
		}
	}
	return "", fmt.Errorf("Release 中找不到附件 %s", name)
}

// authError 表示 GitHub 明确拒绝了本次请求的凭据（401/403，且不是频率超限）。
// 单独成类型，是为了支持"token 失效就退回匿名"——仓库已公开，匿名本来能读，
// 不该因为门店机器上留着一张过期卡片，就把"检查更新"整个锁死。
type authError struct {
	status int
	msg    string
}

func (e *authError) Error() string { return e.msg }

// isAuthError 判断错误是否属于凭据被拒。
func isAuthError(err error) bool {
	var ae *authError
	return errors.As(err, &ae)
}

// latestRelease 获取最新 Release 的附件列表。token 可为空。
// token 不空但被拒时，自动退回匿名重试一次；两次都失败才报错。
func latestRelease(token string) (*ghRelease, error) {
	rel, err := fetchRelease(token)
	if err == nil {
		return rel, nil
	}
	if strings.TrimSpace(token) != "" && isAuthError(err) {
		if rel, e := fetchRelease(""); e == nil {
			return rel, nil
		}
	}
	return nil, err
}

// fetchRelease 用给定 token（可空）请求 latest release 并解析。
func fetchRelease(token string) (*ghRelease, error) {
	data, err := fetch(apiBase+"latest", token, acceptJSON, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("拉取 Release 信息失败: %w", err)
	}
	var rel ghRelease
	if err := json.Unmarshal(data, &rel); err != nil {
		return nil, fmt.Errorf("解析 Release 信息失败: %w", err)
	}
	return &rel, nil
}

// Manifest 与 scripts/make-manifest.js 的输出字段一一对应。
type Manifest struct {
	Version     string `json:"version"`
	ExeName     string `json:"exe_name"`
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	PublishedAt string `json:"published_at"`
	MinWindows  string `json:"min_windows"`
	Notes       string `json:"notes"`
	Signature   string `json:"signature"`
}

// Latest 从 GitHub Releases 拉取最新发布清单。
func Latest(token string) (*Manifest, error) {
	rel, err := latestRelease(token)
	if err != nil {
		return nil, err
	}
	u, err := assetURL(rel, manifestAssetName)
	if err != nil {
		return nil, err
	}
	data, err := fetch(u, token, acceptOctet, 1<<20)
	if err != nil {
		return nil, fmt.Errorf("拉取发布清单失败: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析发布清单失败: %w", err)
	}
	if m.Version == "" || m.ExeName == "" || m.SHA256 == "" {
		return nil, fmt.Errorf("发布清单缺少版本、文件名或 SHA256")
	}
	if filepath.Base(m.ExeName) != m.ExeName || strings.ContainsAny(m.ExeName, `/\`) {
		return nil, fmt.Errorf("发布清单中的文件名非法: %s", m.ExeName)
	}
	sum := strings.ToLower(strings.TrimSpace(m.SHA256))
	if len(sum) != 64 {
		return nil, fmt.Errorf("发布清单中的 SHA256 长度非法")
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return nil, fmt.Errorf("发布清单中的 SHA256 格式非法: %w", err)
	}
	m.SHA256 = sum
	return &m, nil
}

// Download 下载 exe 到 updates 目录并校验 SHA256，返回临时文件路径。
func Download(m *Manifest, dataDir, token string) (string, error) {
	const maxSize = 100 << 20
	rel, err := latestRelease(token)
	if err != nil {
		return "", err
	}
	u, err := assetURL(rel, m.ExeName)
	if err != nil {
		return "", err
	}
	data, err := fetch(u, token, acceptOctet, maxSize)
	if err != nil && strings.TrimSpace(token) != "" && isAuthError(err) {
		// 与 latestRelease 一致：token 被拒时退回匿名下载。
		data, err = fetch(u, "", acceptOctet, maxSize)
	}
	if err != nil {
		return "", fmt.Errorf("下载新版本失败: %w", err)
	}
	if int64(len(data)) > maxSize {
		return "", fmt.Errorf("新版本文件超过 100MB，拒绝下载")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != m.SHA256 {
		return "", fmt.Errorf("SHA256 校验失败，已放弃替换")
	}
	if m.Size > 0 && m.Size != int64(len(data)) {
		return "", fmt.Errorf("文件大小与清单不符：清单 %d，实际 %d", m.Size, len(data))
	}
	dir := filepath.Join(dataDir, "updates")
	if err := os.MkdirAll(dir, 0777); err != nil {
		return "", fmt.Errorf("创建更新目录失败: %w", err)
	}
	tmp := filepath.Join(dir, fmt.Sprintf("%s-%s.tmp", strings.TrimSuffix(m.ExeName, ".exe"), m.Version))
	if err := os.WriteFile(tmp, data, 0755); err != nil {
		return "", fmt.Errorf("写入临时文件失败: %w", err)
	}
	return tmp, nil
}

// Compare 比较版本号，a 大于 b 返回 1，相等返回 0，小于返回 -1。
func Compare(a, b string) int {
	as, bs := versionParts(a), versionParts(b)
	n := len(as)
	if len(bs) > n {
		n = len(bs)
	}
	for i := 0; i < n; i++ {
		var x, y int
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		if x > y {
			return 1
		}
		if x < y {
			return -1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// Apply 在独立进程中执行替换：停服 → 备份旧 exe → 原子改名 → 启服 → 健康检查 → 失败回滚。
func Apply(tmp, target, addr string, cfg *config.Config, log *logx.Logger) (err error) {
	_ = winservice.Stop()
	stopped := false
	for i := 0; i < 30; i++ {
		st, e := winservice.Status()
		if e == nil && strings.EqualFold(st, "stopped") {
			stopped = true
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !stopped {
		return fmt.Errorf("服务未在 15 秒内停止，放弃替换 exe")
	}

	st, e := store.Open(cfg, log)
	if e != nil {
		return fmt.Errorf("打开数据库写升级状态失败: %w", e)
	}
	defer st.Close()
	defer func() {
		if err != nil {
			_ = st.SetState("upgrade_state", "failed:"+err.Error())
		} else {
			_ = st.SetState("upgrade_state", "done")
		}
	}()

	old := target + ".old"
	_ = os.Remove(old)
	if err = os.Rename(target, old); err != nil {
		_ = winservice.Start()
		return fmt.Errorf("备份旧 exe 失败: %w", err)
	}
	if err = os.Rename(tmp, target); err != nil {
		_ = os.Rename(old, target)
		_ = winservice.Start()
		return fmt.Errorf("替换 exe 失败: %w", err)
	}
	if err = winservice.Start(); err != nil {
		_ = os.Rename(old, target)
		_ = winservice.Start()
		return fmt.Errorf("启动新版本服务失败: %w", err)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	healthURL := "http://" + healthHost(addr) + "/health"
	healthy := false
	for i := 0; i < 30; i++ {
		resp, e := client.Get(healthURL)
		if e == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				healthy = true
				break
			}
		}
		time.Sleep(time.Second)
	}
	if !healthy {
		_ = winservice.Stop()
		time.Sleep(time.Second)
		_ = os.Remove(target)
		_ = os.Rename(old, target)
		_ = winservice.Start()
		return fmt.Errorf("新版本健康检查未通过，已回滚到旧版本")
	}
	return nil
}

func healthHost(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "127.0.0.1:8080"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "8080"
	}
	return net.JoinHostPort(host, port)
}

// fetch 请求 GitHub API。token 为空时不带 Authorization，即匿名请求（公开仓库可读）。
func fetch(url, token, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "saas-sys-win7")
	tok := strings.TrimSpace(token)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return io.ReadAll(io.LimitReader(resp.Body, limit+1))
	case http.StatusUnauthorized, http.StatusForbidden:
		// 403 有两种含义，必须分清：匿名频率超限（换 token 或等待），
		// 以及凭据被拒（token 过期/权限不足）。前者不该触发匿名重试。
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if strings.Contains(strings.ToLower(string(body)), "rate limit") {
			return nil, fmt.Errorf("HTTP %d：GitHub 访问频率超限（匿名每 IP 每小时 60 次），请稍后再试", resp.StatusCode)
		}
		if tok == "" {
			return nil, fmt.Errorf("HTTP %d：仓库拒绝匿名访问，可能已改回私有：请配置 update-token.txt 或设置 SAAS_UPDATE_TOKEN", resp.StatusCode)
		}
		return nil, &authError{status: resp.StatusCode, msg: fmt.Sprintf("HTTP %d：token 无效或权限不足（需仓库 Contents 只读权限）", resp.StatusCode)}
	case http.StatusNotFound:
		return nil, fmt.Errorf("HTTP 404：仓库或 Release 不存在，请确认仓库地址（改名或转私有都会导致 404）")
	default:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}
