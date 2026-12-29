// Package main runs the GophKeeper command line client
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/GLEZH/GophKeeper/internal/app/client"
	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"github.com/GLEZH/GophKeeper/internal/config"
)

var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("gophkeeper: ")
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, in *os.File, out, prompts io.Writer) error {
	cfg, command, err := config.NewClient(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	application := client.New(cfg, buildInfo(), in, out, prompts)
	defer application.Close()
	return application.Run(ctx, command)
}

// buildInfo collects the values that -ldflags set at build time
func buildInfo() buildinfo.Info {
	return buildinfo.Info{Version: buildVersion, Date: buildDate, Commit: buildCommit}
}
