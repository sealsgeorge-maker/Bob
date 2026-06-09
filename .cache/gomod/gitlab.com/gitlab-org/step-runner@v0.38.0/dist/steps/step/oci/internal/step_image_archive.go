package internal

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/layout"
	"github.com/google/safearchive/sanitizer"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"
)

const (
	ArchiveName     = "function-image.tar"
	FunctionTempDir = "function-img"
)

type StepImageArchive struct {
	tarFilePath string
}

func NewStepImageArchive(tarFilePath string) *StepImageArchive {
	return &StepImageArchive{
		tarFilePath: tarFilePath,
	}
}

func (o *StepImageArchive) Pack(ctx context.Context, imgIndexDir string) (string, os.FileInfo, error) {
	tarFile, err := o.tarImageIndex(ctx, imgIndexDir)
	if err != nil {
		return "", nil, err
	}

	stat, err := os.Stat(tarFile.Name())
	if err != nil {
		return "", nil, fmt.Errorf("checking tar file info: %w", err)
	}

	return tarFile.Name(), stat, nil
}

func (o *StepImageArchive) tarImageIndex(ctx context.Context, imgIndexDir string) (*os.File, error) {
	file, err := os.OpenFile(o.tarFilePath, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("creating tar file: %w", err)
	}
	defer func() { _ = file.Close() }()

	log.Debug(ctx, "building image index archive", "file", file.Name())

	tw := tar.NewWriter(file)
	defer func() { _ = tw.Close() }()

	err = tw.AddFS(os.DirFS(imgIndexDir))
	if err != nil {
		return nil, fmt.Errorf("packaging image index as tar file: %w", err)
	}

	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("closing tar writer: %w", err)
	}

	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("closing tar file: %w", err)
	}

	return file, nil
}

func (o *StepImageArchive) Unpack(ctx context.Context, outputDir string) (v1.ImageIndex, *oci.Version, error) {
	file, err := os.Open(o.tarFilePath)
	if err != nil {
		return nil, nil, fmt.Errorf("opening tar file: %w", err)
	}
	defer func() { _ = file.Close() }()

	log.Debug(ctx, "unpackaging tar file as image index", "tar file", file.Name())

	if err := o.unpackFile(ctx, file, outputDir); err != nil {
		return nil, nil, fmt.Errorf("unpacking tar file: %w", err)
	}

	imageIndex, err := layout.ImageIndexFromPath(outputDir)
	if err != nil {
		return nil, nil, fmt.Errorf("unpacking tar file: %w", err)
	}

	manifest, err := imageIndex.IndexManifest()
	if err != nil {
		return nil, nil, fmt.Errorf("getting manifest from image index: %w", err)
	}

	versionTxt := manifest.Annotations["org.opencontainers.image.version"]
	if versionTxt == "" {
		return nil, nil, fmt.Errorf("version not found in image index annotation org.opencontainers.image.version")
	}

	version, err := oci.ParseSemanticVersion(versionTxt)
	if err != nil {
		return nil, nil, fmt.Errorf("parsing version %q: %w", versionTxt, err)
	}

	return imageIndex, version, nil
}

func (o *StepImageArchive) unpackFile(ctx context.Context, file io.Reader, outputDir string) error {
	tr := tar.NewReader(file)

	for {
		hdr, err := tr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("advancing to next tar entry: %w", err)
		}

		filePath := filepath.Join(outputDir, sanitizer.SanitizePath(hdr.Name))

		// Use file permissions from the tarball
		// Note: masking to permission bits only because file type bits are not portable (setgid,socket,sticky,etc)
		// Note: on Windows, Go will translate the permissions into read-only or read-write
		perm := os.FileMode(hdr.Mode & 0777)

		switch hdr.Typeflag {
		case tar.TypeDir:
			err = o.writeDir(ctx, filePath, perm)
		case tar.TypeReg:
			err = o.writeFile(ctx, filePath, tr, perm)
		default:
		}

		if err != nil {
			return err
		}
	}
}

func (o *StepImageArchive) writeDir(ctx context.Context, dir string, perm os.FileMode) error {
	log.Debug(ctx, "writing directory", "dir", dir)
	if err := os.MkdirAll(dir, perm); err != nil {
		return fmt.Errorf("creating directory %q: %w", dir, err)
	}

	return nil
}

func (o *StepImageArchive) writeFile(ctx context.Context, path string, content io.Reader, perm os.FileMode) error {
	log.Debug(ctx, "writing file", "file", path)

	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, perm)
	if err != nil {
		return fmt.Errorf("creating file %q: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	if _, err := io.Copy(file, content); err != nil {
		return fmt.Errorf("writing to file %q: %w", path, err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("closing file %q: %w", path, err)
	}

	return nil
}
