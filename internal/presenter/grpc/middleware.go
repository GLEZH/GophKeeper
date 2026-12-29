package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const internalMessage = "internal server error"

// internalError keeps the cause of a server failure for the log and sends the client a generic status
type internalError struct {
	cause error
	stack string
}

func (e *internalError) Error() string {
	return e.cause.Error()
}

func (e *internalError) Unwrap() error {
	return e.cause
}

// GRPCStatus returns the status sent to the client
func (e *internalError) GRPCStatus() *status.Status {
	return status.New(codes.Internal, internalMessage)
}

// logging writes one entry per request: info on success, debug on rejection, error on failure
func (s *Server) logging(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	started := time.Now()
	response, err := handler(ctx, req)
	if s.log == nil {
		return response, err
	}
	code := status.Code(err)
	fields := []any{"method", info.FullMethod, "code", code.String(), "duration", time.Since(started)}
	var internal *internalError
	switch {
	case errors.As(err, &internal):
		fields = append(fields, "error", internal.cause)
		if internal.stack != "" {
			fields = append(fields, "stack", internal.stack)
		}
		s.log.Errorw("request failed", fields...)
	case code == codes.OK:
		s.log.Infow("request", fields...)
	case code == codes.Unknown || code == codes.Internal || code == codes.DataLoss:
		s.log.Errorw("request failed", append(fields, "error", err)...)
	default:
		s.log.Debugw("request rejected", fields...)
	}
	return response, err
}

// recoverer turns a panic into an internal error with the stack
func (s *Server) recoverer(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (response any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			response, err = nil, &internalError{cause: fmt.Errorf("panic: %v", recovered), stack: string(debug.Stack())}
		}
	}()
	return handler(ctx, req)
}
