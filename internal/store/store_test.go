package store

import (
	"path/filepath"
	"testing"

	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"
)

func newTestStore(t *testing.T) (*Store, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := ConfigForTest(dir)
	log := logx.New(filepath.Join(dir, "test.log"))
	t.Cleanup(func() { _ = log.Close() })
	st, err := Open(&cfg, log)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := st.StartupCheck(); err != nil {
		t.Fatalf("StartupCheck: %v", err)
	}
	return st, &cfg
}

// ConfigForTest 构造测试配置，避免调用命令行解析。
func ConfigForTest(dir string) config.Config {
	return config.Config{
		Addr:              "127.0.0.1:0",
		DataDir:           dir,
		DBPath:            filepath.Join(dir, "saas.db"),
		LogPath:           filepath.Join(dir, "test.log"),
		BackupDir:         filepath.Join(dir, "backups"),
		BusinessDayCutoff: 20,
	}
}

func TestStartupAndBackup(t *testing.T) {
	st, cfg := newTestStore(t)
	defer st.Close()

	result, err := st.IntegrityCheck()
	if err != nil || result != "ok" {
		t.Fatalf("integrity_check=%s err=%v", result, err)
	}
	name, err := st.Backup()
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if _, err := filepath.Abs(filepath.Join(cfg.BackupDir, name)); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListBackups()
	if err != nil || len(list) == 0 || !list[0].Verified {
		t.Fatalf("ListBackups=%v err=%v", list, err)
	}
	if err := st.MarkCleanShutdown(); err != nil {
		t.Fatalf("MarkCleanShutdown: %v", err)
	}
	var last string
	if err := st.DB().QueryRow(`SELECT value FROM system_state WHERE key='last_shutdown'`).Scan(&last); err != nil || last != "clean" {
		t.Fatalf("last_shutdown=%s err=%v", last, err)
	}
}

func TestSeedData(t *testing.T) {
	st, _ := newTestStore(t)
	defer st.Close()
	var users, tiers, items int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users)
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM member_tiers`).Scan(&tiers)
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM service_items`).Scan(&items)
	if users != 1 || tiers != 3 || items != 3 {
		t.Fatalf("seed users=%d tiers=%d items=%d", users, tiers, items)
	}
}
