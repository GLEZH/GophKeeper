// Package client wires the GophKeeper command line client from its parts
package client

import (
	"context"
	"io"
	"os"

	"github.com/GLEZH/GophKeeper/internal/adapter/codec"
	"github.com/GLEZH/GophKeeper/internal/adapter/crypto"
	"github.com/GLEZH/GophKeeper/internal/adapter/filestore"
	"github.com/GLEZH/GophKeeper/internal/adapter/remote"
	"github.com/GLEZH/GophKeeper/internal/buildinfo"
	"github.com/GLEZH/GophKeeper/internal/config"
	"github.com/GLEZH/GophKeeper/internal/presenter/cli"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

// App is the GophKeeper command line application
type App struct {
	cli    *cli.CLI
	server *remote.Client
}

// New builds the command line application
//
// Answers are read from in, results are printed to out and questions to prompts
func New(cfg *config.Client, build buildinfo.Info, in *os.File, out, prompts io.Writer) *App {
	server := remote.NewClient(cfg.ServerAddress, cfg.CAFile)
	service := vault.NewService(server, filestore.New(cfg.DataDir), crypto.NewKeyDeriver(), crypto.NewCipher(), codec.New())
	return &App{
		cli:    cli.New(service, cli.NewTerminal(in, prompts), out, build, cfg.Password),
		server: server,
	}
}

// Run executes one command
func (a *App) Run(ctx context.Context, args []string) error {
	return a.cli.Run(ctx, args)
}

// Close closes the connection to the server
func (a *App) Close() error {
	return a.server.Close()
}
