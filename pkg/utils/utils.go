// Package utils 通用工具函数：加密、时间、格式校验。
package utils

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"regexp"
	"time"
)

var phoneRe = regexp.MustCompile(`^1[3-9]\d{9}$`)

// ValidatePhone 校验中国大陆手机号
func ValidatePhone(phone string) bool {
	return phoneRe.MatchString(phone)
}

// PBKDF2 参数：210000 轮 HMAC-SHA256，派生 32 字节（64 位 hex），与 users.password_hash varchar(64) 兼容。
const (
	pbkdf2Iterations = 210000
	pbkdf2KeyLen     = 32
)

// HashPassword 密码慢哈希（PBKDF2-HMAC-SHA256 + 独立盐）。
func HashPassword(password, salt string) string {
	dk, err := pbkdf2.Key(sha256.New, password, []byte(salt), pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return sha256Hex([]byte(salt + ":" + password))
	}
	return hex.EncodeToString(dk)
}

// VerifyPassword 校验密码；兼容历史 SHA-256 + 盐格式的存量哈希。
func VerifyPassword(password, salt, hash string) bool {
	dk, err := pbkdf2.Key(sha256.New, password, []byte(salt), pbkdf2Iterations, pbkdf2KeyLen)
	if err == nil && subtle.ConstantTimeCompare([]byte(hex.EncodeToString(dk)), []byte(hash)) == 1 {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(sha256Hex([]byte(salt+":"+password))), []byte(hash)) == 1
}

// sha256Hex SHA-256 摘要 hex
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// RandomToken 生成 n 字节的随机 hex 字符串
func RandomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NowUnix 毫秒时间戳
func NowUnix() int64 {
	return time.Now().UnixMilli()
}

// FormatTime 统一时间格式化
func FormatTime(t time.Time) string {
	return t.Format("2006-01-02 15:04:05")
}
