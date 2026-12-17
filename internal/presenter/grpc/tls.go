package grpcapi

import (
	"crypto/tls"
	"fmt"

	"google.golang.org/grpc/credentials"
)

// TransportCredentials loads a certificate with its private key and returns the server TLS credentials
func TransportCredentials(certFile, keyFile string) (credentials.TransportCredentials, error) {
	certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load TLS certificate: %w", err)
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{certificate},
		MinVersion:   tls.VersionTLS12,
	}), nil
}
