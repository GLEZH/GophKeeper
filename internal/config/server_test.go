package config

import (
	"os"
	"testing"
)

func TestNewServer(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		clearEnv(t)
		cfg, err := NewServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RunAddress != "localhost:3200" || cfg.AuthSecret != "" || cfg.DatabaseURI != "" || cfg.CertFile != "" || cfg.KeyFile != "" {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	t.Run("flags", func(t *testing.T) {
		clearEnv(t)
		cfg, err := NewServer([]string{"-a", "flag:3200", "-d", "flag-db", "-s", "flag-secret", "-cert", "flag-cert", "-key", "flag-key"})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RunAddress != "flag:3200" || cfg.DatabaseURI != "flag-db" || cfg.AuthSecret != "flag-secret" || cfg.CertFile != "flag-cert" || cfg.KeyFile != "flag-key" {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	t.Run("env", func(t *testing.T) {
		setServerEnv(t)
		cfg, err := NewServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RunAddress != "env:3201" || cfg.DatabaseURI != "env-db" || cfg.AuthSecret != "env-secret" || cfg.CertFile != "env-cert" || cfg.KeyFile != "env-key" {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	t.Run("flags win over env", func(t *testing.T) {
		setServerEnv(t)
		cfg, err := NewServer([]string{"-a", "flag:3200", "-d", "flag-db", "-s", "flag-secret", "-cert", "flag-cert", "-key", "flag-key"})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RunAddress != "flag:3200" || cfg.DatabaseURI != "flag-db" || cfg.AuthSecret != "flag-secret" || cfg.CertFile != "flag-cert" || cfg.KeyFile != "flag-key" {
			t.Fatalf("unexpected config: %+v", cfg)
		}
		if cfg, err = NewServer([]string{"-a", "flag:3200"}); err != nil || cfg.RunAddress != "flag:3200" || cfg.AuthSecret != "env-secret" {
			t.Fatalf("one flag with env = %+v, %v", cfg, err)
		}
	})

	t.Run("database URI from parts", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("DB_HOST", "db")
		t.Setenv("DB_PORT", "6432")
		t.Setenv("DB_USER", "gophkeeper")
		t.Setenv("DB_PASSWORD", "p@ss word")
		t.Setenv("DB_TABLE_NAME", "keeper")
		cfg, err := NewServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		want := "postgres://gophkeeper:p%40ss%20word@db:6432/keeper?sslmode=disable"
		if cfg.DatabaseURI != want {
			t.Fatalf("DatabaseURI = %s, want %s", cfg.DatabaseURI, want)
		}
	})

	t.Run("database URI parts defaults", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("DB_PORT", "5432")
		t.Setenv("DB_USER", "gophkeeper")
		t.Setenv("DB_TABLE_NAME", "gophkeeper")
		cfg, err := NewServer(nil)
		if err != nil {
			t.Fatal(err)
		}
		want := "postgres://gophkeeper@localhost:5432/gophkeeper?sslmode=disable"
		if cfg.DatabaseURI != want {
			t.Fatalf("DatabaseURI = %s, want %s", cfg.DatabaseURI, want)
		}
		t.Setenv("DB_SSLMODE", "require")
		t.Setenv("DATABASE_URI", "postgres://explicit")
		if cfg, err = NewServer(nil); err != nil || cfg.DatabaseURI != "postgres://explicit" {
			t.Fatalf("DATABASE_URI must win: %+v, %v", cfg, err)
		}
	})

	t.Run("incomplete database parts", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("DB_USER", "gophkeeper")
		t.Setenv("DB_PASSWORD", "gophkeeper")
		cfg, err := NewServer(nil)
		if err != nil || cfg.DatabaseURI != "" {
			t.Fatalf("DatabaseURI = %q, %v", cfg.DatabaseURI, err)
		}
	})

	t.Run("errors", func(t *testing.T) {
		clearEnv(t)
		if _, err := NewServer([]string{"-unknown"}); err == nil {
			t.Fatal("unknown flag error = nil")
		}
	})
}

func setServerEnv(t *testing.T) {
	t.Helper()
	clearEnv(t)
	t.Setenv("RUN_ADDRESS", "env:3201")
	t.Setenv("DATABASE_URI", "env-db")
	t.Setenv("AUTH_SECRET", "env-secret")
	t.Setenv("TLS_CERT_FILE", "env-cert")
	t.Setenv("TLS_KEY_FILE", "env-key")
}

func clearEnv(t *testing.T) {
	t.Helper()
	keys := []string{
		"RUN_ADDRESS", "DATABASE_URI", "AUTH_SECRET", "TLS_CERT_FILE", "TLS_KEY_FILE",
		"DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_TABLE_NAME", "DB_SSLMODE",
		"GOPHKEEPER_ADDRESS", "GOPHKEEPER_DATA_DIR", "GOPHKEEPER_CA_FILE", "GOPHKEEPER_PASSWORD",
	}
	for _, key := range keys {
		value, ok := os.LookupEnv(key)
		if ok {
			t.Cleanup(func() { _ = os.Setenv(key, value) })
		} else {
			t.Cleanup(func() { _ = os.Unsetenv(key) })
		}
		_ = os.Unsetenv(key)
	}
}
