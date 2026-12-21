// Package main applies or rolls back the GophKeeper database migrations
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/GLEZH/GophKeeper/internal/adapter/postgres"
	"github.com/GLEZH/GophKeeper/internal/config"
)

const (
	actionUp   = "up"
	actionDown = "down"
)

// migrator applies and rolls back the migrations of one database
type migrator interface {
	Migrate(ctx context.Context) error
	Down(ctx context.Context) error
	Close()
}

// opener connects to the database with the given connection string
type opener func(ctx context.Context, uri string) (migrator, error)

// command is a parsed command line
type command struct {
	uri    string
	action string
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("migrate: ")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stderr, openDatabase)
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}

// run parses the arguments and performs the requested action
func run(ctx context.Context, args []string, output io.Writer, open opener) error {
	parsed, err := parseArgs(args, output)
	if err != nil {
		return err
	}
	database, err := open(ctx, parsed.uri)
	if err != nil {
		return err
	}
	defer database.Close()
	if parsed.action == actionDown {
		return database.Down(ctx)
	}
	return database.Migrate(ctx)
}

// parseArgs reads the connection string and the action, "up" when the action is omitted
//
// The -d flag wins over DATABASE_URI, which wins over the DB_* variables
func parseArgs(args []string, output io.Writer) (command, error) {
	uri := os.Getenv("DATABASE_URI")
	if uri == "" {
		uri = config.DatabaseURIFromEnv()
	}
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.StringVar(&uri, "d", uri, "database connection string (DATABASE_URI)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: migrate [-d uri] [up|down]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		return command{}, err
	}
	if flags.NArg() > 1 {
		return command{}, fmt.Errorf("expected one action, got %q", flags.Args())
	}
	action := actionUp
	if flags.NArg() == 1 {
		action = flags.Arg(0)
	}
	if action != actionUp && action != actionDown {
		return command{}, fmt.Errorf("unknown action %q, expected %s or %s", action, actionUp, actionDown)
	}
	return command{uri: uri, action: action}, nil
}

func openDatabase(ctx context.Context, uri string) (migrator, error) {
	database, err := postgres.NewDatabase(ctx, uri)
	if err != nil {
		return nil, err
	}
	return database, nil
}
