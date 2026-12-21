package config

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNewClient(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		clearEnv(t)
		cfg, args, err := NewClient(nil)
		if err != nil {
			t.Fatal(err)
		}
		dir, err := os.UserConfigDir()
		if err != nil {
			t.Fatal(err)
		}
		want := Client{ServerAddress: "localhost:3200", DataDir: filepath.Join(dir, "gophkeeper")}
		if *cfg != want || len(args) != 0 {
			t.Fatalf("NewClient() = %+v, %v, want %+v", cfg, args, want)
		}
	})

	t.Run("flags and command", func(t *testing.T) {
		clearEnv(t)
		cfg, args, err := NewClient([]string{"-a", "flag:3200", "-d", "flag-dir", "-ca", "flag-ca", "add", "login", "-name", "site"})
		if err != nil {
			t.Fatal(err)
		}
		want := Client{ServerAddress: "flag:3200", DataDir: "flag-dir", CAFile: "flag-ca"}
		if *cfg != want {
			t.Fatalf("NewClient() = %+v, want %+v", cfg, want)
		}
		if wantArgs := []string{"add", "login", "-name", "site"}; !reflect.DeepEqual(args, wantArgs) {
			t.Fatalf("arguments = %v, want %v", args, wantArgs)
		}
	})

	t.Run("env and flags", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("GOPHKEEPER_ADDRESS", "env:3201")
		t.Setenv("GOPHKEEPER_DATA_DIR", "env-dir")
		t.Setenv("GOPHKEEPER_CA_FILE", "env-ca")
		t.Setenv("GOPHKEEPER_PASSWORD", "master")
		cfg, _, err := NewClient(nil)
		if err != nil {
			t.Fatal(err)
		}
		want := Client{ServerAddress: "env:3201", DataDir: "env-dir", CAFile: "env-ca", Password: "master"}
		if *cfg != want {
			t.Fatalf("NewClient() = %+v, want %+v", cfg, want)
		}
		if cfg, _, err = NewClient([]string{"-a", "flag:3200", "-d", "flag-dir", "-ca", "flag-ca"}); err != nil {
			t.Fatal(err)
		}
		want = Client{ServerAddress: "flag:3200", DataDir: "flag-dir", CAFile: "flag-ca", Password: "master"}
		if *cfg != want {
			t.Fatalf("NewClient() with flags = %+v, want %+v", cfg, want)
		}
	})

	t.Run("errors", func(t *testing.T) {
		clearEnv(t)
		if _, _, err := NewClient([]string{"-unknown"}); err == nil {
			t.Fatal("unknown flag error = nil")
		}
		if _, _, err := NewClient([]string{"-h"}); !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("help error = %v", err)
		}
		if _, _, err := NewClient([]string{"-insecure"}); err == nil {
			t.Fatal("removed -insecure flag error = nil")
		}
	})

	t.Run("no configuration directory", func(t *testing.T) {
		clearEnv(t)
		for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData", "home"} {
			t.Setenv(key, "")
		}
		if cfg, _, err := NewClient(nil); err == nil {
			t.Fatalf("NewClient() = %+v, error = nil", cfg)
		}
		if cfg, _, err := NewClient([]string{"-d", "dir"}); err != nil || cfg.DataDir != "dir" {
			t.Fatalf("NewClient() with a directory = %+v, %v", cfg, err)
		}
	})
}
