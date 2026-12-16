// Package app wires the server and the client from their parts
package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/GLEZH/GophKeeper/internal/adapter/postgres"
	"github.com/GLEZH/GophKeeper/internal/adapter/security"
	"github.com/GLEZH/GophKeeper/internal/config"
	grpcapi "github.com/GLEZH/GophKeeper/internal/presenter/grpc"
	usecaseauth "github.com/GLEZH/GophKeeper/internal/usecase/auth"
	"github.com/GLEZH/GophKeeper/internal/usecase/records"
	"go.uber.org/zap"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
)

// shutdownTimeout limits how long the server waits for active requests
const shutdownTimeout = 10 * time.Second

// Server is the GophKeeper server application
type Server struct {
	grpc    *grpc.Server
	address string
	db      *postgres.Database
	log     *zap.Logger
}

// NewServer connects to the database, applies migrations and builds the gRPC server
func NewServer(ctx context.Context, cfg *config.Server) (*Server, error) {
	if cfg == nil || strings.TrimSpace(cfg.RunAddress) == "" {
		return nil, errors.New("run address is empty")
	}
	if strings.TrimSpace(cfg.AuthSecret) == "" {
		return nil, errors.New("authentication secret is empty")
	}
	if (cfg.CertFile == "") != (cfg.KeyFile == "") {
		return nil, errors.New("TLS needs both the certificate and the key file")
	}
	var options []grpc.ServerOption
	if cfg.CertFile != "" {
		transport, err := grpcapi.TransportCredentials(cfg.CertFile, cfg.KeyFile)
		if err != nil {
			return nil, err
		}
		options = append(options, grpc.Creds(transport))
	}
	logger, err := zap.NewProduction()
	if err != nil {
		return nil, err
	}
	database, err := postgres.NewDatabase(ctx, cfg.DatabaseURI)
	if err != nil {
		_ = logger.Sync()
		return nil, err
	}
	if err = database.Migrate(); err != nil {
		database.Close()
		_ = logger.Sync()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	sugar := logger.Sugar()
	if cfg.CertFile == "" {
		sugar.Warnw("TLS is disabled, connections are not encrypted")
	}
	store := postgres.NewStore(database.Pool())
	tokens := security.NewTokenManager(cfg.AuthSecret)
	authService := usecaseauth.NewService(store, security.NewPasswordHasher(0), tokens)
	recordService := records.NewService(store)
	api := grpcapi.NewServer(authService, recordService, tokens, sugar)

	return &Server{
		grpc:    api.GRPC(options...),
		address: cfg.RunAddress,
		db:      database,
		log:     logger,
	}, nil
}

// Run serves requests until the context is cancelled
func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	s.log.Sugar().Infow("server started", "address", listener.Addr().String())
	return s.serve(ctx, listener)
}

func (s *Server) serve(ctx context.Context, listener net.Listener) error {
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		err := s.grpc.Serve(listener)
		// A stop that comes before the first accepted connection is a regular shutdown
		if errors.Is(err, grpc.ErrServerStopped) {
			return nil
		}
		return err
	})
	group.Go(func() error {
		<-groupCtx.Done()
		stopped := make(chan struct{})
		go func() {
			s.grpc.GracefulStop()
			close(stopped)
		}()
		select {
		case <-stopped:
		case <-time.After(shutdownTimeout):
			// Hung requests are dropped so the process can still exit
			s.grpc.Stop()
		}
		return nil
	})
	return group.Wait()
}

// Close releases the database connections and flushes the log
func (s *Server) Close() error {
	if s.db != nil {
		s.db.Close()
	}
	return s.log.Sync()
}
