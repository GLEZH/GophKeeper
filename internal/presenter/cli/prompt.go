package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// Terminal asks the user for input
//
// A question interrupted by a cancelled context leaves its read unfinished, so
// the terminal refuses further questions after that
type Terminal struct {
	in          *os.File
	reader      *bufio.Reader
	out         io.Writer
	interrupted bool
}

// NewTerminal creates a terminal that reads answers from in and prints questions to out
func NewTerminal(in *os.File, out io.Writer) *Terminal {
	return &Terminal{in: in, reader: bufio.NewReader(in), out: out}
}

// Line asks a question and reads one line
func (t *Terminal) Line(ctx context.Context, label string) (string, error) {
	fmt.Fprint(t.out, label)
	return t.await(ctx, t.readLine, func() {})
}

// Secret asks a question and reads the answer without showing it
//
// The answer is read as a plain line when the input is not a terminal
func (t *Terminal) Secret(ctx context.Context, label string) (string, error) {
	fmt.Fprint(t.out, label)
	fd := int(t.in.Fd())
	if !term.IsTerminal(fd) {
		return t.await(ctx, t.readLine, func() {})
	}
	state, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("read terminal state: %w", err)
	}
	read := func() (string, error) {
		value, readErr := term.ReadPassword(fd)
		return string(value), readErr
	}
	// An interrupted read would leave the terminal without echo
	value, err := t.await(ctx, read, func() { _ = term.Restore(fd, state) })
	fmt.Fprintln(t.out)
	return value, err
}

func (t *Terminal) readLine() (string, error) {
	line, err := t.reader.ReadString('\n')
	if errors.Is(err, io.EOF) && line == "" {
		return "", errors.New("unexpected end of input")
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read input: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// await runs a blocking read and gives up when the context is cancelled
func (t *Terminal) await(ctx context.Context, read func() (string, error), cancelled func()) (string, error) {
	if t.interrupted {
		return "", errors.New("input is interrupted")
	}
	if err := ctx.Err(); err != nil {
		t.interrupted = true
		return "", err
	}
	type result struct {
		value string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := read()
		done <- result{value: value, err: err}
	}()
	select {
	case answer := <-done:
		return answer.value, answer.err
	case <-ctx.Done():
		t.interrupted = true
		cancelled()
		return "", ctx.Err()
	}
}
