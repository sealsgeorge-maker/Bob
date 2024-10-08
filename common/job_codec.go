package common

import (
	"encoding/gob"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"sync"
)

type JobEncoder interface {
	Encode(io.Writer, *Job) error
}

type JobDecoder interface {
	Decode(io.Reader) (*Job, error)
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

	marshalJob, err := job.MarshalInto()
	if err != nil {
		return err
	}

	return gob.NewEncoder(w).Encode(marshalJob)
}

func (GobJobCodec) Decode(r io.Reader) (*Job, error) {
	var unmarshalJob encodedJob

	if err := gob.NewDecoder(r).Decode(&unmarshalJob); err != nil {
		return nil, err
	}

	return unmarshalJob.UnmarshalInto()
}

type JSONJobCodec struct{}

func (JSONJobCodec) Encode(w io.Writer, job *Job) error {
	if job == nil {
		return errors.New("cannot encode nil job")
	}

	marshalJob, err := job.MarshalInto()
	if err != nil {
		return err
	}

	return json.NewEncoder(w).Encode(marshalJob)
}

func (JSONJobCodec) Decode(_ io.Reader) (*Job, error) {
	return nil, errors.New("not implemented")
}

var registeredJobStates sync.Map

func RegisterJobState(state any) {
	_, loaded := registeredJobStates.LoadOrStore(reflect.TypeOf(state), nil)
	if loaded {
		return
	}

	// Register the state type, so it can be encoded/decoded
	// by the gob package. Since we currently only support gob
	// this function abstracts gob away from executors.
	gob.Register(state)
}
