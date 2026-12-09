package config

import (
	"strings"
	"testing"
)

func TestTurnstileConfigValidation(t *testing.T) {
	if _, err := loadAll(t, validConfig+"\n[turnstile]\n"); err != nil {
		t.Fatalf("未启用 Turnstile 时 secret 可以留空: %v", err)
	}

	if _, err := loadAll(t, validConfig+"\n[turnstile]\nenabled = true\n"); err == nil ||
		!strings.Contains(err.Error(), "Secret") {
		t.Fatalf("启用 Turnstile 但缺少 secret 应当报错，得到 %v", err)
	}

	if _, err := loadAll(t, validConfig+`
[turnstile]
enabled = true
secret = "test-secret"
`); err == nil || !strings.Contains(err.Error(), "AllowedHostnames") {
		t.Fatalf("启用 Turnstile 但缺少主机名白名单应当报错，得到 %v", err)
	}

	cfg, err := loadAll(t, validConfig+`
[turnstile]
enabled = true
secret = "test-secret"
allowed_hostnames = ["seatide.net"]
`)
	if err != nil {
		t.Fatalf("合法 Turnstile 配置加载失败: %v", err)
	}
	if !cfg.Turnstile.Enabled || cfg.Turnstile.Secret != "test-secret" {
		t.Fatalf("Turnstile 配置未生效: %+v", cfg.Turnstile)
	}
}
