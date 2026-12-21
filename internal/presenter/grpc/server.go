// Package grpcapi serves the KeeperService gRPC contract
package grpcapi

import (
	"context"
	"errors"

	pb "github.com/GLEZH/GophKeeper/api"
	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/user"
	usecaseauth "github.com/GLEZH/GophKeeper/internal/usecase/auth"
	"go.uber.org/zap"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ErrorDomain is the domain of the google.rpc.ErrorInfo details sent with rejected requests
const ErrorDomain = "gophkeeper"

// rejection is a domain error caused by the client with the status that reports it
type rejection struct {
	err    error
	code   codes.Code
	reason pb.ErrorReason
}

// rejections lists the domain errors that are answered with a reason instead of an internal error
var rejections = []rejection{
	{err: user.ErrInvalidInput, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_INVALID_INPUT},
	{err: user.ErrLoginTooLong, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_LOGIN_TOO_LONG},
	{err: user.ErrLoginTaken, code: codes.AlreadyExists, reason: pb.ErrorReason_ERROR_REASON_LOGIN_TAKEN},
	{err: user.ErrInvalidCredentials, code: codes.Unauthenticated, reason: pb.ErrorReason_ERROR_REASON_INVALID_CREDENTIALS},
	{err: user.ErrUnauthenticated, code: codes.Unauthenticated, reason: pb.ErrorReason_ERROR_REASON_UNAUTHENTICATED},
	{err: record.ErrInvalidID, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_INVALID_RECORD_ID},
	{err: record.ErrInvalidVersion, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_INVALID_RECORD_VERSION},
	{err: record.ErrInvalidRevision, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_INVALID_REVISION},
	{err: record.ErrEmptyPayload, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_EMPTY_PAYLOAD},
	{err: record.ErrPayloadTooLarge, code: codes.InvalidArgument, reason: pb.ErrorReason_ERROR_REASON_PAYLOAD_TOO_LARGE},
	{err: record.ErrNotFound, code: codes.NotFound, reason: pb.ErrorReason_ERROR_REASON_RECORD_NOT_FOUND},
	{err: record.ErrVersionConflict, code: codes.Aborted, reason: pb.ErrorReason_ERROR_REASON_VERSION_CONFLICT},
}

type authService interface {
	Register(ctx context.Context, credentials usecaseauth.Credentials) (string, error)
	Login(ctx context.Context, credentials usecaseauth.Credentials) (string, error)
}

type recordService interface {
	Save(ctx context.Context, userID user.ID, id string, payload []byte, version int64) (record.Record, error)
	Delete(ctx context.Context, userID user.ID, id string, version int64) (record.Record, error)
	Get(ctx context.Context, userID user.ID, id string) (record.Record, error)
	Changes(ctx context.Context, userID user.ID, since int64) ([]record.Record, int64, error)
}

type tokenVerifier interface {
	Verify(value string) (user.ID, error)
}

// Server serves the KeeperService methods
type Server struct {
	pb.UnimplementedKeeperServiceServer
	auth    authService
	records recordService
	tokens  tokenVerifier
	log     *zap.SugaredLogger
}

var _ pb.KeeperServiceServer = (*Server)(nil)

// NewServer creates a KeeperService server
func NewServer(auth authService, records recordService, tokens tokenVerifier, log *zap.SugaredLogger) *Server {
	return &Server{auth: auth, records: records, tokens: tokens, log: log}
}

// GRPC creates a gRPC server with request logging, panic recovery and authentication
func (s *Server) GRPC(options ...grpc.ServerOption) *grpc.Server {
	options = append(options, grpc.ChainUnaryInterceptor(s.logging, s.recoverer, s.authenticate))
	server := grpc.NewServer(options...)
	pb.RegisterKeeperServiceServer(server, s)
	return server
}

// statusError maps domain errors to gRPC codes
//
// Any other error is a server failure: the client gets a generic message and
// the logging interceptor writes the cause
func (s *Server) statusError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, user.ErrNotFound):
		// A token of a removed user is no longer valid
		err = user.ErrUnauthenticated
	}
	for _, known := range rejections {
		if errors.Is(err, known.err) {
			return rejected(known)
		}
	}
	return &internalError{cause: err}
}

// rejected builds a status with a readable message and the reason in the details
func rejected(known rejection) error {
	plain := status.New(known.code, known.err.Error())
	detailed, err := plain.WithDetails(&errdetails.ErrorInfo{Reason: known.reason.String(), Domain: ErrorDomain})
	if err != nil {
		return plain.Err()
	}
	return detailed.Err()
}
