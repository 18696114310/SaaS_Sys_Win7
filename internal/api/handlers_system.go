package api

import (
	"net/http"
	"time"

	"saas_sys_win7/internal/store"
)

// handleBackup 手动一致性备份；备份后自动做完整性校验。
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	name, err := s.store.Backup()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "备份失败: "+err.Error())
		return
	}
	s.audit(u, "backup", "system", 0, name)
	list, _ := s.store.ListBackups()
	writeOK(w, map[string]interface{}{"backup": name, "backups": list})
}

// handleCloseDay 结束营业：检查未完成订单，做一致性备份，给出是否可安全关机。
func (s *Server) handleCloseDay(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	day := s.cfg.BusinessDay(time.Now())
	pending, err := queryMaps(s.store.DB(), `SELECT id,order_no,status,total_cents,paid_cents FROM sales_orders WHERE status IN ('open','partial') ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	backupName, err := s.store.Backup()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "结束营业备份失败，请勿关机: "+err.Error())
		return
	}
	_, err = s.store.DB().Exec(`INSERT INTO business_days(day,opened_at,closed_at,backup_name) VALUES(?,?,?,?)
		ON CONFLICT(day) DO UPDATE SET closed_at=excluded.closed_at,backup_name=excluded.backup_name`,
		day, store.Now(), store.Now(), backupName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(u, "close_day", "business_day", 0, day+" backup="+backupName)
	writeOK(w, map[string]interface{}{
		"business_day":   day,
		"backup":         backupName,
		"pending_orders": pending,
		"shutdown_ready": len(pending) == 0,
		"message":        "备份成功且校验通过；如存在未结订单，请先处理后再关机",
	})
}
