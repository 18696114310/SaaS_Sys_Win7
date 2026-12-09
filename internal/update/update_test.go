package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testToken = "test-readonly-token"

// newReleaseServer 模拟私有仓库：任何请求都必须带正确 token。
func newReleaseServer(t *testing.T, manifest []byte, exe []byte) (*httptest.Server, *string) {
	t.Helper()
	return newReleaseServerWithAuth(t, manifest, exe, true)
}

// newReleaseServerWithAuth 模拟 GitHub Releases API：latest 返回附件列表，asset 接口返回内容。
// requireAuth=true 表示私有仓库（匿名 401）；false 表示公开仓库（匿名可读）。
func newReleaseServerWithAuth(t *testing.T, manifest []byte, exe []byte, requireAuth bool) (*httptest.Server, *string) {
	t.Helper()
	var lastAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if requireAuth && auth != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if auth != "" {
			lastAuth = auth
		}
		base := r.Host
		switch r.URL.Path {
		case "/releases/latest":
			manifestURL := fmt.Sprintf("http://%s/assets/manifest", base)
			exeURL := fmt.Sprintf("http://%s/assets/exe", base)
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[{"name":"release-manifest.json","url":%q},{"name":"saas-sys-win7.exe","url":%q}]}`, manifestURL, exeURL)
		case "/assets/manifest":
			_, _ = w.Write(manifest)
		case "/assets/exe":
			_, _ = w.Write(exe)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := apiBase
	apiBase = srv.URL + "/releases/"
	t.Cleanup(func() { apiBase = old })
	return srv, &lastAuth
}

func testManifest(exe []byte, wrongHash bool) []byte {
	sum := sha256.Sum256(exe)
	hash := hex.EncodeToString(sum[:])
	if wrongHash {
		hash = strings.Repeat("0", 64)
	}
	return []byte(fmt.Sprintf(`{"version":"0.2.0","exe_name":"saas-sys-win7.exe","sha256":%q,"size":%d,"published_at":"2026-12-08T00:00:00Z","notes":"test","signature":""}`, hash, len(exe)))
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "0.1.0", 1},
		{"0.1.0", "v0.2.0", -1},
		{"0.2.0", "0.2.0", 0},
		{"0.10.0", "0.9.9", 1},
		{"v0.2.0-beta", "0.2.0", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestLatestAndDownloadWithToken(t *testing.T) {
	exe := []byte("fake-windows-exe")
	_, auth := newReleaseServer(t, testManifest(exe, false), exe)

	m, err := Latest(testToken)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if m.Version != "0.2.0" {
		t.Fatalf("version=%q", m.Version)
	}
	if *auth != "Bearer "+testToken {
		t.Fatalf("Authorization 未随 API 请求发送: %q", *auth)
	}
	tmp, err := Download(m, t.TempDir(), testToken)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(exe) {
		t.Fatal("content mismatch")
	}
}

func TestDownloadRejectsWrongHash(t *testing.T) {
	exe := []byte("fake")
	newReleaseServer(t, testManifest(exe, true), exe)
	m, err := Latest(testToken)
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if _, err := Download(m, filepath.Join(t.TempDir(), "data"), testToken); err == nil {
		t.Fatal("expected hash mismatch error")
	}
}

// 仓库公开后，没有 token 也必须能用——这是"免 token"的核心回归点。
func TestLatestWithoutToken(t *testing.T) {
	exe := []byte("fake")
	newReleaseServerWithAuth(t, testManifest(exe, false), exe, false)
	m, err := Latest("")
	if err != nil {
		t.Fatalf("公开仓库应支持匿名拉取，实际报错: %v", err)
	}
	if m.Version != "0.2.0" {
		t.Fatalf("version=%q", m.Version)
	}
}

// 门店机器上留着一张过期 token 时，不应把本来可用的更新功能锁死。
func TestLatestFallsBackToAnonymousWhenTokenRejected(t *testing.T) {
	exe := []byte("fake")
	newReleaseServerWithAuth(t, testManifest(exe, false), exe, false)
	m, err := Latest("expired-or-wrong-token")
	if err != nil {
		t.Fatalf("token 被拒时应退回匿名: %v", err)
	}
	if m.Version != "0.2.0" {
		t.Fatalf("version=%q", m.Version)
	}
}

// 私有仓库（匿名也读不到）仍然要报错，且错误里带上状态码，便于现场判断。
func TestLatestWithBadToken(t *testing.T) {
	exe := []byte("fake")
	newReleaseServer(t, testManifest(exe, false), exe)
	if _, err := Latest("wrong-token"); err == nil {
		t.Fatal("expected error when token is rejected")
	} else if !strings.Contains(err.Error(), "401") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// 匿名下载同样要能跑通（公开仓库的 asset 走 API + 302 到对象存储）。
func TestDownloadWithoutToken(t *testing.T) {
	exe := []byte("fake-windows-exe-anon")
	newReleaseServerWithAuth(t, testManifest(exe, false), exe, false)
	m, err := Latest("")
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	tmp, err := Download(m, t.TempDir(), "")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(exe) {
		t.Fatal("content mismatch")
	}
}
