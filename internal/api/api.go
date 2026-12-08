// Package api 提供静态前端与业务 HTTP API。
// Win7 兼容要点：只用标准库 net/http；前端资源通过 embed 内嵌；所有响应显式 UTF-8。
package api

import (
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"saas_sys_win7/internal/auth"
	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"
	"saas_sys_win7/internal/store"
)

//go:embed web/*
var assets embed.FS

// User 是当前会话用户。
type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	DisplayName string `json:"display_name"`
}

// Server 是 HTTP 服务。
type Server struct {
	store  *store.Store
	cfg    *config.Config
	log    *logx.Logger
	assets fs.FS
}

// New 创建 HTTP 服务。
func New(st *store.Store, cfg *config.Config, log *logx.Logger) (*Server, error) {
	sub, err := fs.Sub(assets, "web")
	if err != nil {
		return nil, err
	}
	return &Server{store: st, cfg: cfg, log: log, assets: sub}, nil
}

// ServeHTTP 统一入口：静态资源 + API。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := r.URL.Path
	if path == "/health" {
		s.handlePublicHealth(w, r)
		return
	}
	if strings.HasPrefix(path, "/api/") || path == "/api" {
		s.handleAPI(w, r)
		return
	}
	s.serveStatic(w, r)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" || path == "index.html" {
		s.writeFile(w, "index.html", "text/html; charset=utf-8")
		return
	}
	if strings.HasPrefix(path, "app.") {
		if strings.HasSuffix(path, ".css") {
			s.writeFile(w, path, "text/css; charset=utf-8")
			return
		}
		if strings.HasSuffix(path, ".js") {
			s.writeFile(w, path, "application/javascript; charset=utf-8")
			return
		}
	}
	http.NotFound(w, r)
}

func (s *Server) writeFile(w http.ResponseWriter, name, contentType string) {
	b, err := fs.ReadFile(s.assets, name)
	if err != nil {
		http.Error(w, "静态资源缺失: "+name, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}

func (s *Server) handleAPI(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	// 公开健康检查：仅用于判断进程是否在线，不泄露业务信息。
	if path == "/health" || path == "/api/health" {
		s.handlePublicHealth(w, r)
		return
	}
	var user *User
	if path != "/api/login" {
		u, err := s.currentUser(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		user = u
	}
	if s.store.Degraded && r.Method != http.MethodGet && path != "/api/logout" && path != "/api/change-password" && path != "/api/backup" {
		writeError(w, http.StatusServiceUnavailable, "数据库完整性检查未通过，系统处于只读保护状态，请联系维护人员从备份恢复")
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 2 || parts[0] != "api" {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	resource := parts[1]
	rest := parts[2:]
	switch resource {
	case "login":
		s.handleLogin(w, r)
	case "logout":
		s.handleLogout(w, r, user)
	case "change-password":
		s.handleChangePassword(w, r, user)
	case "status":
		s.handleStatus(w, r, user)
	case "members":
		// /api/members/{id}/balance 查余额与明细，/api/members/{id}/adjust 手工调账。
		if len(rest) >= 2 {
			switch rest[1] {
			case "balance":
				s.handleMemberBalance(w, r, user, rest)
				return
			case "adjust":
				s.handleMemberAdjust(w, r, user, rest)
				return
			}
		}
		s.handleMembers(w, r, user, rest)
	case "recharge-plans":
		s.handleRechargePlans(w, r, user, rest)
	case "recharges":
		s.handleRecharges(w, r, user, rest)
	case "tiers":
		s.handleTiers(w, r, user, rest)
	case "staff":
		s.handleStaff(w, r, user, rest)
	case "categories":
		s.handleCategories(w, r, user, rest)
	case "services":
		s.handleServices(w, r, user, rest)
	case "appointments":
		s.handleAppointments(w, r, user, rest)
	case "service-orders":
		s.handleServiceOrders(w, r, user, rest)
	case "orders":
		s.handleOrders(w, r, user, rest)
	case "payments":
		s.handlePayments(w, r, user, rest)
	case "refunds":
		s.handleRefunds(w, r, user, rest)
	case "reports":
		s.handleReports(w, r, user, rest)
	case "shop":
		s.handleShop(w, r, user)
	case "users":
		s.handleUsers(w, r, user, rest)
	case "backup":
		s.handleBackup(w, r, user)
	case "close-day":
		s.handleCloseDay(w, r, user)
	case "update":
		s.handleUpdate(w, r, user, rest)
	case "admin":
		s.handleAdmin(w, r, user, rest)
	case "me":
		s.handleMe(w, r, user)
	default:
		writeError(w, http.StatusNotFound, "接口不存在")
	}
}

func (s *Server) currentUser(r *http.Request) (*User, error) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return nil, auth.ErrUnauthorized
	}
	token := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	if token == "" {
		return nil, auth.ErrUnauthorized
	}
	var u User
	err := s.store.DB().QueryRow(
		`SELECT u.id,u.username,u.role,u.display_name
		 FROM sessions ss JOIN users u ON u.id=ss.user_id
		 WHERE ss.token=? AND ss.expires_at>? AND u.active=1`,
		token, store.Now(),
	).Scan(&u.ID, &u.Username, &u.Role, &u.DisplayName)
	if err == sql.ErrNoRows {
		return nil, auth.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Server) require(w http.ResponseWriter, u *User, perm string) bool {
	if auth.HasPermission(u.Role, perm) {
		return true
	}
	writeError(w, http.StatusForbidden, "当前角色无权限执行此操作")
	return false
}

func (s *Server) tokenFromRequest(r *http.Request) string {
	h := r.Header.Get("Authorization")
	return strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// 接口数据一律不缓存：IE11 与旧版 Chrome 会对没有缓存头的 GET 做启发式缓存，
	// 导致切换页面后仍显示上一次的列表数据。
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]interface{}{"ok": false, "error": msg})
}

func writeOK(w http.ResponseWriter, v interface{}) {
	if v == nil {
		v = map[string]interface{}{"ok": true}
	} else if m, ok := v.(map[string]interface{}); ok {
		m["ok"] = true
	}
	writeJSON(w, http.StatusOK, v)
}

func readJSON(w http.ResponseWriter, r *http.Request, dst interface{}) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "请求 JSON 无效: "+err.Error())
		return false
	}
	return true
}

func getString(m map[string]interface{}, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

func getInt64(m map[string]interface{}, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	case json.Number:
		i, _ := n.Int64()
		return i
	case string:
		i, _ := strconv.ParseInt(n, 10, 64)
		return i
	default:
		return 0
	}
}

func hasKey(m map[string]interface{}, key string) bool {
	_, ok := m[key]
	return ok
}

func parseID(rest []string) (int64, bool) {
	if len(rest) == 0 {
		return 0, false
	}
	id, err := strconv.ParseInt(rest[0], 10, 64)
	return id, err == nil && id > 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(err.Error(), "UNIQUE constraint")
}

func (s *Server) logError(format string, args ...interface{}) {
	if s.log != nil {
		s.log.Error(format, args...)
	}
}

func (s *Server) audit(u *User, action, objectType string, objectID int64, detail string) {
	if s.store != nil {
		s.store.Audit(u.Username, action, objectType, objectID, detail)
	}
}

func (s *Server) publicHealth(w http.ResponseWriter) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok": true, "status": "up", "time": store.Now(),
	})
}

func (s *Server) handlePublicHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	s.publicHealth(w)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	var id int64
	var hash, role, name string
	err := s.store.DB().QueryRow(`SELECT id,password_hash,role,display_name FROM users WHERE username=? AND active=1`, body.Username).Scan(&id, &hash, &role, &name)
	if err == sql.ErrNoRows || !auth.VerifyPassword(hash, body.Password) {
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "登录失败: "+err.Error())
		return
	}
	token, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "生成会话失败")
		return
	}
	expires := time.Now().Add(s.cfg.SessionTTL).Format(time.RFC3339)
	if _, err := s.store.DB().Exec(`INSERT INTO sessions(token,user_id,expires_at,created_at) VALUES(?,?,?,?)`, token, id, expires, store.Now()); err != nil {
		writeError(w, http.StatusInternalServerError, "保存会话失败: "+err.Error())
		return
	}
	s.audit(&User{ID: id, Username: body.Username, Role: role, DisplayName: name}, "login", "user", id, "")
	writeOK(w, map[string]interface{}{
		"token": token,
		"user":  User{ID: id, Username: body.Username, Role: role, DisplayName: name},
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	if _, err := s.store.DB().Exec(`DELETE FROM sessions WHERE token=?`, s.tokenFromRequest(r)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(u, "logout", "user", u.ID, "")
	writeOK(w, nil)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	old := getString(body, "old_password")
	newPwd := getString(body, "new_password")
	if len(newPwd) < 6 {
		writeError(w, http.StatusBadRequest, "新密码至少 6 位")
		return
	}
	var hash string
	if err := s.store.DB().QueryRow(`SELECT password_hash FROM users WHERE id=?`, u.ID).Scan(&hash); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !auth.VerifyPassword(hash, old) {
		writeError(w, http.StatusBadRequest, "原密码错误")
		return
	}
	newHash, err := auth.HashPassword(newPwd)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.store.DB().Exec(`UPDATE users SET password_hash=? WHERE id=?`, newHash, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.audit(u, "change_password", "user", u.ID, "")
	writeOK(w, nil)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, u *User) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	if !s.require(w, u, "system.read") {
		return
	}
	var last string
	_ = s.store.DB().QueryRow(`SELECT value FROM system_state WHERE key='last_shutdown'`).Scan(&last)
	integrity, err := s.store.IntegrityCheck()
	if err != nil {
		integrity = "error: " + err.Error()
	}
	backups, _ := s.store.ListBackups()
	shop := s.shopInfo()
	writeOK(w, map[string]interface{}{
		"version":             s.cfg.Version,
		"shop_id":             shop["shop_id"],
		"shop_name":           shop["shop_name"],
		"address":             s.cfg.Addr,
		"database":            s.cfg.DBPath,
		"integrity":           integrity,
		"degraded":            s.store.Degraded,
		"last_shutdown":       last,
		"business_day_cutoff": s.cfg.BusinessDayCutoff,
		"backups":             backups,
	})
}

func rowsToMaps(rows *sql.Rows) ([]map[string]interface{}, error) {
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	result := make([]map[string]interface{}, 0)
	for rows.Next() {
		values := make([]interface{}, len(cols))
		ptrs := make([]interface{}, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(map[string]interface{}, len(cols))
		for i, c := range cols {
			v := values[i]
			if b, ok := v.([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = v
			}
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func queryMaps(db *sql.DB, query string, args ...interface{}) ([]map[string]interface{}, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return rowsToMaps(rows)
}

func (s *Server) listOrError(w http.ResponseWriter, query string, args ...interface{}) {
	list, err := queryMaps(s.store.DB(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询失败: "+err.Error())
		return
	}
	writeOK(w, map[string]interface{}{"items": list})
}

func (s *Server) execOrError(w http.ResponseWriter, query string, args ...interface{}) (int64, bool) {
	res, err := s.store.DB().Exec(query, args...)
	if err != nil {
		if isUniqueErr(err) {
			writeError(w, http.StatusConflict, "记录已存在或重复提交")
		} else {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("保存失败: %v", err))
		}
		return 0, false
	}
	id, _ := res.LastInsertId()
	return id, true
}

func invalidID(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "ID 无效")
}

func emptyBody(w http.ResponseWriter) bool {
	writeError(w, http.StatusBadRequest, "请求体不能为空")
	return false
}

// ensure io/fs 与 io 被使用（兼容不同 Go 1.20 小版本的编译检查）。
var _ = io.Discard
