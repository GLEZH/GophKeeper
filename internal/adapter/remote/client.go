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
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	operationTimeout = 15 * time.Second
	metadataKey      = "authorization"
	// errorDomain is the domain of the google.rpc.ErrorInfo details sent by the server
	errorDomain = "gophkeeper"
)

// reasons maps the reasons sent by the server back to the domain errors
var reasons = map[string]error{
	pb.ErrorReason_ERROR_REASON_INVALID_INPUT.String():          user.ErrInvalidInput,
	pb.ErrorReason_ERROR_REASON_LOGIN_TOO_LONG.String():         user.ErrLoginTooLong,
	pb.ErrorReason_ERROR_REASON_LOGIN_TAKEN.String():            user.ErrLoginTaken,
	pb.ErrorReason_ERROR_REASON_INVALID_CREDENTIALS.String():    user.ErrInvalidCredentials,
	pb.ErrorReason_ERROR_REASON_UNAUTHENTICATED.String():        user.ErrUnauthenticated,
	pb.ErrorReason_ERROR_REASON_INVALID_RECORD_ID.String():      record.ErrInvalidID,
	pb.ErrorReason_ERROR_REASON_INVALID_RECORD_VERSION.String(): record.ErrInvalidVersion,
	pb.ErrorReason_ERROR_REASON_INVALID_REVISION.String():       record.ErrInvalidRevision,
	pb.ErrorReason_ERROR_REASON_EMPTY_PAYLOAD.String():          record.ErrEmptyPayload,
	pb.ErrorReason_ERROR_REASON_PAYLOAD_TOO_LARGE.String():      record.ErrPayloadTooLarge,
	pb.ErrorReason_ERROR_REASON_RECORD_NOT_FOUND.String():       record.ErrNotFound,
	pb.ErrorReason_ERROR_REASON_VERSION_CONFLICT.String():       record.ErrVersionConflict,
}

// serverError is an error answered by the server
//
// The message is meant for the user, errors.Is matches the domain error and the
// original gRPC status stays in the chain for diagnostics
type serverError struct {
	err    error
	status error
}

func (e *serverError) Error() string {
	return e.err.Error()
}

func (e *serverError) Unwrap() []error {
	return []error{e.err, e.status}
}

// Client calls the KeeperService of a server
//
// The connection is set up by the first call, so commands that work offline do
// not depend on the network settings. The client must not be used concurrently
type Client struct {
	address string
	caFile  string
	conn    *grpc.ClientConn
	api     pb.KeeperServiceClient
}

// NewClient creates a client for the server address
//
// The connection always uses TLS with the system certificates, caFile adds a trusted certificate
func NewClient(address, caFile string) *Client {
	return &Client{address: address, caFile: caFile}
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
	transport, err := transportCredentials(c.caFile)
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

func transportCredentials(caFile string) (credentials.TransportCredentials, error) {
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
// The reason in the status details names the error. A status without a reason
// is matched by its code only, the text of the message is never parsed. The
// meaning of an authentication failure without a reason depends on the method,
// so the caller names it
func domainError(err error, unauthenticated error) error {
	answer := status.Convert(err)
	if known, ok := reasons[reason(answer)]; ok {
		return &serverError{err: known, status: err}
	}
	message := answer.Message()
	var known error
	switch answer.Code() {
	case codes.AlreadyExists:
		known = user.ErrLoginTaken
	case codes.Unauthenticated:
		known = unauthenticated
	case codes.NotFound:
		known = record.ErrNotFound
	case codes.Aborted:
		known = record.ErrVersionConflict
	case codes.InvalidArgument:
		known = fmt.Errorf("server rejected the request: %s", message)
	case codes.Unavailable:
		known = fmt.Errorf("server is unavailable: %s", message)
	case codes.DeadlineExceeded:
		known = fmt.Errorf("server did not answer in time: %s", message)
	default:
		known = fmt.Errorf("server error: %s", message)
	}
	return &serverError{err: known, status: err}
}

// reason returns the reason of the ErrorInfo details sent by the GophKeeper server
func reason(answer *status.Status) string {
	for _, detail := range answer.Details() {
		if info, ok := detail.(*errdetails.ErrorInfo); ok && info.GetDomain() == errorDomain {
			return info.GetReason()
		}
	}
	return ""
}
