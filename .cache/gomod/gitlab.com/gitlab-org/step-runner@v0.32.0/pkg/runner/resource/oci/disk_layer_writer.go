package oci

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/safearchive/sanitizer"
	"github.com/google/safearchive/tar"

	"gitlab.com/gitlab-org/step-runner/pkg/runner/log"
)

type DiskLayerWriter struct{}

func NewDiskLayerWriter() *DiskLayerWriter {
	return &DiskLayerWriter{}
}

func (w *DiskLayerWriter) Write(ctx context.Context, layers []v1.Layer, outputDir string) error {
	for _, layer := range layers {
		if err := w.writeLayerToDisk(ctx, layer, outputDir); err != nil {
			hash, _ := layer.Digest()
			return fmt.Errorf("layer %q: %w", hash, err)
		}
	}

	return nil
}

func (w *DiskLayerWriter) writeLayerToDisk(ctx context.Context, layer v1.Layer, dir string) error {
	layerRd, err := layer.Uncompressed()
	if err != nil {
		return fmt.Errorf("opening uncompressed reader: %w", err)
	}
	defer func() { _ = layerRd.Close() }()

	tr := tar.NewReader(layerRd)

	for {
		hdr, err := tr.Next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("advancing to next tar entry: %w", err)
		}

		filePath := filepath.Join(dir, sanitizer.SanitizePath(hdr.Name))

		// Use file permissions from the tarball
		// Note: masking to permission bits only because file type bits are not portable (setgid,socket,sticky,etc)
		// Note: on Windows, Go will translate the permissions into read-only or read-write
		perm := os.FileMode(hdr.Mode & 0o777)

		switch hdr.Typeflag {
		case tar.TypeDir:
			err = w.writeDir(ctx, filePath, perm)
		case tar.TypeReg:
			err = w.writeFile(ctx, filePath, tr, perm)
		default:
		}

		if err != nil {
			return err
		}
	}
}

func (w *DiskLayerWriter) writeDir(ctx context.Context, dir string, perm os.FileMode) error {
	log.Debug(ctx, "writing directory", "dir", dir)
	if err := os.MkdirAll(dir, perm); err != nil {
		return fmt.Errorf("creating directory %q: %w", dir, err)
	}

	return nil
}

func (w *DiskLayerWriter) writeFile(ctx context.Context, path string, content io.Reader, perm os.FileMode) error {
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
