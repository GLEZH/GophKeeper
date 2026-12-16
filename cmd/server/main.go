// Package main runs the GophKeeper server
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/GLEZH/GophKeeper/internal/app/server"
	"github.com/GLEZH/GophKeeper/internal/config"
)

var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

func main() {
	printBuildInfo(os.Stdout)
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	cfg, err := config.NewServer(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	application, err := server.New(ctx, cfg)
	if err != nil {
		return err
	}
	defer application.Close()
	return application.Run(ctx)
}

func printBuildInfo(w io.Writer) {
	fmt.Fprintf(w, "Build version: %s\n", buildValue(buildVersion))
	fmt.Fprintf(w, "Build date: %s\n", buildValue(buildDate))
	fmt.Fprintf(w, "Build commit: %s\n", buildValue(buildCommit))
}

func buildValue(value string) string {
	if value == "" {
		return "N/A"
	}

	return value
}
