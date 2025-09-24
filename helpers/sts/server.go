package sts

import (
	"context"
	"net"

	"github.com/sirupsen/logrus"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	proto2 "gitlab.com/gitlab-org/gitlab-runner/helpers/sts/proto"
)

type signer interface {
	Sign(ctx context.Context, data []byte) ([]byte, error)
}

type Server struct {
	proto2.UnimplementedSTSServer

	log        logrus.FieldLogger
	grpcServer *grpc.Server

	signer signer
}

func NewServer(log logrus.FieldLogger, signer signer) *Server {
	s := &Server{
		log:        log,
		grpcServer: grpc.NewServer(),
		signer:     signer,
	}

	proto2.RegisterSTSServer(s.grpcServer, s)

	return s
}

func (s *Server) Listen(l net.Listener) {
	err := s.grpcServer.Serve(l)
	if err != nil {
		s.log.WithError(err).Error("gRPC server failed")
	}
}

func (s *Server) ListenBlocking(l net.Listener) error {
	s.log.Debug("Starting gRPC server")

	err := s.grpcServer.Serve(l)
	if err != nil {
		return err
	}

	return nil
}

func (s *Server) Stop() {
	s.log.Debug("Stopping down gRPC Server")
	s.grpcServer.Stop()
	s.log.Debug("gRPC Server stopped")
}

func (s *Server) Sign(ctx context.Context, req *proto2.SignRequest) (*proto2.SignResponse, error) {
	s.log.WithField("length", len(req.Data)).Debug("Signing data")

	signedData, err := s.signer.Sign(ctx, req.Data)
	if err != nil {
		s.log.WithError(err).Error("failed to sign data")

		return nil, status.Errorf(codes.Internal, "failed to sign data: %v", err)
	}

	s.log.Debug("Data successfully signed")

	resp := &proto2.SignResponse{
		SignedData: signedData,
	}

	return resp, nil
}
