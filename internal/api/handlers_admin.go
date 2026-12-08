package api

import (
	"fmt"
	"net/http"
)

// handleMe 返回当前登录账号，页面刷新后靠它恢复右上角身份与按钮权限，
// 不再用前端假造一个 admin 顶上。
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *User) {
	writeOK(w, map[string]interface{}{
		"id": u.ID, "username": u.Username, "role": u.Role, "display_name": u.DisplayName,
	})
}

// handleAdmin 数据维护：把店里跑测试留下的单据清干净，重新开始。
// 只允许店长（admin）账号执行；执行前必须先备份，备份失败就整体不执行。
// scope=business：只清流水（预约、服务单、销售单、收款、退款、日志、营业日），会员与员工、项目保留。
// scope=factory ：连会员、员工、项目分类一起清掉，再写回系统自带的三档会员等级和三个示例项目。
// 账号（users）两种模式都不动，否则清完就没人能登录了。
func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request, u *User, rest []string) {
	if len(rest) == 0 || rest[0] != "reset" {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	if u.Role != "admin" {
		writeError(w, http.StatusForbidden, "只有店长账号可以清空数据")
		return
	}
	var body map[string]interface{}
	if !readJSON(w, r, &body) {
		return
	}
	// 口令必须原样输入，防止误点。
	if getString(body, "confirm") != "清空数据" {
		writeError(w, http.StatusBadRequest, "确认口令不正确：请在确认框里输入「清空数据」四个字")
		return
	}
	scope := getString(body, "scope")
	if scope != "business" && scope != "factory" {
		writeError(w, http.StatusBadRequest, "scope 只能是 business 或 factory")
		return
	}

	// 会员余额是门店欠顾客的钱，清空业务流水的保底做法：先算总余额，不为 0 时必须二次确认。
	var totalBalance int64
	var balanceMembers int64
	_ = s.store.DB().QueryRow(`SELECT COALESCE(SUM(balance_cents),0),COUNT(*) FROM v_member_balance WHERE balance_cents>0`).
		Scan(&totalBalance, &balanceMembers)
	if totalBalance > 0 {
		ack, _ := body["balance_ack"].(bool)
		if !ack {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"还有 %d 位会员的储值余额合计 %.2f 元没有消费完，清空会一并抹掉。确认无误请勾选「已知晓会员余额清零」后再执行。",
				balanceMembers, float64(totalBalance)/100))
			return
		}
	}

	// 先备份，再动手；清空之后还能从备份文件恢复。
	backupName, err := s.store.Backup()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "清空前备份失败，已中止："+err.Error())
		return
	}

	order := []string{
		"sales_order_items", "payments", "refunds", "sales_orders",
		"service_orders", "appointments",
		// 余额流水必须跟着收款记录一起清，否则"充值在、消费没了"会让余额凭空变大。
		"recharge_orders", "balance_adjusts",
		"audit_logs", "business_days",
	}
	if scope == "factory" {
		order = append(order, "members", "staff", "service_items", "service_categories", "member_tiers")
	}
	cleared := make([]string, 0, len(order))
	for _, table := range order {
		if _, err := s.store.DB().Exec(`DELETE FROM ` + table); err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("清空 %s 失败：%s", table, err.Error()))
			return
		}
		cleared = append(cleared, table)
	}
	// factory 模式下把默认会员等级、项目分类和示例项目补回来，不然开单页会是空的。
	if scope == "factory" {
		if err := s.store.Reseed(); err != nil {
			writeError(w, http.StatusInternalServerError, "默认数据重建失败："+err.Error())
			return
		}
	}
	s.audit(u, "reset_data", "system", 0, scope+" backup="+backupName)
	writeOK(w, map[string]interface{}{
		"scope":   scope,
		"backup":  backupName,
		"cleared": cleared,
		"message": "数据已清空，清空前的备份文件：" + backupName,
	})
}
