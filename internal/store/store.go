// Package store 负责 SQLite 连接、迁移、启动检查、备份与审计。
// Win7 兼容要点：纯 Go SQLite 驱动，无 cgo/无外部 DLL；单连接串行化写入；WAL + busy_timeout 降低锁冲突。
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"saas_sys_win7/internal/auth"
	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"

	_ "modernc.org/sqlite"
)

// Store 包装数据库连接与运行状态。
type Store struct {
	db       *sql.DB
	cfg      *config.Config
	log      *logx.Logger
	Degraded bool // 完整性检查失败时为 true，写操作应被 API 层拒绝
}

// Open 打开数据库并执行迁移与种子数据初始化。
func Open(cfg *config.Config, log *logx.Logger) (*Store, error) {
	dsn := dsn(cfg.DBPath) + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, cfg: cfg, log: log}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO system_state(key,value) VALUES('last_shutdown','unknown')`); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.seed(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func dsn(path string) string {
	return filepath.ToSlash(path)
}

// DB 返回底层连接，供 API 层使用。
func (s *Store) DB() *sql.DB { return s.db }

// Close 关闭连接；正常关闭时由调用方先调用 MarkCleanShutdown。
func (s *Store) Close() error { return s.db.Close() }

// Now 返回统一时间格式。
func Now() string { return time.Now().Format(time.RFC3339) }

// ExecTx 在事务中执行函数，出错自动回滚。
func ExecTx(db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Audit 写入操作审计。审计失败不阻断主流程，但写日志。
func (s *Store) Audit(actor, action, objectType string, objectID int64, detail string) {
	if _, err := s.db.Exec(
		`INSERT INTO audit_logs(actor,action,object_type,object_id,detail,created_at) VALUES(?,?,?,?,?,?)`,
		actor, action, objectType, objectID, detail, Now(),
	); err != nil && s.log != nil {
		s.log.Error("写审计日志失败 action=%s object=%s/%d err=%v", action, objectType, objectID, err)
	}
}

// GetSetting 读取设置。
func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SetSetting 写入设置。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// SetState 写入 system_state 键值。
func (s *Store) SetState(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO system_state(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// GetState 读取 system_state 键值，不存在时返回空串。
func (s *Store) GetState(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM system_state WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// StartupCheck 检查上次退出标记与数据库完整性；不自动删除或重建业务数据。
func (s *Store) StartupCheck() error {
	var last string
	err := s.db.QueryRow(`SELECT value FROM system_state WHERE key='last_shutdown'`).Scan(&last)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if last != "clean" {
		if s.log != nil {
			s.log.Warn("检测到非正常关机标记（last_shutdown=%s），进入恢复检查模式", last)
		}
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO system_state(key,value) VALUES('recovery_required','1')`); err != nil {
			return err
		}
	}
	result, err := s.IntegrityCheck()
	if err != nil {
		s.Degraded = true
		return err
	}
	if result != "ok" {
		s.Degraded = true
		return fmt.Errorf("数据库完整性检查未通过: %s", result)
	}
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO system_state(key,value) VALUES('recovery_required','0')`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO system_state(key,value) VALUES('last_shutdown','running')`); err != nil {
		return err
	}
	if s.log != nil {
		s.log.Info("数据库启动检查通过，完整性=ok")
	}
	return nil
}

// MarkCleanShutdown 标记本次为正常退出。
func (s *Store) MarkCleanShutdown() error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO system_state(key,value) VALUES('last_shutdown','clean')`)
	return err
}

// IntegrityCheck 执行 PRAGMA integrity_check。
func (s *Store) IntegrityCheck() (string, error) {
	var result string
	err := s.db.QueryRow(`PRAGMA integrity_check`).Scan(&result)
	return result, err
}

// BackupInfo 描述一个备份文件。
type BackupInfo struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	ModTime  time.Time `json:"mod_time"`
	Verified bool      `json:"verified"`
}

// Backup 生成一致性备份并验证；返回备份文件名。
func (s *Store) Backup() (string, error) {
	if err := os.MkdirAll(s.cfg.BackupDir, 0777); err != nil {
		return "", err
	}
	name := "saas-" + time.Now().Format("20060102-150405") + fmt.Sprintf("-%03d.db", time.Now().Nanosecond()/1000000)
	target := filepath.Join(s.cfg.BackupDir, name)
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("备份文件已存在: %s", target)
	}
	if _, err := s.db.Exec(`VACUUM INTO ?`, target); err != nil {
		return "", fmt.Errorf("一致性备份失败: %w", err)
	}
	verifyDB, err := sql.Open("sqlite", dsn(target))
	if err != nil {
		return "", err
	}
	verifyDB.SetMaxOpenConns(1)
	var result string
	err = verifyDB.QueryRow(`PRAGMA integrity_check`).Scan(&result)
	verifyDB.Close()
	if err != nil || result != "ok" {
		return "", fmt.Errorf("备份校验失败: result=%s err=%v", result, err)
	}
	if err := os.WriteFile(target+".ok", []byte("verified "+Now()+"\n"), 0666); err != nil {
		return "", err
	}
	if s.log != nil {
		s.log.Info("备份完成并校验通过: %s", target)
	}
	go s.pruneBackups()
	return name, nil
}

// ListBackups 列出备份，按时间倒序。
func (s *Store) ListBackups() ([]BackupInfo, error) {
	entries, err := os.ReadDir(s.cfg.BackupDir)
	if err != nil {
		return nil, err
	}
	list := make([]BackupInfo, 0)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		_, okErr := os.Stat(filepath.Join(s.cfg.BackupDir, e.Name()+".ok"))
		list = append(list, BackupInfo{
			Name: e.Name(), Size: info.Size(), ModTime: info.ModTime(), Verified: okErr == nil,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ModTime.After(list[j].ModTime) })
	return list, nil
}

func (s *Store) pruneBackups() {
	limit := 7
	list, err := s.ListBackups()
	if err != nil || len(list) <= limit {
		return
	}
	for _, b := range list[limit:] {
		_ = os.Remove(filepath.Join(s.cfg.BackupDir, b.Name))
		_ = os.Remove(filepath.Join(s.cfg.BackupDir, b.Name+".ok"))
	}
}

func (s *Store) migrate() error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS system_state(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS users(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS sessions(
			token TEXT PRIMARY KEY,
			user_id INTEGER NOT NULL,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS member_tiers(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			discount_bp INTEGER NOT NULL DEFAULT 10000,
			active INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE IF NOT EXISTS members(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			phone TEXT NOT NULL DEFAULT '',
			tier_id INTEGER REFERENCES member_tiers(id),
			notes TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS staff(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			phone TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'stylist',
			skills TEXT NOT NULL DEFAULT '',
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS service_categories(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1)`,
		`CREATE TABLE IF NOT EXISTS service_items(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			category_id INTEGER REFERENCES service_categories(id),
			name TEXT NOT NULL,
			duration_min INTEGER NOT NULL DEFAULT 30,
			price_cents INTEGER NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS appointments(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			member_id INTEGER REFERENCES members(id),
			staff_id INTEGER REFERENCES staff(id),
			service_item_id INTEGER REFERENCES service_items(id),
			start_at TEXT NOT NULL,
			end_at TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'booked',
			notes TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT UNIQUE,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS service_orders(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			appointment_id INTEGER REFERENCES appointments(id),
			staff_id INTEGER REFERENCES staff(id),
			member_id INTEGER REFERENCES members(id),
			status TEXT NOT NULL DEFAULT 'pending',
			notes TEXT NOT NULL DEFAULT '',
			started_at TEXT,
			completed_at TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS sales_orders(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_no TEXT NOT NULL UNIQUE,
			member_id INTEGER REFERENCES members(id),
			service_order_id INTEGER REFERENCES service_orders(id),
			status TEXT NOT NULL DEFAULT 'open',
			subtotal_cents INTEGER NOT NULL,
			discount_cents INTEGER NOT NULL,
			total_cents INTEGER NOT NULL,
			paid_cents INTEGER NOT NULL DEFAULT 0,
			idempotency_key TEXT UNIQUE,
			created_by INTEGER REFERENCES users(id),
			created_at TEXT NOT NULL,
			closed_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS sales_order_items(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_id INTEGER NOT NULL REFERENCES sales_orders(id),
			service_item_id INTEGER REFERENCES service_items(id),
			name_snapshot TEXT NOT NULL,
			unit_price_cents INTEGER NOT NULL,
			qty INTEGER NOT NULL,
			discount_bp INTEGER NOT NULL DEFAULT 10000,
			amount_cents INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS payments(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_id INTEGER NOT NULL REFERENCES sales_orders(id),
			amount_cents INTEGER NOT NULL,
			method TEXT NOT NULL,
			reference TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT UNIQUE,
			created_by INTEGER REFERENCES users(id),
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS refunds(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_id INTEGER NOT NULL REFERENCES sales_orders(id),
			payment_id INTEGER REFERENCES payments(id),
			amount_cents INTEGER NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'completed',
			requested_by INTEGER REFERENCES users(id),
			approved_by INTEGER REFERENCES users(id),
			created_at TEXT NOT NULL,
			approved_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS audit_logs(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor TEXT NOT NULL,
			action TEXT NOT NULL,
			object_type TEXT NOT NULL,
			object_id INTEGER NOT NULL DEFAULT 0,
			detail TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS business_days(
			day TEXT PRIMARY KEY,
			opened_at TEXT NOT NULL,
			closed_at TEXT,
			backup_name TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS balance_adjusts(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			member_id INTEGER NOT NULL REFERENCES members(id),
			kind TEXT NOT NULL DEFAULT 'adjust',
			amount_cents INTEGER NOT NULL,
			ref_type TEXT NOT NULL DEFAULT '',
			ref_id INTEGER,
			reason TEXT NOT NULL DEFAULT '',
			created_by INTEGER REFERENCES users(id),
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS recharge_plans(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			paid_cents INTEGER NOT NULL,
			credit_cents INTEGER NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS recharge_orders(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			order_no TEXT NOT NULL UNIQUE,
			member_id INTEGER NOT NULL REFERENCES members(id),
			plan_id INTEGER,
			paid_cents INTEGER NOT NULL,
			credit_cents INTEGER NOT NULL,
			gift_cents INTEGER NOT NULL DEFAULT 0,
			method TEXT NOT NULL,
			reference TEXT NOT NULL DEFAULT '',
			idempotency_key TEXT UNIQUE,
			created_by INTEGER REFERENCES users(id),
			created_at TEXT NOT NULL)`,
		// 余额不落库：由充值到账、余额支付、退款回余额、调账四类流水现算，避免余额与流水对不上。
		`CREATE VIEW IF NOT EXISTS v_member_balance AS
			SELECT m.id AS member_id,
				COALESCE((SELECT SUM(r.credit_cents) FROM recharge_orders r WHERE r.member_id=m.id),0)
				+ COALESCE((SELECT SUM(a.amount_cents) FROM balance_adjusts a WHERE a.member_id=m.id),0)
				- COALESCE((SELECT SUM(p.amount_cents) FROM payments p
					JOIN sales_orders o ON o.id=p.order_id
					WHERE p.method='balance' AND o.member_id=m.id),0) AS balance_cents
			FROM members m`,
		`CREATE INDEX IF NOT EXISTS idx_recharge_member ON recharge_orders(member_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_recharge_created ON recharge_orders(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_adjust_member ON balance_adjusts(member_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_appointments_time ON appointments(start_at, end_at, status)`,
		`CREATE INDEX IF NOT EXISTS idx_orders_created ON sales_orders(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_payments_order ON payments(order_id)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at)`,
	}
	if err := ExecTx(s.db, func(tx *sql.Tx) error {
		for _, stmt := range statements {
			if _, err := tx.Exec(stmt); err != nil {
				return fmt.Errorf("执行迁移失败: %w\nSQL: %s", err, stmt)
			}
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations(version,applied_at) VALUES(1,?)`, Now())
		return err
	}); err != nil {
		return err
	}
	return nil
}

// Reseed 重新写入默认数据（会员等级、示例项目分类与项目）。
// 只补缺失的行，不动已有数据，供「清空数据后重建」使用。
func (s *Store) Reseed() error { return s.seed() }

func (s *Store) seed() error {

	return ExecTx(s.db, func(tx *sql.Tx) error {
		for _, row := range [][3]interface{}{
			{"普通会员", 10000, 1}, {"银卡会员", 9500, 1}, {"金卡会员", 9000, 1},
		} {
			if _, err := tx.Exec(`INSERT INTO member_tiers(name,discount_bp,active) SELECT ?,?,? WHERE NOT EXISTS(SELECT 1 FROM member_tiers WHERE name=?)`, row[0], row[1], row[2], row[0]); err != nil {
				return err
			}
		}
		// 默认充值档位：只补缺，不覆盖店长改过的档位。
		for _, p := range []struct {
			name   string
			paid   int64
			credit int64
			sort   int64
		}{
			{"充500", 50000, 50000, 1}, {"充1000送200", 100000, 120000, 2}, {"充2000送500", 200000, 250000, 3},
		} {
			if _, err := tx.Exec(`INSERT INTO recharge_plans(name,paid_cents,credit_cents,active,sort_order,created_at)
				SELECT ?,?,?,1,?,? WHERE NOT EXISTS(SELECT 1 FROM recharge_plans WHERE name=?)`,
				p.name, p.paid, p.credit, p.sort, Now(), p.name); err != nil {
				return err
			}
		}
		var catID int64
		err := tx.QueryRow(`SELECT id FROM service_categories WHERE name=?`, "洗剪染护").Scan(&catID)
		if err == sql.ErrNoRows {
			res, err := tx.Exec(`INSERT INTO service_categories(name,active) VALUES(?,1)`, "洗剪染护")
			if err != nil {
				return err
			}
			catID, _ = res.LastInsertId()
		} else if err != nil {
			return err
		}
		items := []struct {
			name  string
			dur   int
			price int64
		}{
			{"洗剪吹", 45, 9800}, {"基础护理", 60, 12800}, {"染发", 120, 39800},
		}
		for _, it := range items {
			if _, err := tx.Exec(`INSERT INTO service_items(category_id,name,duration_min,price_cents,active,created_at) SELECT ?,?,?,?,1,? WHERE NOT EXISTS(SELECT 1 FROM service_items WHERE name=?)`, catID, it.name, it.dur, it.price, Now(), it.name); err != nil {
				return err
			}
		}
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			hash, err := auth.HashPassword("admin123")
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO users(username,password_hash,role,display_name,active,created_at) VALUES(?,?,?,?,1,?)`, "admin", hash, "admin", "店长", Now()); err != nil {
				return err
			}
		}
		return nil
	})
}
