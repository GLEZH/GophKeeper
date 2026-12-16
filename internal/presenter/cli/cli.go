// Package cli implements the GophKeeper command line interface
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

const usageText = `GophKeeper keeps logins, passwords, texts, files and bank cards encrypted

Usage:
  gophkeeper [flags] <command> [arguments]

Commands:
  register [-l login]         create an account on the server
  login [-l login]            sign in on this device
  logout [-force]             remove the local vault
  sync                        exchange changes with the server
  add <kind> [flags]          add a secret, kinds: login, text, binary, card
  list                        list secrets
  get <name|id> [-o file]     show a secret, -o saves binary data to a file
  edit <name|id> [flags]      change a secret
  delete <name|id>            delete a secret
  version                     print the version and the build date
  help                        print this message

Flags:
  -a address      server address (GOPHKEEPER_ADDRESS)
  -d directory    directory of the local vault (GOPHKEEPER_DATA_DIR)
  -ca file        trusted CA certificate file (GOPHKEEPER_CA_FILE)
  -insecure       connect without TLS (GOPHKEEPER_INSECURE)

Flags of add and edit:
  -name, -meta                       any kind
  -login, -password                  login
  -text, -file                       text
  -file                              binary
  -number, -holder, -expiry, -cvv    card

Values that are not set by flags are asked interactively. The master password
is asked by every command that reads or changes secrets, GOPHKEEPER_PASSWORD
sets it for scripts
`

type vaultService interface {
	Register(ctx context.Context, login, password string) error
	Login(ctx context.Context, login, password string) error
	Logout(force bool) error
	Add(password string, value secret.Secret) (record.ID, error)
	List(password string) ([]vault.Item, error)
	Get(password, reference string) (vault.Item, error)
	Update(password string, id record.ID, value secret.Secret) error
	Delete(password, reference string) error
	Sync(ctx context.Context, password string) (vault.SyncResult, error)
}

type prompter interface {
	Line(ctx context.Context, label string) (string, error)
	Secret(ctx context.Context, label string) (string, error)
}

// Build describes the client binary
type Build struct {
	Version string
	Date    string
	Commit  string
}

// CLI runs GophKeeper commands
type CLI struct {
	vault    vaultService
	prompt   prompter
	out      io.Writer
	build    Build
	password string
}

// New creates a command line interface
//
// A non-empty password is used as the master password instead of asking the user
func New(vault vaultService, prompt prompter, out io.Writer, build Build, password string) *CLI {
	return &CLI{vault: vault, prompt: prompt, out: out, build: build, password: password}
}

// Run executes one command with its arguments
func (c *CLI) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		c.usage()
		return nil
	}
	command, args := args[0], args[1:]
	switch command {
	case "help":
		c.usage()
		return nil
	case "version":
		c.version()
		return nil
	case "register":
		return c.register(ctx, args)
	case "login":
		return c.login(ctx, args)
	case "logout":
		return c.logout(args)
	case "sync":
		return c.sync(ctx, args)
	case "add":
		return c.add(ctx, args)
	case "list":
		return c.list(ctx, args)
	case "get":
		return c.get(ctx, args)
	case "edit":
		return c.edit(ctx, args)
	case "delete":
		return c.delete(ctx, args)
	default:
		return fmt.Errorf("unknown command %q, run \"gophkeeper help\"", command)
	}
}

func (c *CLI) usage() {
	fmt.Fprint(c.out, usageText)
}

func (c *CLI) version() {
	fmt.Fprintf(c.out, "Build version: %s\n", buildValue(c.build.Version))
	fmt.Fprintf(c.out, "Build date: %s\n", buildValue(c.build.Date))
	fmt.Fprintf(c.out, "Build commit: %s\n", buildValue(c.build.Commit))
}

func buildValue(value string) string {
	if value == "" {
		return "N/A"
	}

	return value
}

// parse reads command flags, the second result tells that the help was printed instead
func (c *CLI) parse(flags *flag.FlagSet, args []string) (bool, error) {
	flags.SetOutput(io.Discard)
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(c.out, "Flags of %s:\n", flags.Name())
		flags.SetOutput(c.out)
		flags.PrintDefaults()
		return true, nil
	}
	return false, err
}

// reference returns the name or the ID of a secret given before or after the flags
func reference(leading string, flags *flag.FlagSet) (string, error) {
	switch {
	case leading != "" && flags.NArg() == 0:
		return leading, nil
	case leading == "" && flags.NArg() == 1:
		return flags.Arg(0), nil
	default:
		return "", errors.New("expected one secret name or id")
	}
}

// splitReference takes a secret name or ID that stands before the flags
func splitReference(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func (c *CLI) masterPassword(ctx context.Context) (string, error) {
	if c.password != "" {
		return c.password, nil
	}
	return c.prompt.Secret(ctx, "Master password: ")
}
