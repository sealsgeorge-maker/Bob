package sts

import (
	"context"
	"fmt"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jws"
)

type keySource interface {
	Alg() jwa.SignatureAlgorithm
	Key() any
	Opts() []jws.WithKeySuboption
}

type Signer struct {
	ks keySource
}

func NewSigner(ks keySource) *Signer {
	return &Signer{
		ks: ks,
	}
}

func (s *Signer) Sign(_ context.Context, data []byte) ([]byte, error) {
	opts := []jws.SignOption{
		jws.WithKey(s.ks.Alg(), s.ks.Key(), s.ks.Opts()...),
	}

	signedData, err := jws.Sign(data, opts...)
	if err != nil {
		return nil, fmt.Errorf("signing data: %w", err)
	}

	return signedData, nil
}

type RunnerTokenKeySource struct {
	token string
	jobID int64
}

func NewRunnerTokenKeySource(token string, jobID int64) *RunnerTokenKeySource {
	return &RunnerTokenKeySource{
		token: token,
		jobID: jobID,
	}
}

func (r *RunnerTokenKeySource) Alg() jwa.SignatureAlgorithm {
	return jwa.HS512()
}

func (r *RunnerTokenKeySource) Key() any {
	return []byte(fmt.Sprintf("%s---%d", r.token, r.jobID))
}

func (r *RunnerTokenKeySource) Opts() []jws.WithKeySuboption {
	return nil
}
