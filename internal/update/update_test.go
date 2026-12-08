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

// newReleaseServer 模拟 GitHub Releases API：latest 返回附件列表，asset 接口带 token 才返回内容。
func newReleaseServer(t *testing.T, manifest []byte, exe []byte) (*httptest.Server, *string) {
	t.Helper()
	var lastAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		lastAuth = r.Header.Get("Authorization")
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

func TestLatestWithoutToken(t *testing.T) {
	newReleaseServer(t, []byte("{}"), []byte("x"))
	if _, err := Latest(""); err == nil {
		t.Fatal("expected error when token is empty")
	} else if !strings.Contains(err.Error(), "未配置更新 token") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLatestWithBadToken(t *testing.T) {
	exe := []byte("fake")
	newReleaseServer(t, testManifest(exe, false), exe)
	if _, err := Latest("wrong-token"); err == nil {
		t.Fatal("expected error when token is rejected")
	} else if !strings.Contains(err.Error(), "401") {
		t.Fatalf("unexpected error: %v", err)
	}
}
