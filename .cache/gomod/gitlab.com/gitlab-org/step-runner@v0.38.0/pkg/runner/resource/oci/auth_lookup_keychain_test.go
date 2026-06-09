package oci_test

import (
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

func TestMain(m *testing.M) {
	tmpDir := filepath.Join(os.TempDir(), "auth_test")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		panic(fmt.Sprintf("could not create directory %v", err))
	}

	// Create a temporary Go program that acts as a credential helper
	_ = createFakeNativeCredentialHelper(tmpDir)
	_ = createFakeNativeCredentialsStore(tmpDir)
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Add mock helper to PATH
	oldPath := os.Getenv("PATH")
	dir := tmpDir
	pathSep := string(os.PathListSeparator) // ":" on Unix, ";" on Windows
	_ = os.Setenv("PATH", dir+pathSep+oldPath)
	defer func() { _ = os.Setenv("PATH", oldPath) }()

	// Run the test
	os.Exit(m.Run())
}

func createFakeNativeCredentialHelper(path string) string {
	src := `package main
import "fmt"
func main() { 
   fmt.Println("{\"Username\":\"fred\",\"Secret\":\"freds-secret\"}")
}`
	return makeBinary(path, "docker-credential-fake-native-creds", src)
}

func createFakeNativeCredentialsStore(path string) string {
	src := `package main
import "fmt"
func main() { 
   fmt.Println("{\"Username\":\"amy\",\"Secret\":\"amys-secret\"}")
}`
	return makeBinary(path, "docker-credential-fake-native-creds-store", src)
}

func makeBinary(path, binName, src string) string {
	sourceFile := filepath.Join(path, "main.go")
	binaryFile := filepath.Join(path, binName)

	// On Windows, exec.LookPath requires the .exe extension for PATH lookup
	if runtime.GOOS == "windows" {
		binaryFile += ".exe"
	}

	if err := os.WriteFile(sourceFile, []byte(src), 0o644); err != nil {
		_ = os.RemoveAll(path)
		panic(fmt.Sprintf("failed to write go source file: %v", err))
	}

	// Write the Go binary
	cmd := exec.Command("go", "build", "-o", binaryFile, sourceFile)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		_ = os.RemoveAll(path)
		panic(fmt.Sprintf("failed to build fake credential helper: %v", err))
	}

	return binaryFile
}

func TestAuthKeyChain_Resolve(t *testing.T) {
	t.Run("anon when config not found", func(t *testing.T) {
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return "", false })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)
		require.Equal(t, authn.Anonymous, authenticator)
	})

	t.Run("anon when config is empty", func(t *testing.T) {
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return "", true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)
		require.Equal(t, authn.Anonymous, authenticator)
	})

	t.Run("anon when config does not define target auth", func(t *testing.T) {
		encoded := base64.StdEncoding.EncodeToString([]byte("foo:bar"))
		configData := fmt.Sprintf(`{"auths":{"registry.labgit.com":{"auth":"%s"}}}`, encoded)
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)
		require.Equal(t, authn.Anonymous, authenticator)
	})

	t.Run("returns auth when config defines target registry", func(t *testing.T) {
		encoded := base64.StdEncoding.EncodeToString([]byte("foo:bar"))
		configData := fmt.Sprintf(`{"auths":{"registry.gitlab.com":{"auth":"%s"}}}`, encoded)
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "foo", auth.Username)
		require.Equal(t, "bar", auth.Password)
	})

	t.Run("returns auth when config defines target repository", func(t *testing.T) {
		encodedA := base64.StdEncoding.EncodeToString([]byte("user_a:passwd"))
		encodedB := base64.StdEncoding.EncodeToString([]byte("user_b:passwd"))

		cfgData := `{"auths":{
			"registry.gitlab.com":{"auth":"%s"},
			"registry.gitlab.com/image":{"auth":"%s"}
		}}`
		configData := fmt.Sprintf(cfgData, encodedA, encodedB)
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "user_b", auth.Username)
	})

	t.Run("supports authenticating to DockerHub", func(t *testing.T) {
		encoded := base64.StdEncoding.EncodeToString([]byte("user:passwd"))
		configData := fmt.Sprintf(`{"auths":{"https://index.docker.io/v1/":{"auth":"%s"}}}`, encoded)
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("index.docker.io/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "user", auth.Username)
	})

	t.Run("loads credentials from the native credential store", func(t *testing.T) {
		configData := `{"credsStore": "fake-native-creds"}`
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, auth.Username, "fred")
		require.Equal(t, auth.Password, "freds-secret")
	})

	t.Run("loads credentials from a credential helper", func(t *testing.T) {
		configData := `{"credHelpers": {"registry.gitlab.com": "fake-native-creds-store"}}`
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, auth.Username, "amy")
		require.Equal(t, auth.Password, "amys-secret")
	})

	t.Run("loads credentials from an identity token", func(t *testing.T) {
		configData := `{"auths":{"registry.gitlab.com":{"identitytoken":"qwertyuiop"}}}`
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "qwertyuiop", auth.IdentityToken)
	})

	t.Run("loads credentials from a registry token", func(t *testing.T) {
		configData := `{"auths":{"registry.gitlab.com":{"registrytoken":"poiuytrewq"}}}`
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "poiuytrewq", auth.RegistryToken)
	})

	t.Run("loads credentials from username password", func(t *testing.T) {
		configData := `{"auths":{"registry.gitlab.com":{"username":"foo","password":"bar"}}}`
		kc := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true })

		authenticator, err := kc.Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)
		require.Equal(t, "foo", auth.Username)
		require.Equal(t, "bar", auth.Password)
	})

	t.Run("credentials store takes precedence ", func(t *testing.T) {
		configData := ` { "auths": { "registry.gitlab.com": {
      "identitytoken": "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9",
      "registrytoken": "reg_token_abc123",
      "username": "john.doe", 
      "password": "secret123"
    }
  },
  "credHelpers": { "registry.gitlab.com": "fake-native-creds" },
  "credsStore": "fake-native-creds-store"
}
`
		authenticator, err := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true }).
			Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)

		assert.Equal(t, "amy", auth.Username)
		assert.Equal(t, "amys-secret", auth.Password)
		assert.Empty(t, auth.Auth)
		assert.Empty(t, auth.IdentityToken)
		assert.Empty(t, auth.RegistryToken)
	})

	t.Run("credential helper takes second precedence ", func(t *testing.T) {
		configData := ` { "auths": { "registry.gitlab.com": {
      "identitytoken": "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9",
      "registrytoken": "reg_token_abc123",
      "username": "john.doe", 
      "password": "secret123"
    }
  },
  "credHelpers": { "registry.gitlab.com": "fake-native-creds" }
}
`
		authenticator, err := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true }).
			Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)

		assert.Equal(t, "fred", auth.Username)
		assert.Equal(t, "freds-secret", auth.Password)
		assert.Empty(t, auth.Auth)
		assert.Empty(t, auth.IdentityToken)
		assert.Equal(t, "reg_token_abc123", auth.RegistryToken)
	})

	t.Run("auth takes precedence over userna:password", func(t *testing.T) {
		configData := `{ "auths": { "registry.gitlab.com": { "username": "john.doe", "password": "secret123", "auth": "%s" } } }`
		configData = fmt.Sprintf(configData, base64.StdEncoding.EncodeToString([]byte("foo:bar")))

		authenticator, err := oci.NewAuthLookupKeychain(t.Context(), func(string) (string, bool) { return configData, true }).
			Resolve(name.MustParseReference("registry.gitlab.com/image:1.0.0").Context())
		require.NoError(t, err)

		auth, err := authenticator.Authorization()
		require.NoError(t, err)

		assert.Equal(t, "foo", auth.Username)
		assert.Equal(t, "bar", auth.Password)
		assert.Empty(t, auth.Auth)
	})
}
