// Package configx 提供带环境变量展开的配置源，供生产环境注入密钥与 DSN。
package configx

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/go-kratos/kratos/v2/config"
	"github.com/go-kratos/kratos/v2/config/file"
)

var envPlaceholder = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// ExpandEnv 将配置文本中的 ${VAR} 替换为对应环境变量；未设置时替换为空串，便于启动期校验暴露缺失项。
func ExpandEnv(in []byte) []byte {
	return envPlaceholder.ReplaceAllFunc(in, func(match []byte) []byte {
		name := string(match[2 : len(match)-1])
		return []byte(os.Getenv(name))
	})
}

type envSource struct {
	config.Source
}

// Load 加载原始配置并展开环境变量占位符。
func (s envSource) Load() ([]*config.KeyValue, error) {
	kvs, err := s.Source.Load()
	if err != nil {
		return nil, err
	}
	for _, kv := range kvs {
		kv.Value = ExpandEnv(kv.Value)
	}
	return kvs, nil
}

// NewFileSource 构造支持 ${VAR} 展开的文件配置源。
func NewFileSource(path string) config.Source {
	return envSource{Source: file.NewSource(path)}
}

// ValidateProdSecret 生产环境要求 JWT 密钥已由环境变量注入，防止回退到仓库内置默认值。
func ValidateProdSecret(secret string) error {
	if !strings.EqualFold(os.Getenv("APP_ENV"), "prod") {
		return nil
	}
	if strings.TrimSpace(secret) == "" {
		return fmt.Errorf("APP_ENV=prod requires JWT_SECRET to be injected via environment")
	}
	return nil
}
