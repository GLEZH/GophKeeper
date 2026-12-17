package main

import (
	"bytes"
	"os"
	"testing"
)

func TestPrintBuildInfo(t *testing.T) {
	buildVersion, buildDate, buildCommit = "", "", ""
	var output bytes.Buffer
	printBuildInfo(&output)
	want := "Build version: N/A\nBuild date: N/A\nBuild commit: N/A\n"
	if output.String() != want {
		t.Fatalf("printBuildInfo() = %q, want %q", output.String(), want)
	}

	buildVersion, buildDate, buildCommit = "v1.0.0", "2026-12-16T10:00:00Z", "abc1234"
	t.Cleanup(func() { buildVersion, buildDate, buildCommit = "", "", "" })
	output.Reset()
	printBuildInfo(&output)
	want = "Build version: v1.0.0\nBuild date: 2026-12-16T10:00:00Z\nBuild commit: abc1234\n"
	if output.String() != want {
		t.Fatalf("printBuildInfo() = %q, want %q", output.String(), want)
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
	if err := run([]string{"-unknown"}); err == nil {
		t.Fatal("run() with an unknown flag error = nil")
	}
	if err := run([]string{"-a", "127.0.0.1:0"}); err == nil {
		t.Fatal("run() without a secret error = nil")
	}
}
