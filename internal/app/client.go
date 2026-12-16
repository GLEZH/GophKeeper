package app

import (
	"context"
	"io"
	"os"

	"github.com/GLEZH/GophKeeper/internal/adapter/codec"
	"github.com/GLEZH/GophKeeper/internal/adapter/crypto"
	"github.com/GLEZH/GophKeeper/internal/adapter/filestore"
	"github.com/GLEZH/GophKeeper/internal/adapter/remote"
	"github.com/GLEZH/GophKeeper/internal/config"
	"github.com/GLEZH/GophKeeper/internal/presenter/cli"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

// Client is the GophKeeper command line application
type Client struct {
	cli    *cli.CLI
	server *remote.Client
}

// NewClient builds the command line application
//
// Answers are read from in, results are printed to out and questions to prompts
func NewClient(cfg *config.Client, build cli.Build, in *os.File, out, prompts io.Writer) *Client {
	server := remote.NewClient(cfg.ServerAddress, cfg.CAFile, cfg.Insecure)
	service := vault.NewService(server, filestore.New(cfg.DataDir), crypto.NewKeyDeriver(), crypto.NewCipher(), codec.New())
	return &Client{
		cli:    cli.New(service, cli.NewTerminal(in, prompts), out, build, cfg.Password),
		server: server,
	}
}

// Run executes one command
func (c *Client) Run(ctx context.Context, args []string) error {
	return c.cli.Run(ctx, args)
}

// Close closes the connection to the server
func (c *Client) Close() error {
	return c.server.Close()
}
