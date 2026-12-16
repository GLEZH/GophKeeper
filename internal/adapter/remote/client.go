// Package remote calls the GophKeeper server over gRPC
package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"time"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	operationTimeout = 15 * time.Second
	metadataKey      = "authorization"
)

// invalidArguments lists the domain errors that the server reports as invalid arguments
var invalidArguments = []error{
	user.ErrInvalidInput,
	record.ErrInvalidID,
	record.ErrInvalidVersion,
	record.ErrInvalidRevision,
	record.ErrEmptyPayload,
	record.ErrPayloadTooLarge,
}

// Client calls the KeeperService of a server
//
// The connection is set up by the first call, so commands that work offline do
// not depend on the network settings. The client must not be used concurrently
type Client struct {
	address   string
	caFile    string
	plaintext bool
	conn      *grpc.ClientConn
	api       pb.KeeperServiceClient
}

// NewClient creates a client for the server address
//
// TLS with the system certificates is used by default, caFile adds a trusted
// certificate and plaintext turns the encryption off
func NewClient(address, caFile string, plaintext bool) *Client {
	return &Client{address: address, caFile: caFile, plaintext: plaintext}
}

// Register creates a user and returns an access token
func (c *Client) Register(ctx context.Context, login, password string) (string, error) {
	api, err := c.connect()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	response, err := api.Register(ctx, pb.RegisterRequest_builder{Login: login, Password: password}.Build())
	if err != nil {
		return "", domainError(err, user.ErrUnauthenticated)
	}
	return response.GetToken(), nil
}

// Login checks user credentials and returns an access token
func (c *Client) Login(ctx context.Context, login, password string) (string, error) {
	api, err := c.connect()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, operationTimeout)
	defer cancel()
	response, err := api.Login(ctx, pb.LoginRequest_builder{Login: login, Password: password}.Build())
	if err != nil {
		return "", domainError(err, user.ErrInvalidCredentials)
	}
	return response.GetToken(), nil
}

// SaveRecord creates a record or replaces its payload when the version matches
func (c *Client) SaveRecord(ctx context.Context, token string, id record.ID, payload []byte, version int64) (record.Record, error) {
	api, err := c.connect()
	if err != nil {
		return record.Record{}, err
	}
	ctx, cancel := authorized(ctx, token)
	defer cancel()
	info, err := api.SaveRecord(ctx, pb.SaveRecordRequest_builder{Id: id.String(), Payload: payload, Version: version}.Build())
	if err != nil {
		return record.Record{}, domainError(err, user.ErrUnauthenticated)
	}
	return toRecord(info), nil
}

// DeleteRecord marks a record as deleted when the version matches
func (c *Client) DeleteRecord(ctx context.Context, token string, id record.ID, version int64) (record.Record, error) {
	api, err := c.connect()
	if err != nil {
		return record.Record{}, err
	}
	ctx, cancel := authorized(ctx, token)
	defer cancel()
	info, err := api.DeleteRecord(ctx, pb.DeleteRecordRequest_builder{Id: id.String(), Version: version}.Build())
	if err != nil {
		return record.Record{}, domainError(err, user.ErrUnauthenticated)
	}
	return toRecord(info), nil
}

// GetRecord returns one record with its payload
func (c *Client) GetRecord(ctx context.Context, token string, id record.ID) (record.Record, error) {
	api, err := c.connect()
	if err != nil {
		return record.Record{}, err
	}
	ctx, cancel := authorized(ctx, token)
	defer cancel()
	response, err := api.GetRecord(ctx, pb.GetRecordRequest_builder{Id: id.String()}.Build())
	if err != nil {
		return record.Record{}, domainError(err, user.ErrUnauthenticated)
	}
	found := toRecord(response.GetInfo())
	found.Payload = response.GetPayload()
	return found, nil
}

// ListChanges returns the records changed after the given revision without payloads and the current revision
func (c *Client) ListChanges(ctx context.Context, token string, since int64) ([]record.Record, int64, error) {
	api, err := c.connect()
	if err != nil {
		return nil, 0, err
	}
	ctx, cancel := authorized(ctx, token)
	defer cancel()
	response, err := api.ListChanges(ctx, pb.ListChangesRequest_builder{Since: since}.Build())
	if err != nil {
		return nil, 0, domainError(err, user.ErrUnauthenticated)
	}
	items := make([]record.Record, 0, len(response.GetRecords()))
	for _, info := range response.GetRecords() {
		items = append(items, toRecord(info))
	}
	return items, response.GetRevision(), nil
}

// Close closes the connection if it was opened
func (c *Client) Close() error {
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn, c.api = nil, nil
	return err
}

func (c *Client) connect() (pb.KeeperServiceClient, error) {
	if c.api != nil {
		return c.api, nil
	}
	transport, err := transportCredentials(c.caFile, c.plaintext)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(c.address, grpc.WithTransportCredentials(transport))
	if err != nil {
		return nil, fmt.Errorf("create connection: %w", err)
	}
	c.conn, c.api = conn, pb.NewKeeperServiceClient(conn)
	return c.api, nil
}

func transportCredentials(caFile string, plaintext bool) (credentials.TransportCredentials, error) {
	if plaintext {
		return insecure.NewCredentials(), nil
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		data, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(data) {
			return nil, errors.New("CA file has no certificates")
		}
		config.RootCAs = roots
	}
	return credentials.NewTLS(config), nil
}

func authorized(ctx context.Context, token string) (context.Context, context.CancelFunc) {
	ctx = metadata.AppendToOutgoingContext(ctx, metadataKey, "Bearer "+token)
	return context.WithTimeout(ctx, operationTimeout)
}

func toRecord(info *pb.RecordInfo) record.Record {
	return record.Record{
		ID:        record.ID(info.GetId()),
		Version:   info.GetVersion(),
		Revision:  info.GetRevision(),
		Deleted:   info.GetDeleted(),
		UpdatedAt: info.GetUpdatedAt().AsTime(),
	}
}

// domainError turns a gRPC status back into the domain error it was made from
//
// The meaning of an authentication failure depends on the method, so the caller names it
func domainError(err error, unauthenticated error) error {
	message := status.Convert(err).Message()
	switch status.Code(err) {
	case codes.AlreadyExists:
		return user.ErrLoginTaken
	case codes.Unauthenticated:
		return unauthenticated
	case codes.NotFound:
		return record.ErrNotFound
	case codes.Aborted:
		return record.ErrVersionConflict
	case codes.InvalidArgument:
		for _, known := range invalidArguments {
			if message == known.Error() {
				return known
			}
		}
		return fmt.Errorf("server rejected the request: %s", message)
	case codes.Unavailable:
		return fmt.Errorf("server is unavailable: %s", message)
	case codes.DeadlineExceeded:
		return fmt.Errorf("server did not answer in time: %s", message)
	default:
		return fmt.Errorf("server error: %s", message)
	}
}
