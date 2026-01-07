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
	var portGroups [][]string // Each inner slice is a group of ports
	var addr string

	if c.ctx == nil {
		c.ctx = context.Background()
	}

	if len(c.PortGroups) > 0 {
		// --port-group flag (preferred for Kubernetes with proper semantics)
		addr = "localhost"

		// The urfave/cli package gives us an unwanted trailing entry, which apparently contains the
		// concatenation of all the --port-group arguments. Elide it.
		portGroupArgs := c.PortGroups[:len(c.PortGroups)-1]

		for _, groupStr := range portGroupArgs {
			ports := strings.Split(groupStr, ",")
			trimmedPorts := make([]string, 0, len(ports))
			for _, port := range ports {
				if trimmed := strings.TrimSpace(port); trimmed != "" {
					trimmedPorts = append(trimmedPorts, trimmed)
				}
			}
			if len(trimmedPorts) > 0 {
				portGroups = append(portGroups, trimmedPorts)
			}
		}

		if len(portGroups) == 0 {
			logrus.Fatalln("No valid port groups found")
		}

	} else if len(c.Ports) > 0 {
		// Legacy --port flag (for backward compatibility)
		addr = "localhost"

		// The urfave/cli package gives us an unwanted trailing entry. Elide it.
		ports := c.Ports[:len(c.Ports)-1]

		// Treat all ports as separate single-port groups (wait for ALL services)
		for _, port := range ports {
			portGroups = append(portGroups, []string{port})
		}

	} else {
		// Environment variables (Docker executor)
		// Collect ports from environment variables
		var envPorts []string
		for _, e := range os.Environ() {
			parts := strings.Split(e, "=")

			switch {
			case len(parts) != 2:
				continue
			case strings.HasSuffix(parts[0], "_TCP_ADDR"):
				addr = parts[1]
			case strings.HasSuffix(parts[0], "_TCP_PORT"):
				envPorts = append(envPorts, parts[1])
			}
		}

		if len(envPorts) > 0 {
			// All ports in one group (wait for ANY port to respond)
			portGroups = append(portGroups, envPorts)
		}
	}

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
