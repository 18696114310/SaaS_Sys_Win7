package api

import (
	"testing"
)

// TestRechargeFlow 会员储值的完整链路：
// 充值（实收与到账分开）→ 余额查询 → 余额支付 → 余额不足被拒 → 退款原路退回余额。
func TestRechargeFlow(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()

	code, body := call(t, s, "POST", "/api/login", "", map[string]string{"username": "admin", "password": "admin123"})
	if code != 200 {
		t.Fatalf("login %d %v", code, body)
	}
	token, _ := body["token"].(string)

	code, body = call(t, s, "POST", "/api/members", token, map[string]interface{}{"name": "储值客", "phone": "13900000001"})
	if code != 200 {
		t.Fatalf("create member %d %v", code, body)
	}
	memberID := num(body["id"])

	code, body = call(t, s, "POST", "/api/services", token, map[string]interface{}{"name": "剪发", "price_cents": 10000, "duration_min": 30})
	if code != 200 {
		t.Fatalf("create service %d %v", code, body)
	}
	serviceID := num(body["id"])

	// 充值：实收 1000 元（100000 分），赠送 200 元，到账 1200 元。
	code, body = call(t, s, "POST", "/api/recharges", token, map[string]interface{}{
		"member_id": memberID, "paid_cents": 100000, "gift_cents": 20000, "method": "cash",
		"idempotency_key": "rc-test-1",
	})
	if code != 200 {
		t.Fatalf("recharge %d %v", code, body)
	}
	if got := num(body["credit_cents"]); got != 120000 {
		t.Fatalf("到账应为 120000，得到 %d", got)
	}
	if got := num(body["gift_cents"]); got != 20000 {
		t.Fatalf("赠送应为 20000，得到 %d", got)
	}
	if got := num(body["balance_cents"]); got != 120000 {
		t.Fatalf("充值后余额应为 120000，得到 %d", got)
	}

	// 同一幂等键重放不应重复加钱。
	code, body = call(t, s, "POST", "/api/recharges", token, map[string]interface{}{
		"member_id": memberID, "paid_cents": 100000, "gift_cents": 20000, "method": "cash",
		"idempotency_key": "rc-test-1",
	})
	if code != 200 || body["already_exists"] != true {
		t.Fatalf("充值幂等重放应返回 already_exists，得到 %d %v", code, body)
	}

	code, body = call(t, s, "GET", "/api/members/"+itoa(memberID)+"/balance", token, nil)
	if code != 200 {
		t.Fatalf("balance %d %v", code, body)
	}
	if got := num(body["balance_cents"]); got != 120000 {
		t.Fatalf("重放后余额仍应为 120000，得到 %d", got)
	}

	// 开一张 100 元的单，先用余额付 60、现金补 40。
	code, body = call(t, s, "POST", "/api/orders", token, map[string]interface{}{
		"member_id": memberID, "idempotency_key": "rc-order-1",
		"items": []map[string]interface{}{{"service_item_id": serviceID, "qty": 1}},
	})
	if code != 200 {
		t.Fatalf("create order %d %v", code, body)
	}
	orderID := num(body["id"])
	if got := num(body["total_cents"]); got != 10000 {
		t.Fatalf("订单应收应为 10000，得到 %d", got)
	}

	code, body = call(t, s, "POST", "/api/payments", token, map[string]interface{}{
		"order_id": orderID, "amount_cents": 6000, "method": "balance", "idempotency_key": "rc-pay-1",
	})
	if code != 200 {
		t.Fatalf("余额支付 %d %v", code, body)
	}
	code, body = call(t, s, "POST", "/api/payments", token, map[string]interface{}{
		"order_id": orderID, "amount_cents": 4000, "method": "cash", "idempotency_key": "rc-pay-2",
	})
	if code != 200 {
		t.Fatalf("现金补差 %d %v", code, body)
	}

	code, body = call(t, s, "GET", "/api/members/"+itoa(memberID)+"/balance", token, nil)
	if got := num(body["balance_cents"]); got != 114000 {
		t.Fatalf("扣款后余额应为 114000，得到 %d", got)
	}

	// 余额不足必须挡住，且不能扣钱。
	code, body = call(t, s, "POST", "/api/orders", token, map[string]interface{}{
		"member_id": memberID, "idempotency_key": "rc-order-2",
		"items": []map[string]interface{}{{"service_item_id": serviceID, "qty": 20}},
	})
	if code != 200 {
		t.Fatalf("create big order %d %v", code, body)
	}
	bigOrder := num(body["id"])
	code, body = call(t, s, "POST", "/api/payments", token, map[string]interface{}{
		"order_id": bigOrder, "amount_cents": 200000, "method": "balance", "idempotency_key": "rc-pay-3",
	})
	if code == 200 {
		t.Fatalf("余额不足应当被拒绝，却成功了：%v", body)
	}
	code, body = call(t, s, "GET", "/api/members/"+itoa(memberID)+"/balance", token, nil)
	if got := num(body["balance_cents"]); got != 114000 {
		t.Fatalf("被拒后余额不应变化，得到 %d", got)
	}

	// 退款：这张单付过 6000 余额，退 6000 应全部回到余额。
	code, body = call(t, s, "POST", "/api/refunds", token, map[string]interface{}{
		"order_id": orderID, "amount_cents": 6000, "reason": "测试退款",
	})
	if code != 200 {
		t.Fatalf("refund %d %v", code, body)
	}
	if got := num(body["to_balance_cents"]); got != 6000 {
		t.Fatalf("退款应全额退回余额 6000，得到 %d", got)
	}
	if got := num(body["cash_cents"]); got != 0 {
		t.Fatalf("不应有现金退款，得到 %d", got)
	}
	code, body = call(t, s, "GET", "/api/members/"+itoa(memberID)+"/balance", token, nil)
	if got := num(body["balance_cents"]); got != 120000 {
		t.Fatalf("退款后余额应为 120000，得到 %d", got)
	}

	// 档位：新增后能在列表里看到，停用后消失。
	code, body = call(t, s, "POST", "/api/recharge-plans", token, map[string]interface{}{
		"name": "充300送50", "paid_cents": 30000, "credit_cents": 35000,
	})
	if code != 200 {
		t.Fatalf("create plan %d %v", code, body)
	}
	planID := num(body["id"])
	code, body = call(t, s, "POST", "/api/recharge-plans/"+itoa(planID), token, map[string]interface{}{"action": "disable"})
	if code != 200 {
		t.Fatalf("disable plan %d %v", code, body)
	}
	code, body = call(t, s, "GET", "/api/recharge-plans", token, nil)
	if code != 200 {
		t.Fatalf("list plans %d %v", code, body)
	}
	items, _ := body["items"].([]interface{})
	for _, it := range items {
		m, _ := it.(map[string]interface{})
		if num(m["id"]) == planID {
			t.Fatalf("停用的档位不应出现在列表里")
		}
	}
}

// TestBalanceRejectsGuestOrder 散客订单（没有会员）不能用余额支付。
func TestBalanceRejectsGuestOrder(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()

	_, body := call(t, s, "POST", "/api/login", "", map[string]string{"username": "admin", "password": "admin123"})
	token, _ := body["token"].(string)

	_, body = call(t, s, "POST", "/api/services", token, map[string]interface{}{"name": "洗吹", "price_cents": 5000, "duration_min": 20})
	serviceID := num(body["id"])

	code, body := call(t, s, "POST", "/api/orders", token, map[string]interface{}{
		"member_id": 0, "idempotency_key": "guest-order-1",
		"items": []map[string]interface{}{{"service_item_id": serviceID, "qty": 1}},
	})
	if code != 200 {
		t.Fatalf("create order %d %v", code, body)
	}
	orderID := num(body["id"])

	code, body = call(t, s, "POST", "/api/payments", token, map[string]interface{}{
		"order_id": orderID, "amount_cents": 1000, "method": "balance", "idempotency_key": "guest-pay-1",
	})
	if code == 200 {
		t.Fatalf("散客订单不应能用余额支付：%v", body)
	}
}
