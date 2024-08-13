package service

import (
	"context"
	"fmt"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const (
	jwtKey  = "jwt"
	roleKey = "role"
)

type Client struct {
	getToken     getTokenFunc
	accessSecret accessSecretFunc
}

func NewClient() Client {
	fmt.Printf("HELOOOOOOOOOOOOOO")
	return Client{
		getToken:     getToken,
		accessSecret: access,
	}
}

func (c Client) GetSecret(ctx context.Context, secret *common.GitlabSecretManagerSecret) (string, error) {
	fmt.Errorf("Context is %w", ctx)
	tokenResponse, err := c.getToken(ctx, secret)
	if err != nil {
		return "", fmt.Errorf("failed to exchange sts token: %w", err)
	}
	fmt.Errorf("TokenResponse is %w", tokenResponse)

	accessSecretVersionResponse, err := c.accessSecret(ctx, secret)

	if err != nil {
		return "", fmt.Errorf("failed to get secret: %w", err)
	}

	return accessSecretVersionResponse, fmt.Errorf("GetSecretMethod")
}

type getTokenFunc func(ctx context.Context, secret *common.GitlabSecretManagerSecret) (string, error)

func getToken(ctx context.Context, secret *common.GitlabSecretManagerSecret) (string, error) {
	return jwtKey, fmt.Errorf("getTokenMethod")
}

type accessSecretFunc func(ctx context.Context, secret *common.GitlabSecretManagerSecret) (string, error)

func access(ctx context.Context, secret *common.GitlabSecretManagerSecret) (string, error) {
	return jwtKey, fmt.Errorf("AccessSecretMethod")
}
