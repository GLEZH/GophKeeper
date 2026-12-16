package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func runClient(t *testing.T, args ...string) (string, error) {
	t.Helper()
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	var output, prompts bytes.Buffer
	err = run(append([]string{"-d", t.TempDir()}, args...), input, &output, &prompts)
	return output.String(), err
}

func TestRun(t *testing.T) {
	for _, key := range []string{"GOPHKEEPER_ADDRESS", "GOPHKEEPER_DATA_DIR", "GOPHKEEPER_CA_FILE", "GOPHKEEPER_INSECURE", "GOPHKEEPER_PASSWORD"} {
		value, ok := os.LookupEnv(key)
		if ok {
			t.Cleanup(func() { _ = os.Setenv(key, value) })
		}
		_ = os.Unsetenv(key)
	}
	buildVersion, buildDate, buildCommit = "v1.0.0", "2026-12-16T10:00:00Z", "abc1234"
	t.Cleanup(func() { buildVersion, buildDate, buildCommit = "", "", "" })

	output, err := runClient(t, "version")
	want := "Build version: v1.0.0\nBuild date: 2026-12-16T10:00:00Z\nBuild commit: abc1234\n"
	if err != nil || output != want {
		t.Fatalf("version = %q, %v, want %q", output, err, want)
	}
	if output, err = runClient(t); err != nil || !strings.Contains(output, "Usage:") {
		t.Fatalf("usage = %q, %v", output, err)
	}
	if _, err = runClient(t, "-h"); err != nil {
		t.Fatalf("help error = %v", err)
	}
	if _, err = runClient(t, "-unknown"); err == nil {
		t.Fatal("unknown flag error = nil")
	}
	if _, err = runClient(t, "unknown"); err == nil {
		t.Fatal("unknown command error = nil")
	}
	if _, err = runClient(t, "list"); err == nil {
		t.Fatal("list without a master password error = nil")
	}
}
