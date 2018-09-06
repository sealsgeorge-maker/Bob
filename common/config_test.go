package common

import (
	"os"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"
	"gitlab.com/ayufan/golang-cli-helpers"
)

// TODO: Remove in 12.0
func TestCacheConfig_DeprecatedSupport_TOML(t *testing.T) {
	content := `
[cache]
  ServerAddress = "server_address"
  AccessKey = "access_key"
  SecretKey = "secret_key"
  BucketName = "bucket_name"
  BucketLocation = "bucket_location"
  Insecure = true
`
	test := struct {
		Cache CacheConfig `toml:"cache,omitempty"`
	}{}

	_, err := toml.Decode(content, &test)
	require.NoError(t, err)

	assert.Equal(t, "server_address", test.Cache.GetServerAddress())
	assert.Equal(t, "access_key", test.Cache.GetAccessKey())
	assert.Equal(t, "secret_key", test.Cache.GetSecretKey())
	assert.Equal(t, "bucket_name", test.Cache.GetBucketName())
	assert.Equal(t, "bucket_location", test.Cache.GetBucketLocation())
	assert.True(t, test.Cache.GetInsecure())
}

type cacheConfigDeprecatedCommand struct {
	Cache CacheConfig `namespace:"cache"`

	test func(c *cacheConfigDeprecatedCommand)
}

func (c *cacheConfigDeprecatedCommand) Execute(cliCtx *cli.Context) {
	c.test(c)
}

func testCacheConfig_DeprecatedSupport_RunCommand(test func(c *cacheConfigDeprecatedCommand), args ...string) {
	cmd := &cacheConfigDeprecatedCommand{test: test}

	app := cli.NewApp()
	app.Commands = []cli.Command{
		{
			Name:   "test",
			Action: cmd.Execute,
			Flags:  clihelpers.GetFlagsFromStruct(cmd),
		},
	}

	args = append([]string{"binary", "test"}, args...)
	app.Run(args)
}

// TODO: Remove in 12.0
func TestCacheConfig_DeprecatedSupport_CliOptions(t *testing.T) {
	test := func(c *cacheConfigDeprecatedCommand) {
		assert.Equal(t, "test_path", c.Cache.GetPath())
		assert.True(t, c.Cache.GetShared())
	}

	testCacheConfig_DeprecatedSupport_RunCommand(test, "--cache-s3-cache-path", "test_path", "--cache-cache-shared")
}

func mockEnv(t *testing.T, key string, value string) func() {
	err := os.Setenv(key, value)
	require.NoError(t, err, "Variable %q not set properly", key)

	return func() {
		err := os.Unsetenv(key)
		assert.NoError(t, err, "Variable %q not unset properly", key)
	}
}

// TODO: Remove in 12.0
func TestCacheConfig_DeprecatedSupport_EnvVariables(t *testing.T) {
	test := func(c *cacheConfigDeprecatedCommand) {
		assert.Equal(t, "test_path", c.Cache.GetPath())
		assert.Equal(t, "server_address", c.Cache.GetServerAddress())
		assert.Equal(t, "access_key", c.Cache.GetAccessKey())
		assert.Equal(t, "secret_key", c.Cache.GetSecretKey())
		assert.Equal(t, "bucket_name", c.Cache.GetBucketName())
		assert.Equal(t, "bucket_location", c.Cache.GetBucketLocation())
		assert.True(t, c.Cache.GetInsecure())
	}

	defer mockEnv(t, "S3_CACHE_PATH", "test_path")()
	defer mockEnv(t, "S3_SERVER_ADDRESS", "server_address")()
	defer mockEnv(t, "S3_ACCESS_KEY", "access_key")()
	defer mockEnv(t, "S3_SECRET_KEY", "secret_key")()
	defer mockEnv(t, "S3_BUCKET_NAME", "bucket_name")()
	defer mockEnv(t, "S3_BUCKET_LOCATION", "bucket_location")()
	defer mockEnv(t, "S3_CACHE_INSECURE", "1")()

	testCacheConfig_DeprecatedSupport_RunCommand(test)
}
