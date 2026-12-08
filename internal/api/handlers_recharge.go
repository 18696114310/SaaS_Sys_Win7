package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"saas_sys_win7/internal/store"
)

// 会员储值（预充值）。
//
// 设计要点：余额不落库，由四类流水现算（见 store 里的 v_member_balance 视图）：
//   充值到账 + 手工调账 + 退款回余额 − 余额支付
// 好处是余额永远等于流水之和，不存在"余额和流水对不上"；门店数据量下这点计算开销可忽略。
//
// 余额不能提现：退款按原路退回——先用余额付的部分退回余额，剩余部分才记现金退款。

// balanceExpr 取某会员当前余额的 SQL 片段，memberID 为参数。
const balanceExpr = `(SELECT COALESCE(balance_cents,0) FROM v_member_balance WHERE member_id=?)`

// atoiSafe 宽松取数字，取不到就当 0（用于路径参数与查询参数）。
func atoiSafe(s string) int64 {
	id, ok := parseID([]string{s})
	if !ok {
		return 0
	}
	return id
}

func memberBalanceTx(db *sql.Tx, memberID int64) (int64, error) {
	var v int64
	// 语句不能以括号开头，SQLite 会当成语法错误，所以显式补 SELECT。
	err := db.QueryRow("SELECT "+balanceExpr, memberID).Scan(&v)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return v, err
}

// handleRechargePlans 充值档位：档位由店长自定义，收银时点一下即可，避免每次手输金额。
func (s *Server) handleRechargePlans(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "member.read") {
			return
		}
		s.listOrError(w, `SELECT * FROM recharge_plans WHERE active=1 ORDER BY sort_order,id`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if !s.require(w, u, "system.write") {
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	// 停用/删除档位：不做物理删除，历史充值单还引着它。
	if len(rest) > 0 && rest[0] != "" {
		id := atoiSafe(rest[0])
		if id <= 0 {
			writeError(w, http.StatusBadRequest, "档位编号无效")
			return
		}
		if getString(body, "action") == "disable" {
			if _, err := s.store.DB().Exec(`UPDATE recharge_plans SET active=0 WHERE id=?`, id); err != nil {
				writeError(w, http.StatusInternalServerError, "停用档位失败: "+err.Error())
				return
			}
			s.audit(u, "disable", "recharge_plan", id, "")
			writeOK(w, map[string]interface{}{"id": id})
			return
		}
		name, paid, credit := getString(body, "name"), getInt64(body, "paid_cents"), getInt64(body, "credit_cents")
		if err := validPlan(name, paid, credit); err != "" {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE recharge_plans SET name=?,paid_cents=?,credit_cents=?,sort_order=? WHERE id=?`,
			name, paid, credit, getInt64(body, "sort_order"), id); err != nil {
			writeError(w, http.StatusInternalServerError, "修改档位失败: "+err.Error())
			return
		}
		s.audit(u, "update", "recharge_plan", id, fmt.Sprintf("paid=%d credit=%d", paid, credit))
		writeOK(w, map[string]interface{}{"id": id})
		return
	}

	name, paid, credit := getString(body, "name"), getInt64(body, "paid_cents"), getInt64(body, "credit_cents")
	if err := validPlan(name, paid, credit); err != "" {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	res, err := s.store.DB().Exec(`INSERT INTO recharge_plans(name,paid_cents,credit_cents,active,sort_order,created_at) VALUES(?,?,?,1,?,?)`,
		name, paid, credit, getInt64(body, "sort_order"), store.Now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "新增档位失败: "+err.Error())
		return
	}
	id, _ := res.LastInsertId()
	s.audit(u, "create", "recharge_plan", id, fmt.Sprintf("paid=%d credit=%d", paid, credit))
	writeOK(w, map[string]interface{}{"id": id})
}

func validPlan(name string, paid, credit int64) string {
	if strings.TrimSpace(name) == "" {
		return "档位名称必填"
	}
	if paid <= 0 {
		return "实收金额必须大于 0"
	}
	if credit < paid {
		return "到账金额不能小于实收金额"
	}
	return ""
}

// handleRecharges 充值单：收钱、加余额、留下凭据。
// 充值不算营业额，它把顾客的钱变成预收款，报表里单列。
func (s *Server) handleRecharges(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "member.read") {
			return
		}
		q := r.URL.Query()
		if mid := atoiSafe(q.Get("member_id")); mid > 0 {
			s.listOrError(w, `SELECT r.*,m.name AS member_name FROM recharge_orders r
				LEFT JOIN members m ON m.id=r.member_id WHERE r.member_id=? ORDER BY r.id DESC LIMIT 200`, mid)
			return
		}
		if day := strings.TrimSpace(q.Get("date")); day != "" {
			start, end := s.dayRange(day)
			s.listOrError(w, `SELECT r.*,m.name AS member_name FROM recharge_orders r
				LEFT JOIN members m ON m.id=r.member_id WHERE r.created_at>=? AND r.created_at<? ORDER BY r.id DESC`, start, end)
			return
		}
		s.listOrError(w, `SELECT r.*,m.name AS member_name FROM recharge_orders r
			LEFT JOIN members m ON m.id=r.member_id ORDER BY r.id DESC LIMIT 200`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if !s.require(w, u, "payment.write") {
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	memberID := getInt64(body, "member_id")
	if memberID <= 0 {
		writeError(w, http.StatusBadRequest, "必须选择会员才能充值")
		return
	}
	planID := getInt64(body, "plan_id")
	paid := getInt64(body, "paid_cents")
	credit := getInt64(body, "credit_cents")
	gift := int64(0)
	if planID > 0 {
		var pPaid, pCredit int64
		if err := s.store.DB().QueryRow(`SELECT paid_cents,credit_cents FROM recharge_plans WHERE id=? AND active=1`, planID).
			Scan(&pPaid, &pCredit); err != nil {
			writeError(w, http.StatusBadRequest, "充值档位不存在或已停用")
			return
		}
		paid, credit = pPaid, pCredit
	} else {
		// 手填金额：赠送可以留空，也可以和服务员说好的赠送额一起填。
		gift = getInt64(body, "gift_cents")
		if paid <= 0 {
			writeError(w, http.StatusBadRequest, "充值金额必须大于 0")
			return
		}
		if credit <= 0 {
			credit = paid + gift
		}
	}
	if credit <= 0 || credit < paid {
		writeError(w, http.StatusBadRequest, "到账金额不能小于实收金额")
		return
	}
	gift = credit - paid
	method := getString(body, "method")
	if method == "" {
		method = "cash"
	}
	idem := getString(body, "idempotency_key")
	if idem == "" {
		idem, _ = randomKey("rc")
	}
	var existingID int64
	if err := s.store.DB().QueryRow(`SELECT id FROM recharge_orders WHERE idempotency_key=?`, idem).Scan(&existingID); err == nil {
		writeOK(w, map[string]interface{}{"id": existingID, "already_exists": true})
		return
	}
	orderNo, _ := randomKey("R")
	var rechargeID, balance int64
	err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
		var name string
		if err := tx.QueryRow(`SELECT name FROM members WHERE id=? AND active=1`, memberID).Scan(&name); err != nil {
			return fmt.Errorf("会员不存在或已停用")
		}
		res, err := tx.Exec(`INSERT INTO recharge_orders(order_no,member_id,plan_id,paid_cents,credit_cents,gift_cents,method,reference,idempotency_key,created_by,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			orderNo, memberID, nullableID(planID), paid, credit, gift, method, getString(body, "reference"), idem, u.ID, store.Now())
		if err != nil {
			return err
		}
		if rechargeID, err = res.LastInsertId(); err != nil {
			return err
		}
		balance, err = memberBalanceTx(tx, memberID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "充值失败: "+err.Error())
		return
	}
	s.audit(u, "create", "recharge", rechargeID, fmt.Sprintf("member=%d paid=%d credit=%d gift=%d", memberID, paid, credit, gift))
	writeOK(w, map[string]interface{}{
		"id": rechargeID, "order_no": orderNo,
		"paid_cents": paid, "credit_cents": credit, "gift_cents": gift,
		"balance_cents": balance,
	})
}

// handleMemberBalance 会员余额与明细：前台一查就知道卡里还有多少、钱怎么来的。
func (s *Server) handleMemberBalance(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	if !s.require(w, u, "member.read") {
		return
	}
	memberID := int64(0)
	if len(rest) > 0 {
		memberID = atoiSafe(rest[0])
	}
	if memberID <= 0 {
		writeError(w, http.StatusBadRequest, "会员编号无效")
		return
	}
	var name string
	var balance int64
	if err := s.store.DB().QueryRow(`SELECT m.name,COALESCE(b.balance_cents,0) FROM members m
		LEFT JOIN v_member_balance b ON b.member_id=m.id WHERE m.id=?`, memberID).Scan(&name, &balance); err != nil {
		writeError(w, http.StatusNotFound, "会员不存在")
		return
	}
	// 明细统一成一张账面：充值 / 余额消费 / 退款回余额 / 调账，按时间倒序。
	items, err := queryMaps(s.store.DB(), `
		SELECT 'recharge' AS kind, r.created_at AS at, r.credit_cents AS change_cents,
			r.order_no AS ref, r.method AS method, '' AS reason, r.paid_cents AS paid_cents, r.gift_cents AS gift_cents
		FROM recharge_orders r WHERE r.member_id=?
		UNION ALL
		SELECT 'consume', p.created_at, -p.amount_cents, o.order_no, p.method, '', 0, 0
		FROM payments p JOIN sales_orders o ON o.id=p.order_id
		WHERE p.method='balance' AND o.member_id=?
		UNION ALL
		SELECT CASE a.kind WHEN 'refund' THEN 'refund' ELSE 'adjust' END, a.created_at, a.amount_cents,
			COALESCE(o2.order_no,''), '', a.reason, 0, 0
		FROM balance_adjusts a LEFT JOIN sales_orders o2 ON a.ref_type='sales_order' AND o2.id=a.ref_id
		WHERE a.member_id=?
		ORDER BY at DESC LIMIT 200`, memberID, memberID, memberID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "查询余额明细失败: "+err.Error())
		return
	}
	writeOK(w, map[string]interface{}{
		"member_id": memberID, "member_name": name,
		"balance_cents": balance, "items": items,
	})
}

// handleMemberAdjust 手工调账：办错卡、抹零、赔偿都走这里，必须写原因，只有店长能做。
func (s *Server) handleMemberAdjust(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	if u.Role != "admin" {
		writeError(w, http.StatusForbidden, "只有店长可以调整余额")
		return
	}
	memberID := int64(0)
	if len(rest) > 0 {
		memberID = atoiSafe(rest[0])
	}
	if memberID <= 0 {
		writeError(w, http.StatusBadRequest, "会员编号无效")
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	amount := getInt64(body, "amount_cents")
	reason := strings.TrimSpace(getString(body, "reason"))
	if amount == 0 {
		writeError(w, http.StatusBadRequest, "调整金额不能为 0")
		return
	}
	if reason == "" {
		writeError(w, http.StatusBadRequest, "必须填写调整原因，方便日后对账")
		return
	}
	var adjustID, balance int64
	err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
		var name string
		if err := tx.QueryRow(`SELECT name FROM members WHERE id=?`, memberID).Scan(&name); err != nil {
			return fmt.Errorf("会员不存在")
		}
		cur, err := memberBalanceTx(tx, memberID)
		if err != nil {
			return err
		}
		if cur+amount < 0 {
			return fmt.Errorf("调整后余额会变成负数（当前 %d 分，本次 %d 分）", cur, amount)
		}
		res, err := tx.Exec(`INSERT INTO balance_adjusts(member_id,kind,amount_cents,ref_type,ref_id,reason,created_by,created_at)
			VALUES(?,?,?,'','',?,?,?)`, memberID, "adjust", amount, reason, u.ID, store.Now())
		if err != nil {
			return err
		}
		if adjustID, err = res.LastInsertId(); err != nil {
			return err
		}
		balance = cur + amount
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "调账失败: "+err.Error())
		return
	}
	s.audit(u, "adjust", "member_balance", memberID, fmt.Sprintf("amount=%d reason=%s", amount, reason))
	writeOK(w, map[string]interface{}{"id": adjustID, "balance_cents": balance})
}
