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
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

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

// statusError maps domain errors to gRPC codes and hides the details of internal errors
func (s *Server) statusError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "request canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "request deadline exceeded")
	case errors.Is(err, user.ErrInvalidInput):
		return status.Error(codes.InvalidArgument, user.ErrInvalidInput.Error())
	case errors.Is(err, user.ErrLoginTaken):
		return status.Error(codes.AlreadyExists, user.ErrLoginTaken.Error())
	case errors.Is(err, user.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, user.ErrInvalidCredentials.Error())
	case errors.Is(err, user.ErrNotFound), errors.Is(err, user.ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, user.ErrUnauthenticated.Error())
	case errors.Is(err, record.ErrInvalidID):
		return status.Error(codes.InvalidArgument, record.ErrInvalidID.Error())
	case errors.Is(err, record.ErrInvalidVersion):
		return status.Error(codes.InvalidArgument, record.ErrInvalidVersion.Error())
	case errors.Is(err, record.ErrInvalidRevision):
		return status.Error(codes.InvalidArgument, record.ErrInvalidRevision.Error())
	case errors.Is(err, record.ErrEmptyPayload):
		return status.Error(codes.InvalidArgument, record.ErrEmptyPayload.Error())
	case errors.Is(err, record.ErrPayloadTooLarge):
		return status.Error(codes.InvalidArgument, record.ErrPayloadTooLarge.Error())
	case errors.Is(err, record.ErrNotFound):
		return status.Error(codes.NotFound, record.ErrNotFound.Error())
	case errors.Is(err, record.ErrVersionConflict):
		return status.Error(codes.Aborted, record.ErrVersionConflict.Error())
	default:
		if s.log != nil {
			s.log.Errorw("request failed", "error", err)
		}
		return status.Error(codes.Internal, "internal server error")
	}
}
