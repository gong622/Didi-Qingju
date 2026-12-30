package configx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-kratos/kratos/v2/config"
)

func TestExpandEnvReplacesKnownAndUnsetsUnknown(t *testing.T) {
	t.Setenv("QINGJU_TEST_SECRET", "injected-secret")
	in := []byte("secret: \"${QINGJU_TEST_SECRET}\"\nother: \"${QINGJU_MISSING_VAR}\"\n")
	out := string(ExpandEnv(in))
	if !strings.Contains(out, "secret: \"injected-secret\"") {
		t.Fatalf("expected env expansion, got %q", out)
	}
	if !strings.Contains(out, "other: \"\"") {
		t.Fatalf("missing env should expand to empty, got %q", out)
	}
}

func TestNewFileSourceExpandsEnv(t *testing.T) {
	t.Setenv("QINGJU_TEST_DSN", "user:pass@tcp(db:3306)/qingju_demo")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("data:\n  source: \"${QINGJU_TEST_DSN}\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	kvs, err := NewFileSource(path).Load()
	if err != nil {
		t.Fatalf("load source: %v", err)
	}
	if len(kvs) != 1 || !strings.Contains(string(kvs[0].Value), "user:pass@tcp(db:3306)/qingju_demo") {
		t.Fatalf("unexpected expanded config: %+v", kvs)
	}
}

func TestValidateProdSecret(t *testing.T) {
	t.Setenv("APP_ENV", "dev")
	if err := ValidateProdSecret(""); err != nil {
		t.Fatalf("dev should not require secret: %v", err)
	}
	t.Setenv("APP_ENV", "prod")
	if err := ValidateProdSecret(""); err == nil {
		t.Fatal("prod without secret should fail fast")
	}
	if err := ValidateProdSecret("strong-secret"); err != nil {
		t.Fatalf("prod with injected secret should pass: %v", err)
	}
}

// TestProdConfigsRequireInjectedEnv 验证全部服务的生产配置在环境变量注入后可解析且密钥非空
func TestProdConfigsRequireInjectedEnv(t *testing.T) {
	t.Setenv("APP_ENV", "prod")
	t.Setenv("JWT_SECRET", "injected-jwt-secret")
	t.Setenv("MYSQL_DSN", "user:pass@tcp(db:3306)/qingju_demo")
	t.Setenv("LLM_API_KEY", "")

	files, err := filepath.Glob("../../app/*/configs/config.prod.yaml")
	if err != nil || len(files) != 8 {
		t.Fatalf("expected 8 prod configs, got %d (err=%v)", len(files), err)
	}
	for _, path := range files {
		c := config.New(config.WithSource(NewFileSource(path)))
		if err := c.Load(); err != nil {
			t.Fatalf("load %s: %v", path, err)
		}
		var cfg struct {
			Auth struct{ Secret string }
			Data struct {
				Database struct{ Source string }
			}
		}
		if err := c.Scan(&cfg); err != nil {
			t.Fatalf("scan %s: %v", path, err)
		}
		if cfg.Auth.Secret != "injected-jwt-secret" {
			t.Fatalf("%s auth.secret = %q, want injected value", path, cfg.Auth.Secret)
		}
		if cfg.Data.Database.Source != "user:pass@tcp(db:3306)/qingju_demo" {
			t.Fatalf("%s database.source = %q, want injected value", path, cfg.Data.Database.Source)
		}
		if err := ValidateProdSecret(cfg.Auth.Secret); err != nil {
			t.Fatalf("%s prod secret validation failed: %v", path, err)
		}
		c.Close()
	}
}
