// Package config reads the server and client settings from flags and the environment
package config

import (
	"flag"
	"net"
	"net/url"
	"os"
	"strings"
)

const (
	defaultAddress         = "localhost:3200"
	defaultDatabaseHost    = "localhost"
	defaultDatabaseSSLMode = "disable"
)

// Server contains the server settings
//
// TLS is enabled when both CertFile and KeyFile are set
type Server struct {
	RunAddress  string
	DatabaseURI string
	AuthSecret  string
	CertFile    string
	KeyFile     string
}

// NewServer parses the server settings, environment variables override flags
func NewServer(args []string) (*Server, error) {
	cfg := &Server{}
	flags := flag.NewFlagSet("gophkeeper-server", flag.ContinueOnError)
	flags.StringVar(&cfg.RunAddress, "a", defaultAddress, "gRPC server address")
	flags.StringVar(&cfg.DatabaseURI, "d", "", "database connection string")
	flags.StringVar(&cfg.AuthSecret, "s", "", "authentication secret")
	flags.StringVar(&cfg.CertFile, "cert", "", "path to TLS certificate file")
	flags.StringVar(&cfg.KeyFile, "key", "", "path to TLS private key file")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}

	override(&cfg.RunAddress, "RUN_ADDRESS")
	override(&cfg.DatabaseURI, "DATABASE_URI")
	override(&cfg.AuthSecret, "AUTH_SECRET")
	override(&cfg.CertFile, "TLS_CERT_FILE")
	override(&cfg.KeyFile, "TLS_KEY_FILE")
	if strings.TrimSpace(cfg.DatabaseURI) == "" {
		cfg.DatabaseURI = DatabaseURIFromEnv()
	}
	return cfg, nil
}

// DatabaseURIFromEnv builds a connection string from the DB_* environment variables
//
// It returns an empty string when DB_USER, DB_TABLE_NAME or DB_PORT is missing
func DatabaseURIFromEnv() string {
	user, name, port := os.Getenv("DB_USER"), os.Getenv("DB_TABLE_NAME"), os.Getenv("DB_PORT")
	if user == "" || name == "" || port == "" {
		return ""
	}
	host := os.Getenv("DB_HOST")
	if host == "" {
		host = defaultDatabaseHost
	}
	sslMode := os.Getenv("DB_SSLMODE")
	if sslMode == "" {
		sslMode = defaultDatabaseSSLMode
	}
	credentials := url.User(user)
	if password := os.Getenv("DB_PASSWORD"); password != "" {
		credentials = url.UserPassword(user, password)
	}
	uri := url.URL{
		Scheme:   "postgres",
		User:     credentials,
		Host:     net.JoinHostPort(host, port),
		Path:     "/" + name,
		RawQuery: "sslmode=" + sslMode,
	}
	return uri.String()
}

func override(target *string, key string) {
	if value, ok := os.LookupEnv(key); ok {
		*target = value
	}
}
