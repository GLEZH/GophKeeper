package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const clientDirName = "gophkeeper"

// Client contains the client settings, an empty Password means asking the user
type Client struct {
	ServerAddress string
	DataDir       string
	CAFile        string
	Password      string
}

// NewClient parses the client settings and returns the remaining arguments, flags win over the environment
func NewClient(args []string) (*Client, []string, error) {
	cfg := &Client{Password: os.Getenv("GOPHKEEPER_PASSWORD")}
	flags := flag.NewFlagSet("gophkeeper", flag.ContinueOnError)
	flags.StringVar(&cfg.ServerAddress, "a", fromEnv("GOPHKEEPER_ADDRESS", defaultAddress), "server address (GOPHKEEPER_ADDRESS)")
	flags.StringVar(&cfg.DataDir, "d", fromEnv("GOPHKEEPER_DATA_DIR", ""), "directory of the local vault (GOPHKEEPER_DATA_DIR)")
	flags.StringVar(&cfg.CAFile, "ca", fromEnv("GOPHKEEPER_CA_FILE", ""), "path to a trusted CA certificate file (GOPHKEEPER_CA_FILE)")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: gophkeeper [flags] <command> [arguments]")
		flags.PrintDefaults()
		fmt.Fprintln(flags.Output(), `Run "gophkeeper help" for the list of commands`)
	}
	if err := flags.Parse(args); err != nil {
		return nil, nil, err
	}

	if strings.TrimSpace(cfg.DataDir) == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return nil, nil, fmt.Errorf("find configuration directory: %w", err)
		}
		cfg.DataDir = filepath.Join(dir, clientDirName)
	}
	return cfg, flags.Args(), nil
}
