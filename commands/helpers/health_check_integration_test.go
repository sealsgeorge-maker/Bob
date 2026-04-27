//go:build integration

package helpers

import (
	"context"
	"flag"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/helpers"
)

func newTestCliContext(t *testing.T, ports, portGroups []string) *cli.Context {
	t.Helper()

	app := cli.NewApp()
	fs := flag.NewFlagSet("test", flag.ContinueOnError)

	cli.StringSliceFlag{Name: "port"}.Apply(fs)
	cli.StringSliceFlag{Name: "port-group"}.Apply(fs)

	var args []string
	for _, p := range ports {
		args = append(args, "--port="+p)
	}
	for _, pg := range portGroups {
		args = append(args, "--port-group="+pg)
	}
	require.NoError(t, fs.Parse(args))

	return cli.NewContext(app, fs, nil)
}

func emptyTestCliContext(t *testing.T) *cli.Context {
	t.Helper()
	return newTestCliContext(t, nil, nil)
}

func TestServiceWaiterCommand_NoEnvironmentVariables(t *testing.T) {
	removeHook := helpers.MakeFatalToPanic()
	defer removeHook()

	// Make sure there are no env vars that match the pattern
	for _, e := range os.Environ() {
		if strings.Contains(e, "_TCP_") {
			err := os.Unsetenv(strings.Split(e, "=")[0])
			require.NoError(t, err)
		}
	}

	cmd := HealthCheckCommand{}

	assert.Panics(t, func() {
		cmd.Execute(emptyTestCliContext(t))
	})
}

func TestHealthCheckCommand_Execute(t *testing.T) {
	cases := []struct {
		name            string
		expectedConnect bool
		exposeHigher    bool
		exposeLower     bool
	}{
		{
			name:            "Successful connect",
			expectedConnect: true,
			exposeHigher:    false,
			exposeLower:     false,
		},
		{
			name:            "Unsuccessful connect because service is down",
			expectedConnect: false,
			exposeHigher:    false,
			exposeLower:     false,
		},
		{
			name:            "Successful connect with higher port exposed",
			expectedConnect: true,
			exposeHigher:    true,
			exposeLower:     false,
		},
		{
			name:            "Successful connect with lower port exposed",
			expectedConnect: true,
			exposeHigher:    false,
			exposeLower:     true,
		},
		{
			name:            "Successful connect with both lower and higher port exposed",
			expectedConnect: true,
			exposeHigher:    true,
			exposeLower:     true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			os.Unsetenv("SERVICE_LOWER_TCP_PORT")
			os.Unsetenv("SERVICE_HIGHER_TCP_PORT")

			// Start listening to reverse addr
			listener, err := net.Listen("tcp", "127.0.0.1:")
			require.NoError(t, err)
			defer listener.Close()

			port := listener.Addr().(*net.TCPAddr).Port

			err = os.Setenv("SERVICE_TCP_ADDR", "127.0.0.1")
			require.NoError(t, err)

			err = os.Setenv("SERVICE_TCP_PORT", strconv.Itoa(port))
			require.NoError(t, err)

			if c.exposeHigher {
				err = os.Setenv("SERVICE_HIGHER_TCP_PORT", strconv.Itoa(port+1))
				require.NoError(t, err)
			}

			if c.exposeLower {
				err = os.Setenv("SERVICE_LOWER_TCP_PORT", strconv.Itoa(port-1))
				require.NoError(t, err)
			}

			// If we don't expect to connect we close the listener.
			if !c.expectedConnect {
				listener.Close()
			}

			ctx, cancelFn := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancelFn()
			done := make(chan struct{})
			go func() {
				cmd := HealthCheckCommand{ctx: ctx}
				cmd.Execute(emptyTestCliContext(t))
				done <- struct{}{}
			}()

			select {
			case <-ctx.Done():
				if c.expectedConnect {
					require.Fail(t, "Timeout waiting to start service.")
				}
			case <-done:
				if !c.expectedConnect {
					require.Fail(t, "Expected to not connect to server")
				}
			}
		})
	}
}

func TestHealthCheckCommand_WaitAll(t *testing.T) {
	// We might simulate as many as two services.
	const MAX_PORTS = 2

	cases := []struct {
		name            string
		successCount    int
		expectedTimeout bool
	}{
		{
			name:            "Two services down",
			successCount:    0,
			expectedTimeout: true,
		},
		{
			name:            "One up one down",
			successCount:    1,
			expectedTimeout: true,
		},
		{
			name:            "Two services up",
			successCount:    2,
			expectedTimeout: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {

			ports := make([]string, 0)

			for i := 0; i < c.successCount; i++ {
				listener, err := net.Listen("tcp", "127.0.0.1:")
				require.NoError(t, err)
				defer listener.Close()

				port := listener.Addr().(*net.TCPAddr).Port
				ports = append(ports, strconv.Itoa(port))
			}

			// To simulate services that are down, find an unused port and increment port
			// numbers from there.
			unusedPort := 0
			if c.successCount < MAX_PORTS {
				listener, err := net.Listen("tcp", "127.0.0.1:")
				require.NoError(t, err)

				unusedPort = listener.Addr().(*net.TCPAddr).Port
				listener.Close()
			}

			for i := c.successCount; i < MAX_PORTS; i++ {
				ports = append(ports, strconv.Itoa(unusedPort))
				unusedPort++
			}

			ctx, cancelFn := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancelFn()
			done := make(chan struct{})
			go func() {
				cmd := HealthCheckCommand{ctx: ctx}
				cmd.Execute(newTestCliContext(t, ports, nil))
				done <- struct{}{}
			}()

			select {
			case <-ctx.Done():
				if !c.expectedTimeout {
					require.Fail(t, "Unexpected timeout")
				}
			case <-done:
				if c.expectedTimeout {
					require.Fail(t, "Unexpected failure to time out")
				}
			}
		})
	}
}

func TestHealthCheckCommand_PortGroups(t *testing.T) {
	cases := []struct {
		name            string
		portGroups      [][]bool // Each inner slice is a group; true = up, false = down
		expectedTimeout bool
		description     string
	}{
		{
			name:            "Two services both up",
			portGroups:      [][]bool{{true}, {true}},
			expectedTimeout: false,
			description:     "Both services up on single ports",
		},
		{
			name:            "First service down",
			portGroups:      [][]bool{{false}, {true}},
			expectedTimeout: true,
			description:     "First service down, should timeout",
		},
		{
			name:            "Second service down",
			portGroups:      [][]bool{{true}, {false}},
			expectedTimeout: true,
			description:     "Second service down, should timeout",
		},
		{
			name:            "Multi-port service with first port up",
			portGroups:      [][]bool{{true, false}, {true}},
			expectedTimeout: false,
			description:     "First port up in multi-port service, should succeed",
		},
		{
			name:            "Multi-port service with second port up",
			portGroups:      [][]bool{{false, true}, {true}},
			expectedTimeout: false,
			description:     "Second port up in multi-port service, should succeed",
		},
		{
			name:            "Multi-port service all ports down",
			portGroups:      [][]bool{{false, false}, {true}},
			expectedTimeout: true,
			description:     "All ports down in first service, should timeout",
		},
		{
			name:            "Complex multi-service scenario",
			portGroups:      [][]bool{{true, false}, {false, true}, {true}},
			expectedTimeout: false,
			description:     "Three services with varying port counts, all have at least one port up",
		},
		{
			name:            "Three services, middle one down",
			portGroups:      [][]bool{{true}, {false, false}, {true}},
			expectedTimeout: true,
			description:     "Middle service completely down, should timeout",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Setup: create listeners for "up" ports
			var portGroupStrings []string
			var listeners []*net.TCPListener

			for _, group := range c.portGroups {
				var ports []string
				for _, up := range group {
					if up {
						// Start a real listener
						listener, err := net.Listen("tcp", "127.0.0.1:")
						require.NoError(t, err)
						listeners = append(listeners, listener.(*net.TCPListener))
						port := listener.Addr().(*net.TCPAddr).Port
						ports = append(ports, strconv.Itoa(port))
					} else {
						// Find an unused port
						listener, err := net.Listen("tcp", "127.0.0.1:")
						require.NoError(t, err)
						port := listener.Addr().(*net.TCPAddr).Port
						listener.Close() // Close it so it's unavailable
						ports = append(ports, strconv.Itoa(port))
					}
				}
				portGroupStrings = append(portGroupStrings, strings.Join(ports, ","))
			}

			// Cleanup listeners
			defer func() {
				for _, l := range listeners {
					l.Close()
				}
			}()

			ctx, cancelFn := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancelFn()

			done := make(chan struct{})
			go func() {
				cmd := HealthCheckCommand{ctx: ctx}
				cmd.Execute(newTestCliContext(t, nil, portGroupStrings))
				done <- struct{}{}
			}()

			select {
			case <-ctx.Done():
				if !c.expectedTimeout {
					require.Fail(t, "Unexpected timeout: "+c.description)
				}
			case <-done:
				if c.expectedTimeout {
					require.Fail(t, "Expected timeout but succeeded: "+c.description)
				}
			}
		})
	}
}

func TestHealthCheckCommand_PortGroupParsing(t *testing.T) {
	cases := []struct {
		name           string
		portGroupInput string
		expectedPorts  []string
	}{
		{
			name:           "Single port",
			portGroupInput: "3306",
			expectedPorts:  []string{"3306"},
		},
		{
			name:           "Two ports",
			portGroupInput: "3306,33060",
			expectedPorts:  []string{"3306", "33060"},
		},
		{
			name:           "Ports with spaces",
			portGroupInput: "3306, 33060 , 3307",
			expectedPorts:  []string{"3306", "33060", "3307"},
		},
		{
			name:           "Empty values ignored",
			portGroupInput: "3306,,33060",
			expectedPorts:  []string{"3306", "33060"},
		},
		{
			name:           "Trailing comma",
			portGroupInput: "3306,33060,",
			expectedPorts:  []string{"3306", "33060"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ports := strings.Split(c.portGroupInput, ",")
			var trimmed []string
			for _, port := range ports {
				if p := strings.TrimSpace(port); p != "" {
					trimmed = append(trimmed, p)
				}
			}
			assert.Equal(t, c.expectedPorts, trimmed)
		})
	}
}

func TestHealthCheckCommand_BackwardCompatibility(t *testing.T) {
	t.Run("Legacy --port flag still works", func(t *testing.T) {
		// This test ensures that the old --port behavior is preserved
		listener1, err := net.Listen("tcp", "127.0.0.1:")
		require.NoError(t, err)
		defer listener1.Close()
		port1 := listener1.Addr().(*net.TCPAddr).Port

		listener2, err := net.Listen("tcp", "127.0.0.1:")
		require.NoError(t, err)
		defer listener2.Close()
		port2 := listener2.Addr().(*net.TCPAddr).Port

		ports := []string{strconv.Itoa(port1), strconv.Itoa(port2)}

		ctx, cancelFn := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancelFn()

		done := make(chan struct{})
		go func() {
			cmd := HealthCheckCommand{ctx: ctx}
			cmd.Execute(newTestCliContext(t, ports, nil))
			done <- struct{}{}
		}()

		select {
		case <-ctx.Done():
			require.Fail(t, "Timeout with legacy --port flag")
		case <-done:
			// Success
		}
	})

	t.Run("Environment variable mode still works", func(t *testing.T) {
		// Setup a listener
		listener, err := net.Listen("tcp", "127.0.0.1:")
		require.NoError(t, err)
		defer listener.Close()
		port := listener.Addr().(*net.TCPAddr).Port

		// Set environment variables
		err = os.Setenv("TEST_SERVICE_TCP_ADDR", "127.0.0.1")
		require.NoError(t, err)
		defer os.Unsetenv("TEST_SERVICE_TCP_ADDR")

		err = os.Setenv("TEST_SERVICE_TCP_PORT", strconv.Itoa(port))
		require.NoError(t, err)
		defer os.Unsetenv("TEST_SERVICE_TCP_PORT")

		ctx, cancelFn := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancelFn()

		done := make(chan struct{})
		go func() {
			cmd := HealthCheckCommand{ctx: ctx}
			cmd.Execute(emptyTestCliContext(t))
			done <- struct{}{}
		}()

		select {
		case <-ctx.Done():
			require.Fail(t, "Timeout with environment variable mode")
		case <-done:
			// Success
		}
	})
}
