package functions

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/urfave/cli"
	"gitlab.com/gitlab-org/step-runner/pkg/api"
	proxyapi "gitlab.com/gitlab-org/step-runner/pkg/api/proxy"
	"gitlab.com/gitlab-org/step-runner/pkg/di"
	"gitlab.com/gitlab-org/step-runner/proto"
	"google.golang.org/grpc"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

func bootstrap(clictx *cli.Context) error {
	source, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get source path: %w", err)
	}

	destination := clictx.Args().First()
	if destination == "" {
		destination = "/opt/gitlab-runner/gitlab-runner-helper"
	}

	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}

	src, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("failed to open source file %q: %w", source, err)
	}
	defer func() { _ = src.Close() }()

	dest, err := os.Create(destination)
	if err != nil {
		return fmt.Errorf("failed to create destination file: %w", err)
	}
	defer func() { _ = dest.Close() }()

	_, err = io.Copy(dest, src)
	if err != nil {
		return fmt.Errorf("failed to copy file contents: %w", err)
	}

	if err := dest.Close(); err != nil {
		return fmt.Errorf("failed to close file: %w", err)
	}

	return os.Chmod(destination, 0o755)
}

func serve(clictx *cli.Context) error {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)

	listener, err := net.ListenUnix("unix", api.SocketAddr(clictx.String("socket")))
	if err != nil {
		return fmt.Errorf("opening socket: %w", err)
	}
	defer listener.Close()

	service, err := di.NewContainer().StepRunnerService()
	if err != nil {
		return fmt.Errorf("initializing step-runner: %w", err)
	}

	srv := grpc.NewServer()
	proto.RegisterStepRunnerServer(srv, service)

	go func() {
		<-ch
		srv.GracefulStop()
	}()

	return srv.Serve(listener)
}

func proxy(clictx *cli.Context) error {
	conn, err := net.DialUnix("unix", nil, api.SocketAddr(clictx.String("socket")))
	if err != nil {
		return fmt.Errorf("dialing: %w", err)
	}

	return proxyapi.Proxy(os.Stdin, os.Stdout, conn)
}

func init() {
	subcommands := []cli.Command{
		{
			Name:   "bootstrap",
			Action: bootstrap,
		},
		{
			Name:   "serve",
			Action: serve,
			Flags: []cli.Flag{
				cli.StringFlag{Name: "socket", Value: api.DefaultSocketPath()},
			},
		},
		{
			Name:   "proxy",
			Action: proxy,
			Flags: []cli.Flag{
				cli.StringFlag{Name: "socket", Value: api.DefaultSocketPath()},
			},
		},
	}

	common.RegisterCommandWithSubcommands(
		"functions",
		"(internal)",
		common.CommanderFunc(func(ctx *cli.Context) {
			_ = cli.ShowAppHelp(ctx)
		}),
		true,
		subcommands,
	)
}
