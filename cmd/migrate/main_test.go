package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"reflect"
	"testing"
)

// fakeMigrator remembers the actions that were called
type fakeMigrator struct {
	actions []string
	err     error
}

func (f *fakeMigrator) Migrate(context.Context) error {
	f.actions = append(f.actions, actionUp)
	return f.err
}

func (f *fakeMigrator) Down(context.Context) error {
	f.actions = append(f.actions, actionDown)
	return f.err
}

func (f *fakeMigrator) Close() {
	f.actions = append(f.actions, "close")
}

func clearDatabaseEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"DATABASE_URI", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_TABLE_NAME", "DB_SSLMODE"} {
		value, ok := os.LookupEnv(key)
		if ok {
			t.Cleanup(func() { _ = os.Setenv(key, value) })
		}
		_ = os.Unsetenv(key)
	}
}

func TestParseArgs(t *testing.T) {
	clearDatabaseEnv(t)
	t.Setenv("DATABASE_URI", "postgres://env")
	tests := []struct {
		name string
		args []string
		want command
	}{
		{name: "default action", want: command{uri: "postgres://env", action: actionUp}},
		{name: "up", args: []string{"up"}, want: command{uri: "postgres://env", action: actionUp}},
		{name: "down with flag", args: []string{"-d", "postgres://flag", "down"}, want: command{uri: "postgres://flag", action: actionDown}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseArgs(test.args, io.Discard)
			if err != nil || got != test.want {
				t.Fatalf("parseArgs(%v) = %+v, %v, want %+v", test.args, got, err, test.want)
			}
		})
	}
	for _, args := range [][]string{{"dwn"}, {"status"}, {"up", "down"}, {"-unknown"}} {
		if got, err := parseArgs(args, io.Discard); err == nil {
			t.Fatalf("parseArgs(%v) = %+v, error = nil", args, got)
		}
	}
	if _, err := parseArgs([]string{"-h"}, io.Discard); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseArgs(-h) error = %v", err)
	}
}

func TestParseArgsDatabaseParts(t *testing.T) {
	clearDatabaseEnv(t)
	t.Setenv("DB_PORT", "5432")
	t.Setenv("DB_USER", "gophkeeper")
	t.Setenv("DB_TABLE_NAME", "gophkeeper")
	got, err := parseArgs(nil, io.Discard)
	if want := "postgres://gophkeeper@localhost:5432/gophkeeper?sslmode=disable"; err != nil || got.uri != want {
		t.Fatalf("parseArgs() = %+v, %v, want uri %s", got, err, want)
	}
}

func TestRun(t *testing.T) {
	clearDatabaseEnv(t)
	for _, test := range []struct {
		args []string
		want []string
	}{
		{args: []string{"-d", "postgres://flag"}, want: []string{actionUp, "close"}},
		{args: []string{"-d", "postgres://flag", "down"}, want: []string{actionDown, "close"}},
	} {
		database := &fakeMigrator{}
		var opened string
		open := func(_ context.Context, uri string) (migrator, error) {
			opened = uri
			return database, nil
		}
		if err := run(t.Context(), test.args, io.Discard, open); err != nil {
			t.Fatalf("run(%v) error = %v", test.args, err)
		}
		if opened != "postgres://flag" || !reflect.DeepEqual(database.actions, test.want) {
			t.Fatalf("run(%v) opened %q, actions %v, want %v", test.args, opened, database.actions, test.want)
		}
	}

	notCalled := func(context.Context, string) (migrator, error) {
		t.Fatal("database is opened for an invalid command")
		return nil, nil
	}
	if err := run(t.Context(), []string{"dwn"}, io.Discard, notCalled); err == nil {
		t.Fatal("run() with an unknown action error = nil")
	}

	failure := errors.New("failure")
	failing := func(context.Context, string) (migrator, error) { return nil, failure }
	if err := run(t.Context(), nil, io.Discard, failing); !errors.Is(err, failure) {
		t.Fatalf("run() with a connection failure error = %v", err)
	}
	database := &fakeMigrator{err: failure}
	open := func(context.Context, string) (migrator, error) { return database, nil }
	if err := run(t.Context(), nil, io.Discard, open); !errors.Is(err, failure) || len(database.actions) != 2 {
		t.Fatalf("run() with a migration failure error = %v, actions %v", err, database.actions)
	}
	if _, err := openDatabase(t.Context(), ""); err == nil {
		t.Fatal("openDatabase() with an empty URI error = nil")
	}
}
