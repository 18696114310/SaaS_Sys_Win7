package api

import (
	"net/http"
	"strings"

	"saas_sys_win7/internal/auth"
	"saas_sys_win7/internal/store"
)

// 账号管理：只有 admin 有 user.write 权限，其余角色一律拒绝。
// 后端不保存明文密码，只存 auth.HashPassword 生成的 PBKDF2 摘要。

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "user.read") {
			return
		}
		s.listOrError(w, `SELECT id,username,role,display_name,active,created_at FROM users ORDER BY id`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if !s.require(w, u, "user.write") {
		return
	}
	if len(rest) > 0 {
		s.userAction(w, r, u, rest)
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	username := strings.TrimSpace(getString(body, "username"))
	password := getString(body, "password")
	role := strings.TrimSpace(getString(body, "role"))
	display := strings.TrimSpace(getString(body, "display_name"))

	if !validUsername(username) {
		writeError(w, http.StatusBadRequest, "用户名需为 3-20 位字母、数字或下划线")
		return
	}
	if msg := passwordProblem(password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if !auth.ValidRole(role) {
		writeError(w, http.StatusBadRequest, "角色只能是 admin/front_desk/stylist/cashier/maintainer")
		return
	}
	if display == "" {
		display = username
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "密码加密失败: "+err.Error())
		return
	}
	var exists int64
	if err := s.store.DB().QueryRow(`SELECT id FROM users WHERE username=?`, username).Scan(&exists); err == nil {
		writeError(w, http.StatusConflict, "用户名已存在")
		return
	}
	res, err := s.store.DB().Exec(`INSERT INTO users(username,password_hash,role,display_name,active,created_at) VALUES(?,?,?,?,1,?)`,
		username, hash, role, display, store.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "创建账号失败: "+err.Error())
		return
	}
	id, _ := res.LastInsertId()
	s.audit(u, "create", "user", id, "username="+username+" role="+role)
	writeOK(w, map[string]interface{}{"id": id})
}

func (s *Server) userAction(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	id, okID := parseID(rest)
	if !okID {
		invalidID(w)
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	action := getString(body, "action")
	switch action {
	case "reset_password":
		password := getString(body, "password")
		if msg := passwordProblem(password); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "密码加密失败: "+err.Error())
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE users SET password_hash=? WHERE id=?`, hash, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// 改密后踢掉该账号的所有会话，避免旧登录态继续可用。
		_, _ = s.store.DB().Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		s.audit(u, "reset_password", "user", id, "")
		writeOK(w, nil)
	case "toggle":
		active := int64(1)
		if getInt64(body, "active") == 0 {
			active = 0
		}
		if active == 0 && id == u.ID {
			writeError(w, http.StatusBadRequest, "不能停用自己的账号")
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE users SET active=? WHERE id=?`, active, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if active == 0 {
			_, _ = s.store.DB().Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		}
		s.audit(u, "toggle", "user", id, "active="+int64Str(active))
		writeOK(w, nil)
	default:
		writeError(w, http.StatusBadRequest, "action 只能是 reset_password/toggle")
	}
}

func validUsername(s string) bool {
	if len(s) < 3 || len(s) > 20 {
		return false
	}
	for _, c := range s {
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

func passwordProblem(p string) string {
	if len(p) < 6 {
		return "密码至少 6 位"
	}
	if len(p) > 64 {
		return "密码长度不能超过 64 位"
	}
	if strings.ContainsAny(p, " \t\r\n") {
		return "密码不能包含空格"
	}
	if sameRune(p) {
		return "密码不能全部是同一个字符"
	}
	return ""
}

func sameRune(p string) bool {
	rs := []rune(p)
	if len(rs) < 2 {
		return true
	}
	for i := 1; i < len(rs); i++ {
		if rs[i] != rs[0] {
			return false
		}
	}
	return true
}

func int64Str(v int64) string {
	if v == 0 {
		return "0"
	}
	var b []byte
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}
