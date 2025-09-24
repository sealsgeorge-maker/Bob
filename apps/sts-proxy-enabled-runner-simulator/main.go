package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/sts"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/sts/stream"
)

func main() {
	ctx, cancelFn := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelFn()

	log := logrus.New()
	log.SetLevel(logrus.DebugLevel)
	log.SetOutput(os.Stderr)

	cmd := exec.CommandContext(ctx, "go", "run", "./apps/gitlab-runner-helper", "--debug", "sts-proxy")
	serverIn, err := cmd.StdoutPipe()
	if err != nil {
		log.WithError(err).Fatal("Failed to create stdout pipe")
	}

	serverOut, err := cmd.StdinPipe()
	if err != nil {
		log.WithError(err).Fatal("Failed to create stdin pipe")
	}

	cmd.Stderr = os.Stderr

	go func() {
		err := cmd.Run()
		log.WithError(err).Error("STS proxy command exited with error")
	}()

	ks := sts.NewRunnerTokenKeySource("gitlab-runner-token", 123456)
	s := sts.NewSigner(ks)

	srv := sts.NewServer(log, s)

	listener := stream.NewListener(serverIn, serverOut)

	errCh := make(chan error)

	go func() {
		errCh <- srv.ListenBlocking(listener)
	}()

	select {
	case err := <-errCh:
		log.WithError(err).Error("STS Server exited with error")
	case <-ctx.Done():
		log.Info("Received interrupt signal, shutting down")
	}

	srv.Stop()
}
