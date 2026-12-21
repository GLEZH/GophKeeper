package main

import (
	"os"
	"testing"

	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"go.uber.org/zap"
)

func TestBuildInfo(t *testing.T) {
	buildVersion, buildDate, buildCommit = "v1.0.0", "2026-12-16T10:00:00Z", "abc1234"
	t.Cleanup(func() { buildVersion, buildDate, buildCommit = "", "", "" })
	want := buildinfo.Info{Version: "v1.0.0", Date: "2026-12-16T10:00:00Z", Commit: "abc1234"}
	if got := buildInfo(); got != want {
		t.Fatalf("buildInfo() = %+v, want %+v", got, want)
	}
}

func TestRunErrors(t *testing.T) {
	for _, key := range []string{"RUN_ADDRESS", "DATABASE_URI", "AUTH_SECRET", "TLS_CERT_FILE", "TLS_KEY_FILE", "DB_USER", "DB_TABLE_NAME", "DB_PORT"} {
		value, ok := os.LookupEnv(key)
		if ok {
			t.Cleanup(func() { _ = os.Setenv(key, value) })
		}
		_ = os.Unsetenv(key)
	}
	if err := run([]string{"-h"}, zap.NewNop()); err != nil {
		t.Fatalf("run() with -h error = %v", err)
	}
	if err := run([]string{"-unknown"}, zap.NewNop()); err == nil {
		t.Fatal("run() with an unknown flag error = nil")
	}
	if err := run([]string{"-a", "127.0.0.1:0"}, zap.NewNop()); err == nil {
		t.Fatal("run() without a secret error = nil")
	}
}
