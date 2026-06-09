package test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"gitlab.com/gitlab-org/step-runner/pkg/api/client"
	"gitlab.com/gitlab-org/step-runner/proto"
)

func TestDirName(t *testing.T) string {
	return path.Join(os.TempDir(), strings.ReplaceAll(t.Name(), "/", "-"))
}

func RandJobID() string {
	bytes := make([]byte, 4)
	_, _ = rand.Read(bytes)
	return hex.EncodeToString(bytes)
}

func ProtoRunRequest(t *testing.T, step string, withJob bool) *proto.RunRequest {
	runReq := proto.RunRequest{
		Id:    RandJobID(),
		Steps: step,
		Env:   map[string]string{},
		Job:   &proto.Job{},
	}

	runReq.WorkDir = t.TempDir()
	if withJob {
		runReq.Job = &proto.Job{BuildDir: runReq.WorkDir}
	}

	return &runReq
}

type SyncBuff struct {
	b bytes.Buffer
	sync.RWMutex
}

func (b *SyncBuff) Write(p []byte) (n int, err error) {
	b.Lock()
	defer b.Unlock()
	return b.b.Write(p)
}

func (b *SyncBuff) Len() int {
	b.RLock()
	defer b.RUnlock()
	return b.b.Len()
}

func (b *SyncBuff) String() string {
	b.RLock()
	defer b.RUnlock()
	return b.b.String()
}

type ClosableBuf struct{ SyncBuff }

func (*ClosableBuf) Close() error { return nil }

var timeout = time.Second * 5

func RunRequest(t *testing.T, step string, env map[string]string, vars []client.Variable) *client.RunRequest {
	return &client.RunRequest{
		Id:      RandJobID(),
		Timeout: &timeout,
		Steps: `spec: {}
---
` + step,
		WorkDir:   "",
		Env:       env,
		Variables: vars,
	}
}
