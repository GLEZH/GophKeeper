package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const clientDirName = "gophkeeper"

// Client contains the client settings
//
// Password is the master password taken from the environment, an empty value means asking the user
type Client struct {
	ServerAddress string
	DataDir       string
	CAFile        string
	Insecure      bool
	Password      string
}

// NewClient parses the client settings and returns the arguments that follow the flags
//
// Environment variables override flags. The vault is kept in the user
// configuration directory unless another directory is set
func NewClient(args []string) (*Client, []string, error) {
	cfg := &Client{}
	flags := flag.NewFlagSet("gophkeeper", flag.ContinueOnError)
	flags.StringVar(&cfg.ServerAddress, "a", defaultAddress, "server address")
	flags.StringVar(&cfg.DataDir, "d", "", "directory of the local vault")
	flags.StringVar(&cfg.CAFile, "ca", "", "path to a trusted CA certificate file")
	flags.BoolVar(&cfg.Insecure, "insecure", false, "connect without TLS")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: gophkeeper [flags] <command> [arguments]")
		flags.PrintDefaults()
		fmt.Fprintln(flags.Output(), `Run "gophkeeper help" for the list of commands`)
	}
	if err := flags.Parse(args); err != nil {
		return nil, nil, err
	}

	override(&cfg.ServerAddress, "GOPHKEEPER_ADDRESS")
	override(&cfg.DataDir, "GOPHKEEPER_DATA_DIR")
	override(&cfg.CAFile, "GOPHKEEPER_CA_FILE")
	override(&cfg.Password, "GOPHKEEPER_PASSWORD")
	if value, ok := os.LookupEnv("GOPHKEEPER_INSECURE"); ok {
		insecure, err := strconv.ParseBool(value)
		if err != nil {
			return nil, nil, fmt.Errorf("parse GOPHKEEPER_INSECURE: %w", err)
		}
		cfg.Insecure = insecure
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
