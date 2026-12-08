package auth

import "testing"

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("admin123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !VerifyPassword(hash, "admin123") {
		t.Fatal("correct password should verify")
	}
	if VerifyPassword(hash, "wrong-password") {
		t.Fatal("wrong password should not verify")
	}
	if VerifyPassword("not-a-valid-hash", "admin123") {
		t.Fatal("malformed hash should not verify")
	}
}

func TestRolePermissions(t *testing.T) {
	if !HasPermission("admin", "anything") {
		t.Fatal("admin should have wildcard permission")
	}
	if HasPermission("cashier", "refund.write") {
		t.Fatal("cashier should not approve refunds")
	}
	if !HasPermission("cashier", "payment.write") {
		t.Fatal("cashier should register offline payments")
	}
	if !ValidRole("front_desk") || ValidRole("unknown") {
		t.Fatal("role validation failed")
	}
}
