package gcs

import (
	"bytes"
	"net/url"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

var privateKey = `-----BEGIN RSA PRIVATE KEY-----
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

func defaultGCSCache() *common.CacheConfig {
	return &common.CacheConfig{
		Type:       "gcs",
		BucketName: "test",
		GCS: &common.CacheGCSConfig{
			AccessID:   "test-access-id@X.iam.gserviceaccount.com",
			PrivateKey: privateKey,
		},
	}
}

func emptyCredentialsGCSCache() *common.CacheConfig {
	config := defaultGCSCache()
	config.GCS = &common.CacheGCSConfig{}

	return config
}

func defaultCacheBuild(cacheConfig *common.CacheConfig) *common.Build {
	return &common.Build{
		JobResponse: common.JobResponse{
			RunnerInfo: common.RunnerInfo{
				Timeout: 3600,
			},
		},
		Runner: &common.RunnerConfig{
			RunnerSettings: common.RunnerSettings{
				Cache: cacheConfig,
			},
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

type adapterOperationTestCase struct {
	noGCSConfig   bool
	accessId      string
	privateKey    string
	expectedError string
}

func testAdapterOperationWithMissingCredentials(t *testing.T, name string, tc adapterOperationTestCase, operation func() *url.URL) {
	t.Run(name, func(t *testing.T) {
		runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
			u := operation()

			assert.Nil(t, u)
			assert.Contains(t, output.String(), tc.expectedError)
		})
	})
}

func TestAdapterOperation_MissingCredentials(t *testing.T) {
	tests := map[string]adapterOperationTestCase{
		"no-credentials": {expectedError: "storage: missing required GoogleAccessID"},
		"no-access-id":   {privateKey: privateKey, expectedError: "storage: missing required GoogleAccessID"},
		"no-private-key": {accessId: "access-id", expectedError: "storage: exactly one of PrivateKey or SignedBytes must be set"},
		"no-gcs-config":  {noGCSConfig: true, expectedError: "Missing GCS credentials"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			config := emptyCredentialsGCSCache()
			if tc.noGCSConfig {
				config.GCS = nil
			} else {
				config.GCS.AccessID = tc.accessId
				config.GCS.PrivateKey = tc.privateKey
			}

			build := defaultCacheBuild(config)

			adapter := new(Adapter)
			adapter.SetBuild(build)
			adapter.SetConfig(config)
			adapter.SetObjectName("key")

			testAdapterOperationWithMissingCredentials(t, "GetDownloadURL", tc, adapter.GetDownloadURL)
			testAdapterOperationWithMissingCredentials(t, "GetUploadURL", tc, adapter.GetUploadURL)
		})
	}
}

func testAdapterOperation(t *testing.T, name string, operation func() *url.URL) {
	t.Run(name, func(t *testing.T) {
		runOnHijackedLogrusOutput(t, func(t *testing.T, output *bytes.Buffer) {
			u := operation()

			assert.Regexp(t, "^https://storage.googleapis.com/test/key", u.String())
			assert.Regexp(t, "Expires=\\d+", u.String())
			assert.Contains(t, u.String(), "GoogleAccessId=test-access-id%40X.iam.gserviceaccount.com")
			assert.Contains(t, u.String(), "Signature=")
			assert.Empty(t, output.String())
		})
	})
}

func TestAdapterOperation(t *testing.T) {
	config := defaultGCSCache()
	build := defaultCacheBuild(config)

	adapter := new(Adapter)
	adapter.SetBuild(build)
	adapter.SetConfig(config)
	adapter.SetObjectName("key")

	testAdapterOperation(t, "GetDownloadURL", adapter.GetDownloadURL)
	testAdapterOperation(t, "GetUploadURL", adapter.GetUploadURL)
}
