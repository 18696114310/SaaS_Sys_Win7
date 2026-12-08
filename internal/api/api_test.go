package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"saas_sys_win7/internal/config"
	"saas_sys_win7/internal/logx"
	"saas_sys_win7/internal/store"
)

func testServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Addr:              "127.0.0.1:0",
		DataDir:           dir,
		DBPath:            filepath.Join(dir, "saas.db"),
		LogPath:           filepath.Join(dir, "test.log"),
		BackupDir:         filepath.Join(dir, "backups"),
		SessionTTL:        3600000000000,
		BusinessDayCutoff: 20,
		Version:           "test",
	}
	log := logx.New(cfg.LogPath)
	st, err := store.Open(cfg, log)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	if err := st.StartupCheck(); err != nil {
		t.Fatalf("StartupCheck: %v", err)
	}
	srv, err := New(st, cfg, log)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		_ = srv.store.Close()
		_ = srv.log.Close()
	})
	return httptest.NewServer(srv), srv
}

func call(t *testing.T, s *httptest.Server, method, path, token string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, s.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return resp.StatusCode, out
}

func num(v interface{}) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	default:
		return 0
	}
}

func TestBusinessFlow(t *testing.T) {
	s, _ := testServer(t)
	defer s.Close()

	if code, body := call(t, s, "GET", "/health", "", nil); code != 200 || body["ok"] != true {
		t.Fatalf("health %d %v", code, body)
	}
	code, body := call(t, s, "GET", "/api/members", "", nil)
	if code != 401 {
		t.Fatalf("unauthorized should be 401, got %d", code)
	}
	code, body = call(t, s, "POST", "/api/login", "", map[string]string{"username": "admin", "password": "admin123"})
	if code != 200 {
		t.Fatalf("login %d %v", code, body)
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatal("empty token")
	}

	code, body = call(t, s, "POST", "/api/members", token, map[string]interface{}{"name": "张三", "phone": "13800000000"})
	if code != 200 {
		t.Fatalf("create member %d %v", code, body)
	}
	memberID := num(body["id"])

	code, body = call(t, s, "POST", "/api/services", token, map[string]interface{}{"name": "测试洗剪吹", "price_cents": 1000, "duration_min": 30})
	if code != 200 {
		t.Fatalf("create service %d %v", code, body)
	}
	serviceID := num(body["id"])

	orderBody := map[string]interface{}{
		"member_id":       memberID,
		"idempotency_key": "test-order-1",
		"items":           []map[string]interface{}{{"service_item_id": serviceID, "qty": 1}},
	}
	code, body = call(t, s, "POST", "/api/orders", token, orderBody)
	if code != 200 || num(body["total_cents"]) != 1000 {
		t.Fatalf("create order %d %v", code, body)
	}
	orderID := num(body["id"])

	payBody := map[string]interface{}{
		"order_id": orderID, "amount_cents": 1000, "method": "cash", "idempotency_key": "test-pay-1",
	}
	code, body = call(t, s, "POST", "/api/payments", token, payBody)
	if code != 200 {
		t.Fatalf("payment %d %v", code, body)
	}
	code, body = call(t, s, "POST", "/api/payments", token, payBody)
	if code != 200 || body["already_exists"] != true {
		t.Fatalf("duplicate payment should be idempotent: %d %v", code, body)
	}

	code, body = call(t, s, "GET", "/api/orders/"+itoa(orderID), token, nil)
	if code != 200 || num(body["order"].(map[string]interface{})["paid_cents"]) != 1000 {
		t.Fatalf("order detail %d %v", code, body)
	}

	if code, body = call(t, s, "GET", "/api/reports/daily", token, nil); code != 200 {
		t.Fatalf("report %d %v", code, body)
	}
	if code, body = call(t, s, "POST", "/api/backup", token, map[string]interface{}{}); code != 200 {
		t.Fatalf("backup %d %v", code, body)
	}
	if code, body = call(t, s, "POST", "/api/close-day", token, map[string]interface{}{}); code != 200 || body["shutdown_ready"] != true {
		t.Fatalf("close-day %d %v", code, body)
	}
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
