package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"saas_sys_win7/internal/store"
)

// handleAppointments 预约：服务端再次检查时间冲突与幂等。
// 预约带出结算信息：状态、服务单、销售单与金额，界面据此判断「待付款/已付款」。
const appointmentSelect = `SELECT a.id,a.member_id,m.name AS member_name,a.staff_id,st.name AS staff_name,
	a.service_item_id,si.name AS service_name,si.duration_min,si.price_cents,
	a.start_at,a.end_at,a.status,a.notes,
	COALESCE(so.id,0) AS service_order_id,
	COALESCE(o.id,0) AS sales_order_id,
	COALESCE(o.total_cents,0) AS total_cents,
	COALESCE(o.paid_cents,0) AS paid_cents,
	COALESCE(t.discount_bp,10000) AS discount_bp
	FROM appointments a
	LEFT JOIN members m ON m.id=a.member_id
	LEFT JOIN member_tiers t ON t.id=m.tier_id
	LEFT JOIN staff st ON st.id=a.staff_id
	LEFT JOIN service_items si ON si.id=a.service_item_id
	LEFT JOIN service_orders so ON so.id=(SELECT id FROM service_orders WHERE appointment_id=a.id ORDER BY id DESC LIMIT 1)
	LEFT JOIN sales_orders o ON o.id=(SELECT id FROM sales_orders WHERE service_order_id=so.id ORDER BY id DESC LIMIT 1)`

func (s *Server) handleAppointments(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "appointment.read") {
			return
		}
		date := r.URL.Query().Get("date")
		if date != "" {
			start, end := s.dayRange(date)
			s.listOrError(w, appointmentSelect+` WHERE a.start_at>=? AND a.start_at<? ORDER BY a.start_at`, start, end)
			return
		}
		s.listOrError(w, appointmentSelect+` ORDER BY a.start_at DESC LIMIT 200`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if len(rest) > 0 {
		s.appointmentAction(w, r, u, rest)
		return
	}
	if !s.require(w, u, "appointment.write") {
		return
	}
	var m map[string]interface{}
	if !readJSON(w, r, &m) {
		return
	}
	staffID := getInt64(m, "staff_id")
	itemID := getInt64(m, "service_item_id")
	startStr := getString(m, "start_at")
	if staffID <= 0 || itemID <= 0 || startStr == "" {
		writeError(w, http.StatusBadRequest, "员工、服务项目和开始时间必填")
		return
	}
	start, err := time.Parse(time.RFC3339, startStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "开始时间需为 RFC3339 格式，例如 2026-12-08T10:00:00+08:00")
		return
	}
	var duration int
	if err := s.store.DB().QueryRow(`SELECT duration_min FROM service_items WHERE id=? AND active=1`, itemID).Scan(&duration); err != nil {
		writeError(w, http.StatusBadRequest, "服务项目不存在或已停用")
		return
	}
	if duration <= 0 {
		duration = 30
	}
	end := start.Add(time.Duration(duration) * time.Minute)
	idem := getString(m, "idempotency_key")
	if idem == "" {
		idem, _ = randomKey("appt")
	}
	endStr := end.Format(time.RFC3339)
	var conflictID int64
	err = s.store.DB().QueryRow(`SELECT id FROM appointments
		WHERE staff_id=? AND status IN ('booked','checked_in','in_service')
		AND start_at<? AND end_at>? LIMIT 1`, staffID, endStr, start.Format(time.RFC3339)).Scan(&conflictID)
	if err == nil {
		writeError(w, http.StatusConflict, fmt.Sprintf("该员工在所选时段已有预约（预约号 %d）", conflictID))
		return
	}
	if err != sql.ErrNoRows {
		writeError(w, http.StatusInternalServerError, "冲突检查失败: "+err.Error())
		return
	}
	id, ok := s.execOrError(w, `INSERT INTO appointments(member_id,staff_id,service_item_id,start_at,end_at,status,notes,idempotency_key,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, nullableID(getInt64(m, "member_id")), staffID, itemID,
		start.Format(time.RFC3339), endStr, "booked", getString(m, "notes"), idem, store.Now(), store.Now())
	if ok {
		s.audit(u, "create", "appointment", id, idem)
		writeOK(w, map[string]interface{}{"id": id, "end_at": endStr})
	}
}

func (s *Server) appointmentAction(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	id, okID := parseID(rest)
	if !okID {
		invalidID(w)
		return
	}
	if !s.require(w, u, "appointment.write") {
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	action := getString(body, "action")
	switch action {
	case "checkin", "start", "complete", "cancel":
	default:
		writeError(w, http.StatusBadRequest, "action 只能是 checkin/start/complete/cancel")
		return
	}

	var curStatus string
	var staffID, memberID, itemID, price, discountBp int64
	var memberName, serviceName string
	err := s.store.DB().QueryRow(`SELECT a.status,COALESCE(a.staff_id,0),COALESCE(a.member_id,0),COALESCE(a.service_item_id,0),
		COALESCE(m.name,''),COALESCE(si.name,''),COALESCE(si.price_cents,0),COALESCE(t.discount_bp,10000)
		FROM appointments a
		LEFT JOIN members m ON m.id=a.member_id
		LEFT JOIN member_tiers t ON t.id=m.tier_id
		LEFT JOIN service_items si ON si.id=a.service_item_id
		WHERE a.id=?`, id).Scan(&curStatus, &staffID, &memberID, &itemID, &memberName, &serviceName, &price, &discountBp)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "预约不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if curStatus == "cancelled" {
		writeError(w, http.StatusConflict, "预约已取消，不能再改状态")
		return
	}
	if curStatus == "paid" {
		writeError(w, http.StatusConflict, "该预约已付款结清")
		return
	}

	switch action {
	case "checkin":
		if curStatus != "booked" && curStatus != "checked_in" {
			writeError(w, http.StatusConflict, "只有「已预约」的预约可以签到")
			return
		}
		if _, err := s.store.DB().Exec(`UPDATE appointments SET status='checked_in',updated_at=? WHERE id=?`, store.Now(), id); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "checkin", "appointment", id, "")
		writeOK(w, map[string]interface{}{"status": "checked_in"})

	case "start":
		if curStatus == "in_service" {
			writeOK(w, map[string]interface{}{"status": "in_service", "already_exists": true})
			return
		}
		if curStatus != "booked" && curStatus != "checked_in" {
			writeError(w, http.StatusConflict, "只有「已预约 / 已签到」的预约可以开始服务")
			return
		}
		var serviceOrderID int64
		err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(`UPDATE appointments SET status='in_service',updated_at=? WHERE id=?`, store.Now(), id); err != nil {
				return err
			}
			if err := tx.QueryRow(`SELECT id FROM service_orders WHERE appointment_id=? ORDER BY id DESC LIMIT 1`, id).Scan(&serviceOrderID); err == nil {
				_, err = tx.Exec(`UPDATE service_orders SET status='in_progress',started_at=COALESCE(started_at,?),updated_at=? WHERE id=?`, store.Now(), store.Now(), serviceOrderID)
				return err
			}
			res, err := tx.Exec(`INSERT INTO service_orders(appointment_id,staff_id,member_id,status,notes,started_at,created_at,updated_at)
				VALUES(?,?,?,?,?,?,?,?)`, id, nullableID(staffID), nullableID(memberID), "in_progress", "预约开始服务时自动生成", store.Now(), store.Now(), store.Now())
			if err != nil {
				return err
			}
			serviceOrderID, err = res.LastInsertId()
			return err
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "start", "appointment", id, "")
		writeOK(w, map[string]interface{}{"status": "in_service", "service_order_id": serviceOrderID})

	case "complete":
		// 完成服务 = 结服务单 + 生成销售单（待付款）。收款由 /api/payments 处理，
		// 收满后自动把预约置为已付款。
		amount := price * discountBp / 10000
		var serviceOrderID, orderID, totalCents, paidCents int64
		err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
			if err := tx.QueryRow(`SELECT id FROM service_orders WHERE appointment_id=? ORDER BY id DESC LIMIT 1`, id).Scan(&serviceOrderID); err == nil {
				if _, err := tx.Exec(`UPDATE service_orders SET status='completed',completed_at=COALESCE(completed_at,?),updated_at=? WHERE id=?`, store.Now(), store.Now(), serviceOrderID); err != nil {
					return err
				}
			} else {
				res, err := tx.Exec(`INSERT INTO service_orders(appointment_id,staff_id,member_id,status,notes,started_at,completed_at,created_at,updated_at)
					VALUES(?,?,?,?,?,?,?,?,?)`, id, nullableID(staffID), nullableID(memberID), "completed", "预约完成后自动生成",
					store.Now(), store.Now(), store.Now(), store.Now())
				if err != nil {
					return err
				}
				serviceOrderID, err = res.LastInsertId()
				if err != nil {
					return err
				}
			}
			if err := tx.QueryRow(`SELECT id,total_cents,paid_cents FROM sales_orders WHERE service_order_id=? ORDER BY id DESC LIMIT 1`, serviceOrderID).Scan(&orderID, &totalCents, &paidCents); err == nil {
				// 已有销售单（重复点完成），直接复用
				_, err = tx.Exec(`UPDATE appointments SET status='pending_payment',updated_at=? WHERE id=?`, store.Now(), id)
				return err
			} else if err != sql.ErrNoRows {
				return err
			}
			orderNo, _ := randomKey("")
			idem, _ := randomKey("appt-order")
			res, err := tx.Exec(`INSERT INTO sales_orders(order_no,member_id,service_order_id,status,subtotal_cents,discount_cents,total_cents,paid_cents,idempotency_key,created_by,created_at)
				VALUES(?,?,?,?,?,?,?,0,?,?,?)`, orderNo, nullableID(memberID), serviceOrderID, "open",
				price, price-amount, amount, idem, u.ID, store.Now())
			if err != nil {
				return err
			}
			orderID, err = res.LastInsertId()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO sales_order_items(order_id,service_item_id,name_snapshot,unit_price_cents,qty,discount_bp,amount_cents)
				VALUES(?,?,?,?,?,?,?)`, orderID, nullableID(itemID), serviceName, price, 1, discountBp, amount); err != nil {
				return err
			}
			totalCents, paidCents = amount, 0
			_, err = tx.Exec(`UPDATE appointments SET status='pending_payment',updated_at=? WHERE id=?`, store.Now(), id)
			return err
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "complete", "appointment", id, fmt.Sprintf("order=%d total=%d", orderID, totalCents))
		writeOK(w, map[string]interface{}{
			"status": "pending_payment", "service_order_id": serviceOrderID,
			"sales_order_id": orderID, "total_cents": totalCents, "paid_cents": paidCents,
			"member_id": memberID, "member_name": memberName, "service_name": serviceName,
			"discount_bp": discountBp, "unit_price_cents": price,
		})

	case "cancel":
		err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(`UPDATE appointments SET status='cancelled',updated_at=? WHERE id=?`, store.Now(), id); err != nil {
				return err
			}
			if _, err := tx.Exec(`UPDATE service_orders SET status='cancelled',updated_at=? WHERE appointment_id=? AND status<>'completed'`, store.Now(), id); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE sales_orders SET status='cancelled'
				WHERE paid_cents=0 AND status IN ('open','partial')
				AND service_order_id IN (SELECT id FROM service_orders WHERE appointment_id=?)`, id)
			return err
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.audit(u, "cancel", "appointment", id, "")
		writeOK(w, map[string]interface{}{"status": "cancelled"})
	}
}

func (s *Server) handleServiceOrders(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "service_order.read") {
			return
		}
		s.listOrError(w, `SELECT so.id,so.appointment_id,so.staff_id,st.name AS staff_name,so.member_id,
			so.status,so.notes,so.started_at,so.completed_at,so.created_at
			FROM service_orders so LEFT JOIN staff st ON st.id=so.staff_id ORDER BY so.id DESC LIMIT 200`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if !s.require(w, u, "service_order.write") {
		return
	}
	if len(rest) > 0 {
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
		now := store.Now()
		switch action {
		case "start":
			if _, err := s.store.DB().Exec(`UPDATE service_orders SET status='in_service',started_at=COALESCE(started_at,?),updated_at=? WHERE id=?`, now, now, id); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		case "complete":
			if _, err := s.store.DB().Exec(`UPDATE service_orders SET status='completed',completed_at=?,updated_at=? WHERE id=?`, now, now, id); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		default:
			writeError(w, http.StatusBadRequest, "action 只能是 start/complete")
			return
		}
		s.audit(u, action, "service_order", id, "")
		writeOK(w, nil)
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	appointmentID := getInt64(body, "appointment_id")
	var staffID, memberID int64
	if appointmentID <= 0 {
		writeError(w, http.StatusBadRequest, "appointment_id 必填")
		return
	}
	err := s.store.DB().QueryRow(`SELECT staff_id,COALESCE(member_id,0) FROM appointments WHERE id=?`, appointmentID).Scan(&staffID, &memberID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "预约不存在")
		return
	}
	var exists int64
	if err := s.store.DB().QueryRow(`SELECT id FROM service_orders WHERE appointment_id=?`, appointmentID).Scan(&exists); err == nil {
		writeOK(w, map[string]interface{}{"id": exists, "already_exists": true})
		return
	}
	id, ok := s.execOrError(w, `INSERT INTO service_orders(appointment_id,staff_id,member_id,status,notes,created_at) VALUES(?,?,?,?,?,?)`,
		appointmentID, staffID, nullableID(memberID), "pending", getString(body, "notes"), store.Now())
	if ok {
		s.audit(u, "create", "service_order", id, "")
		writeOK(w, map[string]interface{}{"id": id})
	}
}

// handleOrders 订单：金额全部由服务端按服务项目现价和会员折扣计算，前端提交金额不采信。
func (s *Server) handleOrders(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "order.read") {
			return
		}
		if len(rest) > 0 && rest[0] == "pending" {
			// 待收款队列：已开单未收满的订单（服务完成后自动掉进来的）。
			s.listOrError(w, `SELECT o.id,o.order_no,o.member_id,COALESCE(m.name,'') AS member_name,
				o.total_cents,o.paid_cents,o.status,o.created_at,
				COALESCE(st.name,'') AS staff_name,COALESCE(a.id,0) AS appointment_id,
				COALESCE(si.name,'') AS service_name
				FROM sales_orders o
				LEFT JOIN members m ON m.id=o.member_id
				LEFT JOIN service_orders so ON so.id=o.service_order_id
				LEFT JOIN staff st ON st.id=so.staff_id
				LEFT JOIN appointments a ON a.id=so.appointment_id
				LEFT JOIN service_items si ON si.id=a.service_item_id
				WHERE o.status IN ('open','partial') AND o.paid_cents < o.total_cents
				ORDER BY o.id DESC LIMIT 100`)
			return
		}
		if len(rest) > 0 {
			id, okID := parseID(rest)
			if !okID {
				invalidID(w)
				return
			}
			list, err := queryMaps(s.store.DB(), `SELECT o.*,COALESCE(m.name,'') AS member_name,
				COALESCE(b.balance_cents,0) AS member_balance
				FROM sales_orders o
				LEFT JOIN members m ON m.id=o.member_id
				LEFT JOIN v_member_balance b ON b.member_id=o.member_id
				WHERE o.id=?`, id)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			items, _ := queryMaps(s.store.DB(), `SELECT * FROM sales_order_items WHERE order_id=?`, id)
			payments, _ := queryMaps(s.store.DB(), `SELECT * FROM payments WHERE order_id=?`, id)
			refunds, _ := queryMaps(s.store.DB(), `SELECT * FROM refunds WHERE order_id=?`, id)
			if len(list) == 0 {
				writeError(w, http.StatusNotFound, "订单不存在")
				return
			}
			writeOK(w, map[string]interface{}{"order": list[0], "items": items, "payments": payments, "refunds": refunds})
			return
		}
		s.listOrError(w, `SELECT o.id,o.order_no,o.member_id,m.name AS member_name,o.status,o.subtotal_cents,
			o.discount_cents,o.total_cents,o.paid_cents,o.created_at,o.closed_at
			FROM sales_orders o LEFT JOIN members m ON m.id=o.member_id ORDER BY o.id DESC LIMIT 200`)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
		return
	}
	if !s.require(w, u, "order.write") {
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	rawItems, _ := body["items"].([]interface{})
	if len(rawItems) == 0 {
		writeError(w, http.StatusBadRequest, "订单至少需要一项服务项目")
		return
	}
	memberID := getInt64(body, "member_id")
	bp := int64(10000)
	if memberID > 0 {
		if err := s.store.DB().QueryRow(`SELECT t.discount_bp FROM members m JOIN member_tiers t ON t.id=m.tier_id WHERE m.id=? AND m.active=1`, memberID).Scan(&bp); err != nil {
			writeError(w, http.StatusBadRequest, "会员不存在或已停用")
			return
		}
	}
	idem := getString(body, "idempotency_key")
	if idem == "" {
		idem, _ = randomKey("order")
	}
	var existingID int64
	if err := s.store.DB().QueryRow(`SELECT id FROM sales_orders WHERE idempotency_key=?`, idem).Scan(&existingID); err == nil {
		writeOK(w, map[string]interface{}{"id": existingID, "already_exists": true})
		return
	}
	type line struct {
		itemID int64
		name   string
		unit   int64
		qty    int64
		amount int64
	}
	lines := make([]line, 0, len(rawItems))
	var subtotal, total int64
	for _, raw := range rawItems {
		mitem, ok := raw.(map[string]interface{})
		if !ok {
			writeError(w, http.StatusBadRequest, "订单项目格式错误")
			return
		}
		itemID, qty := getInt64(mitem, "service_item_id"), getInt64(mitem, "qty")
		if itemID <= 0 || qty <= 0 {
			writeError(w, http.StatusBadRequest, "服务项目 ID 与数量必须大于 0")
			return
		}
		var name string
		var price int64
		if err := s.store.DB().QueryRow(`SELECT name,price_cents FROM service_items WHERE id=? AND active=1`, itemID).Scan(&name, &price); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("服务项目 %d 不存在或已停用", itemID))
			return
		}
		amount := price * qty * bp / 10000
		lines = append(lines, line{itemID: itemID, name: name, unit: price, qty: qty, amount: amount})
		subtotal += price * qty
		total += amount
	}
	// 店长/前台代客开单时可以指定服务员工：生成一张没有预约的服务单挂在该员工名下，
	// 后面的员工业绩、待收款队列都通过服务单取 staff_id，效果和员工自己登录开单一致。
	staffID := getInt64(body, "staff_id")
	serviceOrderID := getInt64(body, "service_order_id")
	orderNo, _ := randomKey("")
	var orderID int64
	err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
		if serviceOrderID <= 0 && staffID > 0 {
			if err := tx.QueryRow(`SELECT id FROM staff WHERE id=? AND active=1`, staffID).Scan(&staffID); err != nil {
				return fmt.Errorf("指定的员工不存在或已停用")
			}
			res, err := tx.Exec(`INSERT INTO service_orders(appointment_id,staff_id,member_id,status,notes,started_at,completed_at,created_at,updated_at)
				VALUES(NULL,?,?,?,?,?,?,?,?)`, staffID, nullableID(memberID), "completed",
				"开单收银直接开单，指定服务员工", store.Now(), store.Now(), store.Now(), store.Now())
			if err != nil {
				return err
			}
			serviceOrderID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		}
		res, err := tx.Exec(`INSERT INTO sales_orders(order_no,member_id,service_order_id,status,subtotal_cents,discount_cents,total_cents,paid_cents,idempotency_key,created_by,created_at)
			VALUES(?,?,?,?,?,?,?,0,?,?,?)`,
			orderNo, nullableID(memberID), nullableID(serviceOrderID), "open",
			subtotal, subtotal-total, total, idem, u.ID, store.Now())
		if err != nil {
			return err
		}
		orderID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		for _, ln := range lines {
			if _, err := tx.Exec(`INSERT INTO sales_order_items(order_id,service_item_id,name_snapshot,unit_price_cents,qty,discount_bp,amount_cents) VALUES(?,?,?,?,?,?,?)`,
				orderID, ln.itemID, ln.name, ln.unit, ln.qty, bp, ln.amount); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if isUniqueErr(err) && idem != "" {
			_ = s.store.DB().QueryRow(`SELECT id FROM sales_orders WHERE idempotency_key=?`, idem).Scan(&orderID)
			writeOK(w, map[string]interface{}{"id": orderID, "already_exists": true})
			return
		}
		writeError(w, http.StatusInternalServerError, "创建订单失败: "+err.Error())
		return
	}
	s.audit(u, "create", "sales_order", orderID, fmt.Sprintf("total=%d discount_bp=%d staff=%d", total, bp, staffID))
	writeOK(w, map[string]interface{}{"id": orderID, "order_no": orderNo, "total_cents": total,
		"staff_id": staffID, "service_order_id": serviceOrderID})
}

// handlePayments 线下收款登记：事务内更新支付和订单状态，重复幂等键不重复入账。
func (s *Server) handlePayments(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "order.read") {
			return
		}
		orderID := r.URL.Query().Get("order_id")
		if orderID != "" {
			s.listOrError(w, `SELECT * FROM payments WHERE order_id=? ORDER BY id`, orderID)
			return
		}
		s.listOrError(w, `SELECT p.*,o.order_no FROM payments p JOIN sales_orders o ON o.id=p.order_id ORDER BY p.id DESC LIMIT 200`)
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
	orderID, amount := getInt64(body, "order_id"), getInt64(body, "amount_cents")
	method := getString(body, "method")
	if orderID <= 0 || amount <= 0 || method == "" {
		writeError(w, http.StatusBadRequest, "订单、金额和收款方式必填")
		return
	}
	idem := getString(body, "idempotency_key")
	if idem == "" {
		idem, _ = randomKey("pay")
	}
	var existingID int64
	if err := s.store.DB().QueryRow(`SELECT id FROM payments WHERE idempotency_key=?`, idem).Scan(&existingID); err == nil {
		writeOK(w, map[string]interface{}{"id": existingID, "already_exists": true})
		return
	}
	var paymentID int64
	err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
		var total, paid, memberID int64
		var status string
		if err := tx.QueryRow(`SELECT total_cents,paid_cents,status,COALESCE(member_id,0) FROM sales_orders WHERE id=?`, orderID).
			Scan(&total, &paid, &status, &memberID); err != nil {
			return fmt.Errorf("订单不存在: %w", err)
		}
		if status == "cancelled" {
			return fmt.Errorf("订单已作废，不能收款")
		}
		if paid+amount > total {
			return fmt.Errorf("收款金额超过应收：已收 %d 分，本次 %d 分，应收 %d 分", paid, amount, total)
		}
		// 余额支付：先从视图算一次余额给出人话提示，真正扣款靠下面的条件插入兜底（原子，防并发超扣）。
		if method == "balance" {
			if memberID <= 0 {
				return fmt.Errorf("这单没有绑定会员，不能用余额支付")
			}
			bal, err := memberBalanceTx(tx, memberID)
			if err != nil {
				return err
			}
			if bal < amount {
				return fmt.Errorf("余额不足：卡内 %d 分，本次要扣 %d 分", bal, amount)
			}
		}
		var res sql.Result
		var err error
		if method == "balance" {
			res, err = tx.Exec(`INSERT INTO payments(order_id,amount_cents,method,reference,idempotency_key,created_by,created_at)
				SELECT ?,?,?,?,?,?,? WHERE (SELECT COALESCE(balance_cents,0) FROM v_member_balance WHERE member_id=?) >= ?`,
				orderID, amount, method, getString(body, "reference"), idem, u.ID, store.Now(), memberID, amount)
		} else {
			res, err = tx.Exec(`INSERT INTO payments(order_id,amount_cents,method,reference,idempotency_key,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
				orderID, amount, method, getString(body, "reference"), idem, u.ID, store.Now())
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("余额不足，扣款未执行")
		}
		paymentID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		newPaid := paid + amount
		newStatus := "partial"
		if newPaid == total {
			newStatus = "paid"
		}
		if _, err = tx.Exec(`UPDATE sales_orders SET paid_cents=?,status=?,closed_at=CASE WHEN ?='paid' THEN ? ELSE closed_at END WHERE id=?`,
			newPaid, newStatus, newStatus, store.Now(), orderID); err != nil {
			return err
		}
		if newStatus == "paid" {
			// 收满后把来源预约置为已付款，日历上的红块才会变绿。
			_, err = tx.Exec(`UPDATE appointments SET status='paid',updated_at=?
				WHERE id IN (SELECT so.appointment_id FROM service_orders so
					JOIN sales_orders o2 ON o2.service_order_id=so.id
					WHERE o2.id=? AND so.appointment_id IS NOT NULL)`, store.Now(), orderID)
		}
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "收款登记失败: "+err.Error())
		return
	}
	s.audit(u, "create", "payment", paymentID, fmt.Sprintf("order=%d amount=%d", orderID, amount))
	writeOK(w, map[string]interface{}{"id": paymentID})
}

// handleRefunds 退款登记：关联原订单/支付，不删除原始记录。
func (s *Server) handleRefunds(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method == http.MethodGet {
		if !s.require(w, u, "order.read") {
			return
		}
		s.listOrError(w, `SELECT r.*,o.order_no FROM refunds r JOIN sales_orders o ON o.id=r.order_id ORDER BY r.id DESC LIMIT 200`)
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
	orderID, paymentID, amount := getInt64(body, "order_id"), getInt64(body, "payment_id"), getInt64(body, "amount_cents")
	if orderID <= 0 || amount <= 0 {
		writeError(w, http.StatusBadRequest, "订单和退款金额必填")
		return
	}
	var refundID, toBalance int64
	err := store.ExecTx(s.store.DB(), func(tx *sql.Tx) error {
		var paid, memberID int64
		if err := tx.QueryRow(`SELECT paid_cents,COALESCE(member_id,0) FROM sales_orders WHERE id=?`, orderID).Scan(&paid, &memberID); err != nil {
			return fmt.Errorf("订单不存在: %w", err)
		}
		var refunded int64
		if err := tx.QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM refunds WHERE order_id=? AND status='completed'`, orderID).Scan(&refunded); err != nil {
			return err
		}
		if refunded+amount > paid {
			return fmt.Errorf("退款金额超过已收金额：已退 %d 分，本次 %d 分，已收 %d 分", refunded, amount, paid)
		}
		res, err := tx.Exec(`INSERT INTO refunds(order_id,payment_id,amount_cents,reason,status,requested_by,approved_by,created_at,approved_at)
			VALUES(?,?,?,?,?,?,?,?,?)`, orderID, nullableID(paymentID), amount, getString(body, "reason"), "completed", u.ID, u.ID, store.Now(), store.Now())
		if err != nil {
			return err
		}
		if refundID, err = res.LastInsertId(); err != nil {
			return err
		}
		// 原路退回：这张单用余额付的部分必须先退回余额（余额不能变现），
		// 超出余额支付额的部分才按现金退，线下付给顾客。
		if memberID > 0 {
			var balancePaid, alreadyBack int64
			if err := tx.QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM payments WHERE order_id=? AND method='balance'`, orderID).Scan(&balancePaid); err != nil {
				return err
			}
			if err := tx.QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM balance_adjusts
				WHERE kind='refund' AND ref_type='sales_order' AND ref_id=?`, orderID).Scan(&alreadyBack); err != nil {
				return err
			}
			toBalance = amount
			if quota := balancePaid - alreadyBack; toBalance > quota {
				toBalance = quota
			}
			if toBalance > 0 {
				if _, err := tx.Exec(`INSERT INTO balance_adjusts(member_id,kind,amount_cents,ref_type,ref_id,reason,created_by,created_at)
					VALUES(?,?,?,'sales_order',?,?,?,?)`,
					memberID, "refund", toBalance, orderID, "订单退款退回余额", u.ID, store.Now()); err != nil {
					return err
				}
			}
		}
		newPaid := paid - amount
		status := "partial_refund"
		if newPaid == 0 {
			status = "refunded"
		}
		_, err = tx.Exec(`UPDATE sales_orders SET paid_cents=?,status=? WHERE id=?`, newPaid, status, orderID)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "退款登记失败: "+err.Error())
		return
	}
	s.audit(u, "refund", "sales_order", orderID, fmt.Sprintf("refund=%d amount=%d to_balance=%d", refundID, amount, toBalance))
	writeOK(w, map[string]interface{}{"id": refundID, "to_balance_cents": toBalance, "cash_cents": amount - toBalance})
}

// handleReports 经营报表：按营业日切换点统计收款、订单、项目销量和员工业绩。
func (s *Server) handleReports(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	if !s.require(w, u, "report.read") {
		return
	}
	if len(rest) > 0 && rest[0] == "range" {
		s.handleReportRange(w, r)
		return
	}
	date := r.URL.Query().Get("date")
	start, end := s.dayRange(date)
	var paidCents, cashInCents, refundCents, refundBalanceCents, rechargeCents, orderCount int64
	err := s.store.DB().QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM payments WHERE created_at>=? AND created_at<?`, start, end).Scan(&paidCents)
	if err == nil {
		err = s.store.DB().QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM payments WHERE method<>'balance' AND created_at>=? AND created_at<?`, start, end).Scan(&cashInCents)
	}
	if err == nil {
		err = s.store.DB().QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM refunds WHERE created_at>=? AND created_at<?`, start, end).Scan(&refundCents)
	}
	if err == nil {
		err = s.store.DB().QueryRow(`SELECT COALESCE(SUM(amount_cents),0) FROM balance_adjusts WHERE kind='refund' AND created_at>=? AND created_at<?`, start, end).Scan(&refundBalanceCents)
	}
	if err == nil {
		err = s.store.DB().QueryRow(`SELECT COALESCE(SUM(paid_cents),0) FROM recharge_orders WHERE created_at>=? AND created_at<?`, start, end).Scan(&rechargeCents)
	}
	if err == nil {
		err = s.store.DB().QueryRow(`SELECT COUNT(*) FROM sales_orders WHERE created_at>=? AND created_at<?`, start, end).Scan(&orderCount)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "统计失败: "+err.Error())
		return
	}
	itemStats, _ := queryMaps(s.store.DB(), `SELECT oi.name_snapshot AS name,SUM(oi.qty) AS qty,SUM(oi.amount_cents) AS amount_cents
		FROM sales_order_items oi JOIN sales_orders o ON o.id=oi.order_id
		WHERE o.created_at>=? AND o.created_at<? GROUP BY oi.name_snapshot ORDER BY amount_cents DESC`, start, end)
	staffStats, _ := queryMaps(s.store.DB(), `SELECT st.name AS staff_name,COUNT(*) AS order_count,COALESCE(SUM(o.total_cents),0) AS amount_cents
		FROM sales_orders o LEFT JOIN service_orders so ON so.id=o.service_order_id
		LEFT JOIN staff st ON st.id=so.staff_id
		WHERE o.created_at>=? AND o.created_at<? GROUP BY st.name ORDER BY amount_cents DESC`, start, end)
	// 口径说明：
	//   paid_cents      营业额（现金 + 刷卡 + 余额 全部收款）
	//   cash_in_cents   其中的现金类收款（不含余额支付）
	//   balance_paid    其中用余额抵扣的部分
	//   recharge_cents  充值实收，属预收款，不是营业额
	//   现金退款 = refund_cents - refund_to_balance_cents
	writeOK(w, map[string]interface{}{
		"business_day":            s.cfg.BusinessDay(time.Now()),
		"range_start":             start,
		"range_end":               end,
		"paid_cents":              paidCents,
		"cash_in_cents":           cashInCents,
		"balance_paid_cents":      paidCents - cashInCents,
		"recharge_cents":          rechargeCents,
		"refund_cents":            refundCents,
		"refund_to_balance_cents": refundBalanceCents,
		"net_cents":               paidCents - refundCents,
		"cash_net_cents":          cashInCents - (refundCents - refundBalanceCents),
		"order_count":             orderCount,
		"item_stats":              itemStats,
		"staff_stats":             staffStats,
	})
}

// handleReportRange 按营业日区间汇总，供历史收益查询使用。
// start/end 均为营业日（YYYY-MM-DD）、闭区间，不传则默认最近 7 天。
// 每天归属沿用配置的营业日切换点，口径与单日报表保持一致。
func (s *Server) handleReportRange(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	endDay := strings.TrimSpace(q.Get("end"))
	if endDay == "" {
		endDay = s.cfg.BusinessDay(time.Now())
	}
	startDay := strings.TrimSpace(q.Get("start"))
	if startDay == "" {
		if t, err := time.ParseInLocation("2006-01-02", endDay, time.Local); err == nil {
			startDay = t.AddDate(0, 0, -6).Format("2006-01-02")
		}
	}
	startT, err := time.ParseInLocation("2006-01-02", startDay, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "开始日期格式应为 YYYY-MM-DD")
		return
	}
	endT, err := time.ParseInLocation("2006-01-02", endDay, time.Local)
	if err != nil {
		writeError(w, http.StatusBadRequest, "结束日期格式应为 YYYY-MM-DD")
		return
	}
	if startT.After(endT) {
		writeError(w, http.StatusBadRequest, "开始日期不能晚于结束日期")
		return
	}
	if endT.Sub(startT) > 366*24*time.Hour {
		writeError(w, http.StatusBadRequest, "单次查询跨度不能超过一年")
		return
	}

	startAt, _ := s.dayRange(startDay)
	_, endAt := s.dayRange(endDay)

	type bucket struct{ paid, cash, recharge, refund, orders int64 }
	buckets := map[string]*bucket{}
	days := make([]string, 0, 370)
	for d := startT; !d.After(endT); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		buckets[key] = &bucket{}
		days = append(days, key)
	}

	var paidCents, cashCents, rechargeCents, refundCents, orderCount int64
	sum := func(query string, kind int) {
		rows, err := s.store.DB().Query(query, startAt, endAt)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var created string
			var amount int64
			if err := rows.Scan(&created, &amount); err != nil {
				continue
			}
			t, err := time.Parse(time.RFC3339, created)
			if err != nil {
				continue
			}
			b, ok := buckets[s.cfg.BusinessDay(t)]
			if !ok {
				continue
			}
			switch kind {
			case 2:
				b.orders++
				orderCount++
			case 3: // 现金类收款（不含余额支付）
				b.cash += amount
				cashCents += amount
			case 4: // 充值实收（预收款）
				b.recharge += amount
				rechargeCents += amount
			case 1:
				b.refund += amount
				refundCents += amount
			default:
				b.paid += amount
				paidCents += amount
			}
		}
	}
	sum(`SELECT created_at, amount_cents FROM payments WHERE created_at>=? AND created_at<?`, 0)
	sum(`SELECT created_at, amount_cents FROM payments WHERE method<>'balance' AND created_at>=? AND created_at<?`, 3)
	sum(`SELECT created_at, paid_cents FROM recharge_orders WHERE created_at>=? AND created_at<?`, 4)
	sum(`SELECT created_at, amount_cents FROM refunds WHERE created_at>=? AND created_at<?`, 1)
	sum(`SELECT created_at, 1 FROM sales_orders WHERE created_at>=? AND created_at<?`, 2)

	daily := make([]map[string]interface{}, 0, len(days))
	for _, key := range days {
		b := buckets[key]
		daily = append(daily, map[string]interface{}{
			"date":           key,
			"paid_cents":     b.paid,
			"cash_in_cents":  b.cash,
			"recharge_cents": b.recharge,
			"refund_cents":   b.refund,
			"net_cents":      b.paid - b.refund,
			"order_count":    b.orders,
		})
	}

	itemStats, _ := queryMaps(s.store.DB(), `SELECT oi.name_snapshot AS name,SUM(oi.qty) AS qty,SUM(oi.amount_cents) AS amount_cents
		FROM sales_order_items oi JOIN sales_orders o ON o.id=oi.order_id
		WHERE o.created_at>=? AND o.created_at<? GROUP BY oi.name_snapshot ORDER BY amount_cents DESC`, startAt, endAt)
	staffStats, _ := queryMaps(s.store.DB(), `SELECT st.name AS staff_name,COUNT(*) AS order_count,COALESCE(SUM(o.total_cents),0) AS amount_cents
		FROM sales_orders o LEFT JOIN service_orders so ON so.id=o.service_order_id
		LEFT JOIN staff st ON st.id=so.staff_id
		WHERE o.created_at>=? AND o.created_at<? GROUP BY st.name ORDER BY amount_cents DESC`, startAt, endAt)

	writeOK(w, map[string]interface{}{
		"range_start":        startDay,
		"range_end":          endDay,
		"paid_cents":         paidCents,
		"cash_in_cents":      cashCents,
		"balance_paid_cents": paidCents - cashCents,
		"recharge_cents":     rechargeCents,
		"refund_cents":       refundCents,
		"net_cents":          paidCents - refundCents,
		"order_count":        orderCount,
		"daily":              daily,
		"item_stats":         itemStats,
		"staff_stats":        staffStats,
	})
}

func (s *Server) dayRange(day string) (string, string) {
	t, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil || day == "" {
		t = time.Now()
	}
	start := time.Date(t.Year(), t.Month(), t.Day(), s.cfg.BusinessDayCutoff, 0, 0, 0, time.Local)
	if t.Hour() < s.cfg.BusinessDayCutoff {
		start = start.AddDate(0, 0, -1)
	}
	return start.Format(time.RFC3339), start.Add(24 * time.Hour).Format(time.RFC3339)
}

func nullableID(id int64) interface{} {
	if id <= 0 {
		return nil
	}
	return id
}

func randomKey(prefix string) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s := strings.ToUpper(hex.EncodeToString(b))
	if prefix == "" {
		return time.Now().Format("060102") + "-" + s, nil
	}
	return prefix + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + s, nil
}
