package common

import (
	"encoding/gob"
	"errors"
	"io"
)

type JobEncoder interface {
	Encode(io.Writer, *Job) error
}

type JobDecoder interface {
	Decode(io.Reader, *Job) error
}

//go:generate mockery --name=JobCodec --inpackage
type JobCodec interface {
	JobDecoder
	JobEncoder
}

type GobJobCodec struct{}

func (GobJobCodec) Encode(w io.Writer, job *Job) error {
	if job == nil {
		return errors.New("cannot encode nil job")
	}

	return gob.NewEncoder(w).Encode(job)
}

func (GobJobCodec) Decode(r io.Reader, job *Job) error {
	if job == nil {
		return errors.New("cannot decode into nil job")
	}

	return gob.NewDecoder(r).Decode(job)
}
