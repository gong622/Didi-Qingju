// Package utils 通用工具函数：加密、时间、格式校验。
package utils

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"time"
)

var phoneRe = regexp.MustCompile(`^1[3-9]\d{9}$`)

// ValidatePhone 校验中国大陆手机号
func ValidatePhone(phone string) bool {
	return phoneRe.MatchString(phone)
}

// HashPassword 密码哈希（骨架阶段使用 SHA-256 + 盐；生产应换 bcrypt）
func HashPassword(password, salt string) string {
	return sha256Hex([]byte(salt + ":" + password))
}

// VerifyPassword 校验密码
func VerifyPassword(password, salt, hash string) bool {
	return HashPassword(password, salt) == hash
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
