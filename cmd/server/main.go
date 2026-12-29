// Package main runs the GophKeeper server
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/GLEZH/GophKeeper/internal/app/server"
	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"github.com/GLEZH/GophKeeper/internal/config"
	"go.uber.org/zap"
)

var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

func main() {
	buildInfo().Print(os.Stdout)
	logger, err := zap.NewProduction()
	if err != nil {
		log.Fatal(err)
	}
	if err = run(os.Args[1:], logger); err != nil {
		logger.Fatal("server stopped", zap.Error(err))
	}
	_ = logger.Sync()
}

func run(args []string, logger *zap.Logger) error {
	cfg, err := config.NewServer(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	application, err := server.New(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer application.Close()
	return application.Run(ctx)
}

// buildInfo collects the values that -ldflags set at build time
func buildInfo() buildinfo.Info {
	return buildinfo.Info{Version: buildVersion, Date: buildDate, Commit: buildCommit}
}
