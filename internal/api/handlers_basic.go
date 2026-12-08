package api

import (
	"net/http"

	"saas_sys_win7/internal/store"
)

// handleMembers 会员档案：列表、新增、修改、停用。
func (s *Server) handleMembers(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	switch r.Method {
	case http.MethodGet:
		if !s.require(w, u, "member.read") {
			return
		}
		s.listOrError(w, `SELECT m.id,m.name,m.phone,m.tier_id,t.name AS tier_name,t.discount_bp,
				COALESCE(b.balance_cents,0) AS balance_cents,m.notes,m.active,m.created_at,m.updated_at
			FROM members m LEFT JOIN member_tiers t ON t.id=m.tier_id
			LEFT JOIN v_member_balance b ON b.member_id=m.id
			WHERE m.active=1 ORDER BY m.id DESC`)
	case http.MethodPost:
		if !s.require(w, u, "member.write") {
			return
		}
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name := getString(m, "name")
		if name == "" {
			writeError(w, http.StatusBadRequest, "会员姓名不能为空")
			return
		}
		tierID := getInt64(m, "tier_id")
		if tierID == 0 {
			tierID = 1
		}
		id, ok := s.execOrError(w, `INSERT INTO members(name,phone,tier_id,notes,active,created_at,updated_at) VALUES(?,?,?,?,1,?,?)`,
			name, getString(m, "phone"), tierID, getString(m, "notes"), store.Now(), store.Now())
		if ok {
			s.audit(u, "create", "member", id, name)
			writeOK(w, map[string]interface{}{"id": id})
		}
	default:
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
	}
}

// handleTiers 会员等级与折扣（discount_bp 为万分数，10000 表示不打折）。
func (s *Server) handleTiers(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "member.read") {
			return
		}
		s.listOrError(w, `SELECT id,name,discount_bp,active FROM member_tiers ORDER BY discount_bp DESC,id`)
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	if r.Method == http.MethodPost {
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name := getString(m, "name")
		bp := getInt64(m, "discount_bp")
		if name == "" || bp < 1 || bp > 10000 {
			writeError(w, http.StatusBadRequest, "等级名称必填，折扣需在 1-10000 之间")
			return
		}
		id, ok := s.execOrError(w, `INSERT INTO member_tiers(name,discount_bp,active) VALUES(?,?,1)`, name, bp)
		if ok {
			s.audit(u, "create", "member_tier", id, name)
			writeOK(w, map[string]interface{}{"id": id})
		}
		return
	}
	if r.Method == http.MethodPut {
		id, okID := parseID(rest)
		if !okID {
			invalidID(w)
			return
		}
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name, bp := getString(m, "name"), getInt64(m, "discount_bp")
		if name == "" || bp < 1 || bp > 10000 {
			writeError(w, http.StatusBadRequest, "等级名称必填，折扣需在 1-10000 之间")
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE member_tiers SET name=?,discount_bp=? WHERE id=?`, name, bp, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "update", "member_tier", id, name)
		writeOK(w, nil)
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST/PUT")
}

// handleStaff 员工档案。
func (s *Server) handleStaff(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "staff.read") {
			return
		}
		s.listOrError(w, `SELECT id,name,phone,role,skills,active,created_at FROM staff WHERE active=1 ORDER BY id DESC`)
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	if r.Method == http.MethodPost {
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name := getString(m, "name")
		if name == "" {
			writeError(w, http.StatusBadRequest, "员工姓名不能为空")
			return
		}
		role := getString(m, "role")
		if role == "" {
			role = "stylist"
		}
		id, ok := s.execOrError(w, `INSERT INTO staff(name,phone,role,skills,active,created_at) VALUES(?,?,?,?,1,?)`,
			name, getString(m, "phone"), role, getString(m, "skills"), store.Now())
		if ok {
			s.audit(u, "create", "staff", id, name)
			writeOK(w, map[string]interface{}{"id": id})
		}
		return
	}
	if r.Method == http.MethodDelete {
		id, okID := parseID(rest)
		if !okID {
			invalidID(w)
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE staff SET active=0 WHERE id=?`, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "deactivate", "staff", id, "")
		writeOK(w, nil)
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST/DELETE")
}

// handleCategories 服务项目分类。
func (s *Server) handleCategories(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "service.read") {
			return
		}
		s.listOrError(w, `SELECT id,name,active FROM service_categories WHERE active=1 ORDER BY id`)
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	if r.Method == http.MethodPost {
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name := getString(m, "name")
		if name == "" {
			writeError(w, http.StatusBadRequest, "分类名称不能为空")
			return
		}
		id, ok := s.execOrError(w, `INSERT INTO service_categories(name,active) VALUES(?,1)`, name)
		if ok {
			s.audit(u, "create", "service_category", id, name)
			writeOK(w, map[string]interface{}{"id": id})
		}
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
}

// handleServices 服务项目：price_cents 为整数分，服务端保存价格快照。
func (s *Server) handleServices(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "service.read") {
			return
		}
		s.listOrError(w, `SELECT si.id,si.name,si.category_id,c.name AS category_name,si.duration_min,si.price_cents,si.active
			FROM service_items si LEFT JOIN service_categories c ON c.id=si.category_id
			WHERE si.active=1 ORDER BY si.id DESC`)
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	if r.Method == http.MethodPost {
		var m map[string]interface{}
		if !readJSON(w, r, &m) {
			return
		}
		name, price := getString(m, "name"), getInt64(m, "price_cents")
		if name == "" || price <= 0 {
			writeError(w, http.StatusBadRequest, "项目名称必填，价格必须大于 0（单位：分）")
			return
		}
		cat := getInt64(m, "category_id")
		if cat == 0 {
			if err := s.store.DB().QueryRow(`SELECT id FROM service_categories WHERE active=1 ORDER BY id LIMIT 1`).Scan(&cat); err != nil {
				writeError(w, http.StatusBadRequest, "请先创建项目分类")
				return
			}
		}
		dur := getInt64(m, "duration_min")
		if dur <= 0 {
			dur = 30
		}
		id, ok := s.execOrError(w, `INSERT INTO service_items(category_id,name,duration_min,price_cents,active,created_at) VALUES(?,?,?,?,1,?)`,
			cat, name, dur, price, store.Now())
		if ok {
			s.audit(u, "create", "service_item", id, name)
			writeOK(w, map[string]interface{}{"id": id})
		}
		return
	}
	if r.Method == http.MethodDelete {
		id, okID := parseID(rest)
		if !okID {
			invalidID(w)
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE service_items SET active=0 WHERE id=?`, id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "deactivate", "service_item", id, "")
		writeOK(w, nil)
		return
	}
	writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST/DELETE")
}
