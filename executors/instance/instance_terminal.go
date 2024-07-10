package instance

import (
	"fmt"
	"net"
	"net/http"
	"time"

	terminalsession "gitlab.com/gitlab-org/gitlab-runner/session/terminal"

	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
	terminal "gitlab.com/gitlab-org/gitlab-terminal"
)

func (e *executor) Connect() (terminalsession.Conn, error) {
	conn, err := e.client.DialRun(e.Context, e.BuildShell.CmdLine)
	if err != nil {
		return nil, fmt.Errorf("dial run: %w", err)
	}

	return &terminalConn{conn}, nil
}

type terminalConn struct {
	conn net.Conn
}

func (t terminalConn) Start(w http.ResponseWriter, r *http.Request, timeoutCh, disconnectCh chan error) {
	proxy := terminal.NewFileDescriptorProxy(1) // one stopper: terminal exit handler

	terminalsession.ProxyTerminal(
		timeoutCh,
		disconnectCh,
		proxy.StopCh,
		func() {
			upgrader := &websocket.Upgrader{Subprotocols: []string{"terminal.gitlab.com", "base64.terminal.gitlab.com"}}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				logrus.WithError(err).Print("Terminal: upgrading client to websocket failed")
				return
			}

			// ping loop
			go func() {
				for {
					time.Sleep(terminal.BrowserPingInterval)
					deadline := time.Now().Add(5 * time.Second)
					if err := conn.WriteControl(websocket.PingMessage, nil, deadline); err != nil {
						break
					}
				}
			}()

			client := terminal.NewIOWrapper(terminal.Wrap(conn, conn.Subprotocol()))
			defer client.UnderlyingConn().Close()

			if err := proxy.Serve(t.conn, client, "instance", r.RemoteAddr); err != nil {
				logrus.WithError(err).Print("Terminal: error proxying")
			}
		},
	)
}

func (t terminalConn) Close() error {
	return t.conn.Close()
}
