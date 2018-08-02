package gcs

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"cloud.google.com/go/storage"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

var (
	accessID   = "test-access-id@X.iam.gserviceaccount.com"
	privateKey = `-----BEGIN RSA PRIVATE KEY-----
MIIEpQIBAAKCAQEAzIrvApxNX3VxH5eYe4vI2kLTqOA9uFTV4clGy8uzQsGQvMjl
frTWCffayxaSvoKxPlvUYbecYpqqqaByLTE+kSDU/D44yrCiLAyWHWXYGZqfEMEG
uHBg4fJK6KcIXlJ3Hp3EGTPw92sCKKzLXyoY7mNN9iP8mnshc39wjdrqm2YgKvQU
ZWDxIL/MTtLcWyK07zJ2RamilcjpKtQL5GFgvHCsV1CvQHuKtmZF5kfHlD2E/e+I
uEg+fntGkKJpDYtSn1fbLcg/ctFJKQBLfAaJ59Hgyewd8fKveJ6Vn1C7gCXagMPb
q54RS8J0dolPaxUtRbzGMJ5Amag8m3dm6U3FbwIDAQABAoIBAQCxC+U8Vjymzwoe
9WIYNnOhcMyy1X63Cj+j00wDZQuCUffNYPs8xJysPizVM3HLk2aF+oiIGJ01wHjO
oMGTmpd0mX2h5N3VnDSTekWJprj52Jusrdf6V9OUX9w1KzeUJT9Ucezmf84o6ygQ
OxlCAzdXSP+XeajRspjO11V+hCokXSICAMMnUYyqT+Yr34YldjpVJ3VWFHipByww
1BCHBveJuH4wgVW4QICDKBzzYyFCqi8kFFv8ijQ9QOAD2xkVYiP8sOR1K6h/FuHN
KV+axHtQjkYgOlyYN7/oe9L0XroCa4h7XibcWLuLQ56G3oBzTFur0la3A1SuKLGm
LwBfeVpxAoGBAPCKUiqan24h8RgscEXtbACVa3WmEmOe4qqjnEChof8U5xP4YdfZ
cg+k7eBqXBgVtmxozJOQxcPwkZrHIRP59d2h8vjcjOBrMeI3D9BCjTKGYySv0iRT
FI0akA0c0Ec7utN4t7AfY7sUpx+wvX/klYy5bsIzOceU/9rYYoudXLnZAoGBANmw
VWykOgJZLv8aSTLCDEl2WV6nsl1jRYONVzlthcgQ1wpdgAJvLoTJMuXuSzOQQbUa
08Zm2LhbDErX7YA8MslaiQERSfedV/EXjZn86CBw6wB4IPv8uWh9zSK7E4IH4Den
Ow2RE5XjEDiyMA2PUCAGqVEmF/V4nRCFvEfS52SHAoGBAI56MA9CRTsz6Z3a/Km+
5yE1YFBwjSXq//H5NV1nIBB6riE7F6GGEDTKCYjLFz/A5Kw0KzEhKLNV9LkMSECP
551fBw93fA6WEBchbEF8miwaQ/GAH2Yau+qUmEzcC1aWP6RxNcSh4y32HsP7qVNu
71JKqBtpwkjArghP8ZcnH7yJAoGBAJnHDxFoEfKGvcRH9V195uAeUpOjM0T1U63S
ssNGszLZco9H7Z3KnLoAx4vWAhmy1jfxc5i8HmxdJRnZ31SvMdE7u3ydkfrxk6Yk
VUtqdTA1lE0Ij4Ryyycdd0QJk4ZPufyWjgjPa15+wH7MoVVy388/5WwF1Pb69Tku
wAqc2gkRAoGAcj8a+peaNKa1d5EPE0CtTBUypupZh/R1ewTC9y7OyBPczYhxN5NQ
vvm6J1WGbnxmuhzzvGNNExeZx9dfGLmcvSAvrweiFbi2yHAc1cBLBkc5/CqfS6QW
336Qe2lgsM61/jrYYYqu7W8l6W2juCz0SPqml6rugsP8r6IMJxfziO8=
-----END RSA PRIVATE KEY-----`

	bucketName     = "test"
	objectName     = "key"
	defaultTimeout = 1 * time.Hour
)

func defaultGCSCache() *common.CacheConfig {
	return &common.CacheConfig{
		Type: "gcs",
		GCS: &common.CacheGCSConfig{
			BucketName: bucketName,
		},
	}
}

func runOnHijackedLogrusOutput(t *testing.T, handler func(t *testing.T, output *bytes.Buffer)) {
	oldOutput := logrus.StandardLogger().Out
	defer func() { logrus.StandardLogger().Out = oldOutput }()

	buf := bytes.NewBuffer([]byte{})
	logrus.StandardLogger().Out = buf

	handler(t, buf)
}

type adapterOperationInvalidConfigTestCase struct {
	noGCSConfig                            bool
	credentialsResolverInitializationError bool
	credentialsResolverResolveError        bool

	accessID      string
	privateKey    string
	bucketName    string
	expectedError string
}

func onMockedCredentialsResolverForInvalidConfig(t *testing.T, tc adapterOperationInvalidConfigTestCase, handler func(t *testing.T)) {
	if tc.credentialsResolverInitializationError {
		oldNewCredentialsResolver := NewCredentialsResolver
		defer func() {
			NewCredentialsResolver = oldNewCredentialsResolver
		}()

		NewCredentialsResolver = func(config *common.CacheGCSConfig) (CredentialsResolver, error) {
			return nil, fmt.Errorf("test error")
		}
	} else {
		cr := &MockCredentialsResolver{}

		resolveCall := cr.On("Resolve")
		if tc.credentialsResolverResolveError {
			resolveCall.Return(fmt.Errorf("test error"))
		} else {
			resolveCall.Return(nil)
		}

		cr.On("Credentials").Return(&common.CacheGCSCredentials{
			AccessID:   tc.accessID,
			PrivateKey: tc.privateKey,
		})

		oldNewCredentialsResolver := NewCredentialsResolver
		defer func() {
			NewCredentialsResolver = oldNewCredentialsResolver
		}()

		NewCredentialsResolver = func(config *common.CacheGCSConfig) (CredentialsResolver, error) {
			return cr, nil
		}
	}

	handler(t)
}

func testAdapterOperationWithInvalidConfig(t *testing.T, name string, tc adapterOperationInvalidConfigTestCase, operation func() *url.URL) {
	t.Run(name, func(t *testing.T) {
		runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
			onMockedCredentialsResolverForInvalidConfig(t, tc, func(t *testing.T) {
				u := operation()

				assert.Nil(t, u)
				assert.Contains(t, output.String(), tc.expectedError)
			})
		})
	})
}

func TestAdapterOperation_InvalidConfig(t *testing.T) {
	tests := map[string]adapterOperationInvalidConfigTestCase{
		"no-gcs-config":                             {noGCSConfig: true, bucketName: bucketName, expectedError: "Missing GCS configuration"},
		"credentials-resolver-initialization-error": {credentialsResolverInitializationError: true, bucketName: bucketName, expectedError: "error while initializing GCS credentials resolver: test error"},
		"credentials-resolver-resolve-error":        {credentialsResolverResolveError: true, bucketName: bucketName, expectedError: "error while resolving GCS credentials: test error"},
		"no-credentials":                            {bucketName: bucketName, expectedError: "storage: missing required GoogleAccessID"},
		"no-access-id":                              {privateKey: privateKey, bucketName: bucketName, expectedError: "storage: missing required GoogleAccessID"},
		"no-private-key":                            {accessID: accessID, bucketName: bucketName, expectedError: "storage: exactly one of PrivateKey or SignedBytes must be set"},
		"bucket-not-specified":                      {accessID: "access-id", privateKey: privateKey, expectedError: "BucketName can't be empty"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			config := defaultGCSCache()
			if tc.noGCSConfig {
				config.GCS = nil
			} else {
				config.GCS.BucketName = tc.bucketName
			}

			adapter := new(Adapter)
			adapter.SetTimeout(defaultTimeout)
			adapter.SetConfig(config)
			adapter.SetObjectName(objectName)

			testAdapterOperationWithInvalidConfig(t, "GetDownloadURL", tc, adapter.GetDownloadURL)
			testAdapterOperationWithInvalidConfig(t, "GetUploadURL", tc, adapter.GetUploadURL)
		})
	}
}

type adapterOperationTestCase struct {
	returnedURL   string
	returnedError error
	expectedError string
}

func onMockedCredentialsResolver(t *testing.T, handler func(t *testing.T)) {
	cr := &MockCredentialsResolver{}
	cr.On("Resolve").Return(nil)
	cr.On("Credentials").Return(&common.CacheGCSCredentials{
		AccessID:   accessID,
		PrivateKey: privateKey,
	})
	defer cr.AssertExpectations(t)

	oldNewCredentialsResolver := NewCredentialsResolver
	defer func() {
		NewCredentialsResolver = oldNewCredentialsResolver
	}()

	NewCredentialsResolver = func(config *common.CacheGCSConfig) (CredentialsResolver, error) {
		return cr, nil
	}

	handler(t)
}

func optsMatcher(expectedMethod string, expectedContentType string) interface{} {
	return mock.MatchedBy(func(opts *storage.SignedURLOptions) bool {
		if opts.GoogleAccessID != accessID {
			return false
		}

		if string(opts.PrivateKey) != privateKey {
			return false
		}

		if opts.Method != expectedMethod {
			return false
		}

		if opts.ContentType != expectedContentType {
			return false
		}

		return true
	})
}

func onMockedSigndeURLGenerator(t *testing.T, tc adapterOperationTestCase, expectedMethod string, expectedContentType string, handler func(t *testing.T)) {
	ug := &MockSignedURLGenerator{}
	ug.On("GetSignedURL", bucketName, objectName, optsMatcher(expectedMethod, expectedContentType)).Return(tc.returnedURL, tc.returnedError)
	defer ug.AssertExpectations(t)

	oldNewSignedURLGenerator := NewSignedURLGenerator
	defer func() {
		NewSignedURLGenerator = oldNewSignedURLGenerator
	}()

	NewSignedURLGenerator = func() SignedURLGenerator {
		return ug
	}

	handler(t)
}

func testAdapterOperation(t *testing.T, tc adapterOperationTestCase, name string, expectedMethod string, expectedContentType string, operation func() *url.URL) {
	t.Run(name, func(t *testing.T) {
		runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
			onMockedCredentialsResolver(t, func(t *testing.T) {
				onMockedSigndeURLGenerator(t, tc, expectedMethod, expectedContentType, func(t *testing.T) {
					u := operation()

					if tc.expectedError != "" {
						assert.Contains(t, output.String(), tc.expectedError)
						return
					}

					require.Empty(t, output.String())

					assert.Equal(t, tc.returnedURL, u.String())
				})
			})
		})
	})
}

func TestAdapterOperation(t *testing.T) {
	tests := map[string]adapterOperationTestCase{
		"error-on-URL-signing": {
			returnedURL:   "",
			returnedError: fmt.Errorf("test error"),
			expectedError: "error while generating GCS pre-signed URL: test error",
		},
		"invalid-URL-returned": {
			returnedURL:   "://test",
			returnedError: nil,
			expectedError: "error while parsing generated URL: parse ://test: missing protocol scheme",
		},
		"valid-configuration": {
			returnedURL:   "https://storage.googleapis.com/test/key?Expires=123456789&GoogleAccessId=test-access-id%40X.iam.gserviceaccount.com&Signature=XYZ",
			returnedError: nil,
			expectedError: "",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			config := defaultGCSCache()

			adapter := new(Adapter)
			adapter.SetTimeout(defaultTimeout)
			adapter.SetConfig(config)
			adapter.SetObjectName(objectName)

			testAdapterOperation(t, tc, "GetDownloadURL", http.MethodGet, "", adapter.GetDownloadURL)
			testAdapterOperation(t, tc, "GetUploadURL", http.MethodPut, "application/octet-stream", adapter.GetUploadURL)
		})
	}
}
