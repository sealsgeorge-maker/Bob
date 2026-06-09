package promote_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/structpb"

	"gitlab.com/gitlab-org/step-runner/pkg/runner"
	"gitlab.com/gitlab-org/step-runner/pkg/runner/resource/oci"

	"gitlab.com/gitlab-org/step-runner/pkg/testutil/bldr"

	"gitlab.com/gitlab-org/step-runner/dist/steps/step/oci/promote"
)

func TestRun(t *testing.T) {
	t.Run("promotes built step image", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)
		imgRefOne := registry.RefToImage("published/image", "1")
		imgRefOneOne := registry.RefToImage("published/image", "1.1")
		imgRefOneOneZero := registry.RefToImage("published/image", "1.1.0")
		registry.PushImageIndex(imgRefOne, bldr.OCIImageIndex(t).Build())
		registry.PushImageIndex(imgRefOneOne, bldr.OCIImageIndex(t).Build())

		img := bldr.OCIImage(t).WithFile("steps/my-step/func.yml", []byte("spec:\n---\nexec: {command: [bash]}")).Build()
		_, indexImgFile := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(bldr.Version.OneOneZero.String()).Tar()

		workDir := filepath.Dir(indexImgFile)

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()

		stepsCtx := bldr.StepsContext(t).
			WithInput("archive", structpb.NewStringValue(filepath.Base(indexImgFile))).
			WithInput("to_repository", structpb.NewStringValue(registry.Address()+"/published/image")).
			WithGlobalContext(globalCtx).
			Build()

		err := promote.Run(t.Context(), stepsCtx)
		require.NoError(t, err)

		stepYamlPath := filepath.Join("steps", "my-step", "func.yml")
		imageDirOne := fetchImage(t, imgRefOne, bldr.OCIPlatform.ThisPlatform)
		require.FileExists(t, filepath.Join(imageDirOne, stepYamlPath))

		imageDirOneOne := fetchImage(t, imgRefOneOne, bldr.OCIPlatform.ThisPlatform)
		require.FileExists(t, filepath.Join(imageDirOneOne, stepYamlPath))

		imageDirOneOneZero := fetchImage(t, imgRefOneOneZero, bldr.OCIPlatform.ThisPlatform)
		require.FileExists(t, filepath.Join(imageDirOneOneZero, stepYamlPath))

		stepYaml, err := os.ReadFile(filepath.Join(imageDirOneOneZero, stepYamlPath))
		require.NoError(t, err)
		require.Equal(t, "spec:\n---\nexec: {command: [bash]}", string(stepYaml))
	})

	t.Run("does not promote if full semver version already present", func(t *testing.T) {
		registry := bldr.StartOCIRegistryServer(t)

		imgRef := registry.RefToImage("image", "1.1.0")
		img := bldr.OCIImage(t).Build()
		imgIndex, indexImgFile := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(bldr.Version.OneOneZero.String()).Tar()
		registry.PushImageIndex(imgRef, imgIndex)

		workDir := t.TempDir()

		globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).Build()

		stepsCtx := bldr.StepsContext(t).
			WithInput("archive", structpb.NewStringValue(indexImgFile)).
			WithInput("to_repository", structpb.NewStringValue(imgRef.Context().RepositoryStr())).
			WithGlobalContext(globalCtx).
			Build()

		err := promote.Run(t.Context(), stepsCtx)
		require.Error(t, err)
	})
}

// TestRun_Cancel exercises the cancellation paths introduced by wiring the
// builtin into JobCtrl.ListenCancel. Cancelling before Run must propagate
// through the derived cancelCtx and abort the remote registry calls.
func TestRun_Cancel(t *testing.T) {
	tests := map[string]struct {
		cancelFn func(jobCtrl *runner.JobCtrl, ctxCancel context.CancelFunc)
		ctxFn    func() (context.Context, context.CancelFunc)
	}{
		// JobCtrl.RequestCancel closes the JobCtrl channel, which is translated
		// into a cancellation of the ctx passed to the remote registry client.
		"via job ctrl": {
			cancelFn: func(jobCtrl *runner.JobCtrl, _ context.CancelFunc) { jobCtrl.RequestCancel() },
			ctxFn:    func() (context.Context, context.CancelFunc) { return t.Context(), func() {} },
		},
		// Cancelling the parent ctx must also propagate to the derived cancelCtx
		// used by the remote registry client.
		"via context": {
			cancelFn: func(_ *runner.JobCtrl, ctxCancel context.CancelFunc) { ctxCancel() },
			ctxFn:    func() (context.Context, context.CancelFunc) { return context.WithCancel(t.Context()) },
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			registry := bldr.StartOCIRegistryServer(t)

			img := bldr.OCIImage(t).Build()
			_, indexImgFile := bldr.OCIImageIndex(t).WithImageForThisPlatform(img).WithVersion(bldr.Version.OneOneZero.String()).Tar()
			workDir := filepath.Dir(indexImgFile)

			jobCtrl := runner.NewJobCtrl(0)
			globalCtx := bldr.GlobalContext(t).WithProjectDir(workDir).WithJobCtrl(jobCtrl).Build()

			stepsCtx := bldr.StepsContext(t).
				WithInput("archive", structpb.NewStringValue(filepath.Base(indexImgFile))).
				WithInput("to_repository", structpb.NewStringValue(registry.Address()+"/published/image")).
				WithGlobalContext(globalCtx).
				Build()

			ctx, ctxCancel := test.ctxFn()
			test.cancelFn(jobCtrl, ctxCancel)

			err := promote.Run(ctx, stepsCtx)
			require.Error(t, err)
		})
	}
}

func fetchImage(t *testing.T, imgRef name.Reference, platforms ...*v1.Platform) string {
	remoteStore := oci.NewRemoteImageStore(
		filepath.Join(t.TempDir(), "remote-store"),
		oci.WithPlatforms(platforms...))
	imageDir, err := oci.NewClient(remoteStore, remoteStore).Pull(t.Context(), os.LookupEnv, imgRef)
	require.NoError(t, err)

	return imageDir
}
