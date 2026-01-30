package steps

import (
	"context"
	"log"

	signingv1 "gitlab.com/gitlab-org/gitlab-runner/proto/platform/signing/v1"
)

// SigningService implements the SigningServer interface
type SigningService struct {
	signingv1.UnimplementedSigningServer
}

// SignArtifact implements the SignArtifact RPC method
func (s *SigningService) SignArtifact(ctx context.Context, req *signingv1.SignArtifactRequest) (*signingv1.SignArtifactResponse, error) {
	log.Printf("SigningService: SignArtifact called with artifact_path=%s, signing_key=%s",
		req.ArtifactPath, req.SigningKey)

	// Return mock response
	return &signingv1.SignArtifactResponse{
		Signature: "mock-signature-base64-encoded",
		Algorithm: "RSA-SHA256",
		Success:   true,
	}, nil
}

// VerifySignature implements the VerifySignature RPC method
func (s *SigningService) VerifySignature(ctx context.Context, req *signingv1.VerifySignatureRequest) (*signingv1.VerifySignatureResponse, error) {
	log.Printf("SigningService: VerifySignature called with artifact_path=%s", req.ArtifactPath)

	// Return mock response
	return &signingv1.VerifySignatureResponse{
		Valid:   true,
		Message: "Mock signature is valid",
	}, nil
}

// NewSigningHandler creates a handler that uses the service adapter
func NewSigningHandler() (ServiceHandler, error) {
	service := &SigningService{}
	return NewServiceAdapter("signing", service)
}
