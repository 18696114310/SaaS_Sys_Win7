package api

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"

	"saas_sys_win7/internal/update"
)

// handleUpdate 提供版本检查、应用更新与升级状态查询。
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if len(rest) == 0 {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	switch rest[0] {
	case "check":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
			return
		}
		if !s.require(w, u, "system.read") {
			return
		}
		m, err := update.Latest(s.cfg.UpdateToken)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeOK(w, map[string]interface{}{
			"current_version": s.cfg.Version,
			"latest_version":  m.Version,
			"has_update":      update.Compare(m.Version, s.cfg.Version) > 0,
			"notes":           m.Notes,
			"published_at":    m.PublishedAt,
			"shop_id":         s.cfg.ShopID,
		})
	case "apply":
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
			return
		}
		if !s.require(w, u, "system.write") {
			return
		}
		m, err := update.Latest(s.cfg.UpdateToken)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if update.Compare(m.Version, s.cfg.Version) <= 0 {
			writeError(w, http.StatusBadRequest, "已是最新版本")
			return
		}
		backup, err := s.store.Backup()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "升级前备份失败，未开始更新: "+err.Error())
			return
		}
		tmp, err := update.Download(m, s.cfg.DataDir, s.cfg.UpdateToken)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err := s.store.SetState("upgrade_state", "applying"); err != nil {
			writeError(w, http.StatusInternalServerError, "写升级状态失败: "+err.Error())
			return
		}
		if err := s.store.SetState("upgrade_version", m.Version); err != nil {
			writeError(w, http.StatusInternalServerError, "写升级版本失败: "+err.Error())
			return
		}
		exe, err := os.Executable()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "定位当前程序失败: "+err.Error())
			return
		}
		if resolved, e := filepath.EvalSymlinks(exe); e == nil {
			exe = resolved
		}
		cmd := exec.Command(exe, "-apply-update", tmp, exe, s.cfg.Addr, s.cfg.DataDir)
		if err := cmd.Start(); err != nil {
			writeError(w, http.StatusInternalServerError, "启动更新进程失败: "+err.Error())
			return
		}
		go func() { _ = cmd.Wait() }()
		s.audit(u, "apply_update", "system", 0, m.Version+" backup="+backup)
		writeOK(w, map[string]interface{}{"version": m.Version, "backup": backup})
	case "status":
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
			return
		}
		if !s.require(w, u, "system.read") {
			return
		}
		state, _ := s.store.GetState("upgrade_state")
		version, _ := s.store.GetState("upgrade_version")
		writeOK(w, map[string]interface{}{"state": state, "version": version})
	default:
		writeError(w, http.StatusNotFound, "接口不存在")
	}
}
