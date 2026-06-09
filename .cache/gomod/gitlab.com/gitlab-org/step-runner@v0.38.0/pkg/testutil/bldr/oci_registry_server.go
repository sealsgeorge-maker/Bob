package bldr

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"
)

const userAgentBypassAuth = "user-agent-bypass-auth"

type serverOptions struct {
	RequireAuth bool
	User        string
	Password    string
}

type ServerOption func(*serverOptions)

func WithRequireAuth(user, password string) ServerOption {
	return func(o *serverOptions) {
		o.RequireAuth = true
		o.User = user
		o.Password = password
	}
}

type OCIRegistryServer struct {
	t       *testing.T
	address string
}

func StartOCIRegistryServer(t *testing.T, opts ...ServerOption) *OCIRegistryServer {
	t.Helper()

	options := &serverOptions{}
	for _, opt := range opts {
		opt(options)
	}

	args := []string{}
	if options.RequireAuth {
		args = append(args, "--require-auth", "--user", options.User, "--password", options.Password)
	}

	binary := Project(t).Binary(".local/bin/oci-registry-server")
	cmd := exec.Command(binary, args...)
	cmd.Stderr = os.Stderr

	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)

	err = cmd.Start()
	require.NoError(t, err)

	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})

	readyMsg := &struct {
		Address string `json:"address"`
	}{}
	require.NoError(t, json.NewDecoder(stdout).Decode(&readyMsg))

	return &OCIRegistryServer{t: t, address: readyMsg.Address}
}

func (s *OCIRegistryServer) Address() string {
	return s.address
}

func (s *OCIRegistryServer) RefToImage(imageName, imageTag string) name.Reference {
	remoteImgRef, err := name.ParseReference(fmt.Sprintf("%s/%s:%s", s.Address(), imageName, imageTag))
	require.NoError(s.t, err)

	return remoteImgRef
}

func (s *OCIRegistryServer) RefToImageDigest(imageName string, digest v1.Hash) name.Reference {
	remoteImgRef, err := name.ParseReference(fmt.Sprintf("%s/%s@%s", s.Address(), imageName, digest))
	require.NoError(s.t, err)

	return remoteImgRef
}

func (s *OCIRegistryServer) Push(remoteImgRef name.Reference, img v1.Image) {
	err := remote.Write(remoteImgRef, img, remote.WithUserAgent(userAgentBypassAuth))
	require.NoError(s.t, err)
}

func (s *OCIRegistryServer) PushImageIndex(remoteImgRef name.Reference, img v1.ImageIndex) {
	err := remote.WriteIndex(remoteImgRef, img, remote.WithUserAgent(userAgentBypassAuth))
	require.NoError(s.t, err)
}

func (s *OCIRegistryServer) PushPlatformImage(ref string, img v1.Image) (name.Reference, v1.ImageIndex) {
	remoteImgRef, err := name.ParseReference(fmt.Sprintf("%s/%s", s.Address(), ref))
	require.NoError(s.t, err)

	imgIndex := OCIImageIndex(s.t).WithImageForThisPlatform(img).Build()
	s.PushImageIndex(remoteImgRef, imgIndex)

	return remoteImgRef, imgIndex
}
