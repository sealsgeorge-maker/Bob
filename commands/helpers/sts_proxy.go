package helpers

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/common"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/sts"
	"gitlab.com/gitlab-org/gitlab-runner/helpers/sts/stream"
)

const (
	defaultSTSProxyPort              = 9876
	defaultSTSProxyConnectionTimeout = 10 * time.Second
)

type STSProxyCommand struct {
	Port                  int           `long:"listen-port" description:"The port to listen on"`
	GRPCConnectionTimeout time.Duration `long:"grpc-connection-timeout" description:"Timeout for gRPC connection"`

	inStream  io.Reader
	outStream io.Writer
}

func (s *STSProxyCommand) Execute(c *cli.Context) {
	ctx, cancelFn := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelFn()

	level := logrus.InfoLevel
	if c.Bool("debug") {
		level = logrus.DebugLevel
	}

	log := logrus.New()
	log.SetOutput(os.Stderr)
	log.SetLevel(level)

	pe := sts.NewProxyEndpoint(s.Port)
	d := stream.NewDialer(s.inStream, s.outStream)

	p, err := sts.NewProxy(log, d, s.GRPCConnectionTimeout, pe)
	if err != nil {
		log.WithError(err).Fatal("Failed to create STS proxy")
	}

	err = p.Run(ctx)
	if err != nil {
		log.WithError(err).Fatal("Failed to start STS proxy server")
	}

	log.Info("STS proxy server stopped; quitting")
}

func newApiProxyCommand() *STSProxyCommand {
	return &STSProxyCommand{
		Port:                  defaultSTSProxyPort,
		GRPCConnectionTimeout: defaultSTSProxyConnectionTimeout,
		inStream:              os.Stdin,
		outStream:             os.Stdout,
	}
}

func init() {
	common.RegisterCommand(
		"sts-proxy",
		"Start the proxy to Runner's STS gRPC Server",
		newApiProxyCommand(),
	)
}
