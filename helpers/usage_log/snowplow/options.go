package snowplow

import (
	"github.com/snowplow/snowplow-golang-tracker/v3/pkg/storage/memory"
	"github.com/snowplow/snowplow-golang-tracker/v3/pkg/storage/storageiface"
)

type options struct {
	CollectorURI string
	AppID        string
	Namespace    string
	Storage      storageiface.Storage
	RequestType  string
	Protocol     string
	SendLimit    int
	Base64Encode bool
}

type Option func(*options)

func setupOptions(collectorURI string, o ...Option) options {
	opts := options{
		CollectorURI: collectorURI,
		Storage:      *memory.Init(),
		RequestType:  "POST",
		Protocol:     "http",
		SendLimit:    4,
		Base64Encode: false, // Use plain JSON for POST requests
	}

	for _, opt := range o {
		opt(&opts)
	}

	return opts
}

func WithAppID(appID string) Option {
	return func(o *options) {
		o.AppID = appID
	}
}

func WithNamespace(namespace string) Option {
	return func(o *options) {
		o.Namespace = namespace
	}
}

func WithStorage(storage storageiface.Storage) Option {
	return func(o *options) {
		o.Storage = storage
	}
}

func WithRequestType(requestType string) Option {
	return func(o *options) {
		o.RequestType = requestType
	}
}

func WithProtocol(protocol string) Option {
	return func(o *options) {
		o.Protocol = protocol
	}
}

func WithSendLimit(sendLimit int) Option {
	return func(o *options) {
		o.SendLimit = sendLimit
	}
}

func WithBase64Encode(base64Encode bool) Option {
	return func(o *options) {
		o.Base64Encode = base64Encode
	}
}
