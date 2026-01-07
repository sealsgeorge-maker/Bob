package helpers

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/common"
)

type HealthCheckCommand struct {
	ctx context.Context

	Ports      []string `short:"p" long:"port" description:"Service port"`
	PortGroups []string `long:"port-group" description:"Comma-separated ports (wait for ANY within group)"`
}

func NewHealthCheckCommand() cli.Command {
	return common.NewCommand("health-check", "check health for a specific address", &HealthCheckCommand{})
}

func (c *HealthCheckCommand) Execute(_ *cli.Context) {
	if c.ctx == nil {
		c.ctx = context.Background()
	}

	addr, portGroups := c.parsePortConfig()

	if addr == "" || len(portGroups) == 0 {
		logrus.Fatalln("No HOST or PORT found")
	}

	fmt.Printf("waiting for TCP connection to %s with %d service(s)...\n", addr, len(portGroups))

	// Wait for ALL groups to succeed (each group needs at least one port to respond)
	groupWg := sync.WaitGroup{}
	groupWg.Add(len(portGroups))

	for groupIdx, portGroup := range portGroups {
		go c.checkPortGroup(addr, portGroup, groupIdx, groupWg.Done)
	}

	groupWg.Wait()
}

func (c *HealthCheckCommand) parsePortConfig() (addr string, portGroups [][]string) {
	switch {
	case len(c.PortGroups) > 0:
		return c.parsePortGroups()
	case len(c.Ports) > 0:
		return c.parseLegacyPorts()
	default:
		return c.parseEnvPorts()
	}
}

func (c *HealthCheckCommand) parsePortGroups() (string, [][]string) {
	// The urfave/cli package gives us an unwanted trailing entry, which apparently contains the
	// concatenation of all the --port-group arguments. Elide it.
	portGroupArgs := c.PortGroups[:len(c.PortGroups)-1]

	var portGroups [][]string
	for _, groupStr := range portGroupArgs {
		if ports := splitPorts(groupStr); len(ports) > 0 {
			portGroups = append(portGroups, ports)
		}
	}

	if len(portGroups) == 0 {
		logrus.Fatalln("No valid port groups found")
	}

	return "localhost", portGroups
}

func (c *HealthCheckCommand) parseLegacyPorts() (string, [][]string) {
	// The urfave/cli package gives us an unwanted trailing entry. Elide it.
	ports := c.Ports[:len(c.Ports)-1]

	// Treat all ports as separate single-port groups (wait for ALL services)
	var portGroups [][]string
	for _, port := range ports {
		portGroups = append(portGroups, []string{port})
	}

	return "localhost", portGroups
}

func (c *HealthCheckCommand) parseEnvPorts() (string, [][]string) {
	var addr string
	var envPorts []string

	for _, e := range os.Environ() {
		key, val, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		switch {
		case strings.HasSuffix(key, "_TCP_ADDR"):
			addr = val
		case strings.HasSuffix(key, "_TCP_PORT"):
			envPorts = append(envPorts, val)
		}
	}

	var portGroups [][]string
	if len(envPorts) > 0 {
		portGroups = append(portGroups, envPorts)
	}

	return addr, portGroups
}

func splitPorts(s string) []string {
	var result []string
	for _, p := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// checkPortGroup waits for ANY port in the group to respond successfully.
// This is used to implement per-service health checking where a service
// may expose multiple ports but we only need one to be healthy.
func (c *HealthCheckCommand) checkPortGroup(addr string, ports []string, groupIdx int, done func()) {
	defer done()

	fmt.Printf("checking service %d on ports %v...\n", groupIdx+1, ports)

	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()

	wg := sync.WaitGroup{}

	for _, port := range ports {
		wg.Add(1)
		go func(port string) {
			defer wg.Done()
			if checkPort(ctx, addr, port) {
				cancel() // First success stops others
			}
		}(port)
	}

	wg.Wait()
	fmt.Printf("service %d on ports %v is healthy\n", groupIdx+1, ports)
}

// checkPort attempts to dial the specified addr:port until successful or context is cancelled.
// Returns true if the connection succeeded, false if context was cancelled.
func checkPort(ctx context.Context, addr, port string) bool {
	for {
		if success := tryDial(ctx, addr, port); success {
			return true
		}

		if ctx.Err() != nil {
			return false
		}
		time.Sleep(time.Second)
	}
}

func tryDial(ctx context.Context, addr, port string) bool {
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	fmt.Printf("dialing %s:%s...\n", addr, port)
	conn, err := (&net.Dialer{}).DialContext(dialCtx, "tcp", net.JoinHostPort(addr, port))
	if err != nil {
		return false
	}

	_ = conn.Close()
	fmt.Printf("dial succeeded on %s:%s. Exiting...\n", addr, port)
	return true
}
