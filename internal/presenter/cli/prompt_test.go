package cli

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// pipeTerminal creates a terminal that reads the given input from a pipe
func pipeTerminal(t *testing.T, input string) (*Terminal, *bytes.Buffer) {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	if _, err = writer.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	return NewTerminal(reader, &output), &output
}

func TestTerminal(t *testing.T) {
	terminal, output := pipeTerminal(t, "gopher\r\nsecret value\nlast")
	ctx := context.Background()

	line, err := terminal.Line(ctx, "Login: ")
	if err != nil || line != "gopher" {
		t.Fatalf("Line() = %q, %v", line, err)
	}
	value, err := terminal.Secret(ctx, "Password: ")
	if err != nil || value != "secret value" {
		t.Fatalf("Secret() = %q, %v", value, err)
	}
	if line, err = terminal.Line(ctx, "Last: "); err != nil || line != "last" {
		t.Fatalf("Line() without a line end = %q, %v", line, err)
	}
	if _, err = terminal.Line(ctx, "More: "); err == nil {
		t.Fatal("Line() at the end of input error = nil")
	}
	if want := "Login: Password: Last: More: "; output.String() != want {
		t.Fatalf("questions = %q, want %q", output.String(), want)
	}
}

func TestTerminalClosedInput(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	_ = reader.Close()
	var output bytes.Buffer
	if _, err = NewTerminal(reader, &output).Line(context.Background(), "Login: "); err == nil {
		t.Fatal("Line() from a closed file error = nil")
	}
}

func TestTerminalCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	terminal, _ := pipeTerminal(t, "gopher\n")
	if _, err := terminal.Line(ctx, "Login: "); !errors.Is(err, context.Canceled) {
		t.Fatalf("Line() error = %v", err)
	}
	terminal, _ = pipeTerminal(t, "secret\n")
	if _, err := terminal.Secret(ctx, "Password: "); !errors.Is(err, context.Canceled) {
		t.Fatalf("Secret() error = %v", err)
	}
	if _, err := terminal.Line(context.Background(), "Login: "); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("Line() after an interrupted question error = %v", err)
	}
}

func TestTerminalCancelWhileWaiting(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = writer.Close()
		_ = reader.Close()
	})
	var output bytes.Buffer
	terminal := NewTerminal(reader, &output)

	// The answer never comes, so the question ends only when the context is cancelled
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, lineErr := terminal.Line(ctx, "Login: ")
		done <- lineErr
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err = <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("interrupted Line() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Line() ignores the cancelled context")
	}
	if _, err = terminal.Line(context.Background(), "Login: "); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("Line() after an interrupted question error = %v", err)
	}
}
