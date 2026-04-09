package build

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	v1 "github.com/google/go-containerregistry/pkg/v1"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

type Artifact struct {
	Src      string
	Dst      string
	Platform *v1.Platform
}

func NewArtifact(platform *v1.Platform, src, dst string) *Artifact {
	return &Artifact{
		Src:      src,
		Dst:      dst,
		Platform: platform,
	}
}

func (a *Artifact) FS(ctx context.Context) (fs.FS, func(), error) {
	baseDir, err := os.MkdirTemp(os.TempDir(), "")
	if err != nil {
		return nil, func() {}, fmt.Errorf("create temporary directory: %w", err)
	}

	src := filepath.Clean(a.Src)
	dst := filepath.Join(baseDir, filepath.Clean(a.Dst))
	dstDir, _ := filepath.Split(dst)
	cleanup := a.removeDir(ctx, baseDir)

	statSrc, err := os.Stat(src)
	if err != nil {
		cleanup()
		return nil, func() {}, err
	}

	if err := os.MkdirAll(dstDir, 0755); err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf(`create destination directories: %w`, err)
	}

	switch statSrc.IsDir() {
	case true:
		err = a.copyDir(src, dst)
	case false:
		err = a.copyFile(src, dst)
	}

	if err != nil {
		cleanup()
		return nil, func() {}, err
	}

	return os.DirFS(baseDir), cleanup, nil
}

func (a *Artifact) copyFile(src string, dst string) error {
	srcFile, err := os.OpenFile(src, os.O_RDONLY, 0000)
	if err != nil {
		return fmt.Errorf(`open source file: %w`, err)
	}
	defer func() { _ = srcFile.Close() }()

	stat, err := srcFile.Stat()
	if err != nil {
		return fmt.Errorf(`read source file info: %w`, err)
	}

	// Files are created as rw-rw-rw- and are executable if the src file is executable
	// This is consistent with how files are created if the directory is copied, see os.CopyFS
	dstFile, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE, 0o666|stat.Mode().Perm())
	if err != nil {
		return fmt.Errorf(`open destination file: %w`, err)
	}
	defer func() { _ = dstFile.Close() }()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf(`copy source file to destination file: %w`, err)
	}

	if err := dstFile.Close(); err != nil {
		return fmt.Errorf(`close destination file: %w`, err)
	}

	return nil
}

func (a *Artifact) removeDir(ctx context.Context, dstDir string) func() {
	return func() {
		if err := os.RemoveAll(dstDir); err != nil {
			log.Warn(ctx, "failed to remove temporary directory", "dir", dstDir, "err", err)
		}
	}
}

func (a *Artifact) copyDir(src string, dst string) error {
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		return fmt.Errorf(`copy source dir to destination dir: %w`, err)
	}

	return nil
}

func (a *Artifact) String() string {
	return fmt.Sprintf("%s[%s->%s]", a.Platform, a.Src, a.Dst)
}

func (a *Artifact) LogAttrs() []any {
	return []any{
		"src", a.Src,
		"dest", a.Dst,
	}
}
