// Package auth 负责密码哈希、会话令牌与角色权限。
// Win7 兼容要点：只使用标准库，避免外部加密运行库；密码派生使用 PBKDF2-HMAC-SHA256。
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const iterations = 100000

// HashPassword 生成 pbkdf2-sha256$迭代次数$盐$摘要 格式的口令哈希。
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk := pbkdf2([]byte(password), salt, iterations, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

// VerifyPassword 校验口令，格式异常或口令错误均返回 false。
func VerifyPassword(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got := pbkdf2([]byte(password), salt, n, len(want))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func pbkdf2(password, salt []byte, iter, keyLen int) []byte {
	var out []byte
	var i uint32 = 1
	for len(out) < keyLen {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(i >> 24), byte(i >> 16), byte(i >> 8), byte(i)})
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for j := 1; j < iter; j++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for k := range t {
				t[k] ^= u[k]
			}
		}
		out = append(out, t...)
		i++
	}
	return out[:keyLen]
}

// NewToken 生成会话令牌（URL 安全十六进制）。
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// 权限清单。admin 拥有全部权限；其他角色按最小必要授权。
var rolePermissions = map[string]map[string]bool{
	"admin": {"*": true},
	"front_desk": {
		"member.read": true, "member.write": true,
		"staff.read": true, "service.read": true,
		"appointment.read": true, "appointment.write": true,
		"service_order.read": true, "service_order.write": true,
		"order.read": true, "order.write": true,
		"payment.write": true, "report.read": true, "system.read": true,
	},
	"stylist": {
		"member.read": true, "staff.read": true, "service.read": true,
		"appointment.read": true, "service_order.read": true,
		"service_order.write": true, "report.read": true, "system.read": true,
	},
	"cashier": {
		"member.read": true, "service.read": true,
		"order.read": true, "order.write": true,
		"payment.write": true, "report.read": true, "system.read": true,
	},
	"maintainer": {
		"system.read": true, "system.write": true,
		"member.read": true, "staff.read": true, "service.read": true,
		"appointment.read": true, "order.read": true, "report.read": true,
	},
}

// HasPermission 检查角色是否拥有权限。
func HasPermission(role, permission string) bool {
	if rolePermissions[role]["*"] {
		return true
	}
	return rolePermissions[role][permission]
}

// ValidRole 校验角色名。
func ValidRole(role string) bool {
	switch role {
	case "admin", "front_desk", "stylist", "cashier", "maintainer":
		return true
	default:
		return false
	}
}

// ErrUnauthorized 统一鉴权错误。
var ErrUnauthorized = errors.New("未登录或会话已过期")
