// Package config 负责命令行参数与本地路径配置。
// Win7 兼容要点：默认数据目录放在 ProgramData，路径全部使用 filepath.Join，避免硬编码反斜杠。
package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config 是服务运行配置。
type Config struct {
	Addr              string
	DataDir           string
	DBPath            string
	LogPath           string
	BackupDir         string
	SessionTTL        time.Duration
	BusinessDayCutoff int
	Version           string
	UpdateToken       string // 读取私有 GitHub Releases 的只读 token；为空则更新功能返回未配置错误
	ShopID            string // 门店标识，用于后续中央管控；当前仅写入状态，不参与业务决策
}

// TokenPath 返回 token 文件位置，固定放在数据目录下，便于用 icacls 收紧权限。
func TokenPath(dataDir string) string {
	return filepath.Join(dataDir, "update-token.txt")
}

// ShopIDPath 返回门店标识文件位置。
func ShopIDPath(dataDir string) string {
	return filepath.Join(dataDir, "shop-id.txt")
}

// readSecret 先读环境变量，再读文件；文件不存在返回空字符串。
func readSecret(envKey, filePath string) string {
	if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
		return v
	}
	b, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Parse 从命令行读取配置。service 参数由调用方单独处理，不在这里注册。
func Parse(args []string, version string) (*Config, error) {
	fs := flag.NewFlagSet("saas-sys-win7", flag.ContinueOnError)
	addr := fs.String("addr", "0.0.0.0:8080", "HTTP 监听地址，例如 0.0.0.0:8080")
	dataDir := fs.String("data-dir", "", "数据目录；留空则使用 C:\\ProgramData\\SaaS_Sys_Win7")
	cutoff := fs.Int("business-day-cutoff", 20, "营业日切换小时（0-23），默认 20 点")
	ttlHours := fs.Int("session-hours", 12, "登录会话有效小时数")
	showVersion := fs.Bool("version", false, "显示版本并退出")
	shopIDFlag := fs.String("shop-id", "", "门店标识；留空则读取环境变量 SAAS_SHOP_ID 或数据目录 shop-id.txt")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if *showVersion {
		fmt.Println(version)
		os.Exit(0)
	}
	if *cutoff < 0 || *cutoff > 23 {
		return nil, fmt.Errorf("business-day-cutoff 必须在 0-23 之间")
	}
	if *ttlHours <= 0 {
		return nil, fmt.Errorf("session-hours 必须大于 0")
	}
	dir := *dataDir
	if dir == "" {
		dir = filepath.Join(os.Getenv("ProgramData"), "SaaS_Sys_Win7")
	}
	if dir == "" || dir == "SaaS_Sys_Win7" {
		dir = filepath.Join("C:", "ProgramData", "SaaS_Sys_Win7")
	}
	if err := os.MkdirAll(dir, 0777); err != nil {
		return nil, fmt.Errorf("创建数据目录失败 %s: %w", dir, err)
	}
	backupDir := filepath.Join(dir, "backups")
	if err := os.MkdirAll(backupDir, 0777); err != nil {
		return nil, fmt.Errorf("创建备份目录失败 %s: %w", backupDir, err)
	}
	shopID := readSecret("SAAS_SHOP_ID", ShopIDPath(dir))
	if *shopIDFlag != "" {
		shopID = strings.TrimSpace(*shopIDFlag)
	}
	return &Config{
		Addr:              *addr,
		DataDir:           dir,
		DBPath:            filepath.Join(dir, "saas.db"),
		LogPath:           filepath.Join(dir, "saas.log"),
		BackupDir:         backupDir,
		SessionTTL:        time.Duration(*ttlHours) * time.Hour,
		BusinessDayCutoff: *cutoff,
		Version:           version,
		UpdateToken:       readSecret("SAAS_UPDATE_TOKEN", TokenPath(dir)),
		ShopID:            shopID,
	}, nil
}

// BusinessDay 按配置的切换小时把时间归入营业日。
func (c *Config) BusinessDay(t time.Time) string {
	if t.Hour() < c.BusinessDayCutoff {
		return t.Format("2006-01-02")
	}
	return t.AddDate(0, 0, 1).Format("2006-01-02")
}

// ParseDay 校验 YYYY-MM-DD。
func ParseDay(s string) (time.Time, error) {
	if s == "" {
		return time.Now(), nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("日期格式应为 YYYY-MM-DD: %w", err)
	}
	return t, nil
}

// EnvInt 读取整数环境变量，失败时返回默认值（Win7 现场常用环境变量覆盖端口）。
func EnvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
