package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ENVIRONMENT", "")

	cfg := Load("test-service", "9999")

	if cfg.ServiceName != "test-service" {
		t.Errorf("expected ServiceName test-service, got %s", cfg.ServiceName)
	}
	if cfg.Port != "9999" {
		t.Errorf("expected default port 9999, got %s", cfg.Port)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("expected default log level info, got %s", cfg.LogLevel)
	}
	if cfg.Environment != "development" {
		t.Errorf("expected default environment development, got %s", cfg.Environment)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("PORT", "8123")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("ENVIRONMENT", "production")

	cfg := Load("test-service", "9999")

	if cfg.Port != "8123" {
		t.Errorf("expected overridden port 8123, got %s", cfg.Port)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("expected overridden log level debug, got %s", cfg.LogLevel)
	}
	if cfg.Environment != "production" {
		t.Errorf("expected overridden environment production, got %s", cfg.Environment)
	}
}

func TestGetEnvInt(t *testing.T) {
	t.Setenv("SOME_INT", "42")
	if v := GetEnvInt("SOME_INT", 1); v != 42 {
		t.Errorf("expected 42, got %d", v)
	}

	t.Setenv("SOME_INT", "")
	if v := GetEnvInt("SOME_INT", 7); v != 7 {
		t.Errorf("expected fallback 7, got %d", v)
	}

	t.Setenv("SOME_INT", "not-an-int")
	if v := GetEnvInt("SOME_INT", 3); v != 3 {
		t.Errorf("expected fallback 3 on invalid int, got %d", v)
	}
}
