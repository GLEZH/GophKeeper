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
// CertFile and KeyFile are required: the server accepts only TLS connections
type Server struct {
	RunAddress  string
	DatabaseURI string
	AuthSecret  string
	CertFile    string
	KeyFile     string
}

// NewServer parses the server settings
//
// A flag wins over the environment variable, which wins over the default value
func NewServer(args []string) (*Server, error) {
	cfg := &Server{}
	flags := flag.NewFlagSet("gophkeeper-server", flag.ContinueOnError)
	flags.StringVar(&cfg.RunAddress, "a", fromEnv("RUN_ADDRESS", defaultAddress), "gRPC server address (RUN_ADDRESS)")
	flags.StringVar(&cfg.DatabaseURI, "d", fromEnv("DATABASE_URI", ""), "database connection string (DATABASE_URI)")
	flags.StringVar(&cfg.AuthSecret, "s", fromEnv("AUTH_SECRET", ""), "authentication secret (AUTH_SECRET)")
	flags.StringVar(&cfg.CertFile, "cert", fromEnv("TLS_CERT_FILE", ""), "path to TLS certificate file (TLS_CERT_FILE)")
	flags.StringVar(&cfg.KeyFile, "key", fromEnv("TLS_KEY_FILE", ""), "path to TLS private key file (TLS_KEY_FILE)")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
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

// fromEnv returns the value of an environment variable or the fallback when it is not set
//
// The result is used as the default value of a flag, so a flag given on the
// command line still wins over the environment
func fromEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}
