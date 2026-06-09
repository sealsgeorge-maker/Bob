package proxy

import (
	"fmt"
	"net"
	"os"

	"github.com/spf13/cobra"

	"gitlab.com/gitlab-org/step-runner/pkg/api"
	proxyapi "gitlab.com/gitlab-org/step-runner/pkg/api/proxy"
)

func NewCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "proxy",
		Short: "Tunnel gRPC requests/responses from stdin/stdout to the service listening on a local socket",
		Args:  cobra.MaximumNArgs(1),
		RunE:  run,
	}
}

func run(cmd *cobra.Command, args []string) error {
	socketAddr, err := api.GetSocketAddr(args)
	if err != nil {
		return fmt.Errorf("proxy: resolving socket: %w", err)
	}

	conn, err := net.DialUnix("unix", nil, socketAddr)
	if err != nil {
		return fmt.Errorf("proxy: dialing: %w", err)
	}
	return proxyapi.Proxy(os.Stdin, os.Stdout, conn)
}
