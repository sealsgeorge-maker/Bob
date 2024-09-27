package common

import (
	"encoding/gob"
	"io"
)

type JobDecoder interface {
	Decode(io.Reader, *Job) error
}

type JobEncoder interface {
	Encode(io.Writer, *Job) error
}

type JobCodec interface {
	JobDecoder
	JobEncoder
}

type GobJobCodec struct{}

func (GobJobCodec) Encode(w io.Writer, job *Job) error {
	return gob.NewEncoder(w).Encode(job)
}

func (GobJobCodec) Decode(r io.Reader, job *Job) error {
	return gob.NewDecoder(r).Decode(job)
}
