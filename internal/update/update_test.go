package update

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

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

func TestLatestAndDownload(t *testing.T) {
	payload := []byte("fake-windows-exe")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release-manifest.json":
			fmt.Fprintf(w, `{"version":"0.2.0","exe_name":"saas-sys-win7.exe","sha256":%q,"size":%d,"published_at":"2026-12-08T00:00:00Z","notes":"test","signature":""}`,
				hex.EncodeToString(sum[:]), len(payload))
		case "/saas-sys-win7.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	old := releaseBase
	releaseBase = srv.URL + "/"
	defer func() { releaseBase = old }()

	m, err := Latest()
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if m.Version != "0.2.0" {
		t.Fatalf("version=%q", m.Version)
	}
	tmp, err := Download(m, t.TempDir())
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	got, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("content mismatch")
	}
}

func TestDownloadRejectsWrongHash(t *testing.T) {
	payload := []byte("fake")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/release-manifest.json" {
			fmt.Fprintf(w, `{"version":"0.2.0","exe_name":"saas-sys-win7.exe","sha256":%q,"size":4}`,
				"0000000000000000000000000000000000000000000000000000000000000000")
			return
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	old := releaseBase
	releaseBase = srv.URL + "/"
	defer func() { releaseBase = old }()

	m, err := Latest()
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if _, err := Download(m, filepath.Join(t.TempDir(), "data")); err == nil {
		t.Fatal("expected hash mismatch error")
	}
}
