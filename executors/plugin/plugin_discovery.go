package plugin

import (
	"os"
	"os/exec"

	"github.com/hashicorp/go-plugin"
	"github.com/sirupsen/logrus"
)

func discoverPlugin(path string) plugin.ClientConfig {
	_, err := os.Stat(path)
	if err != nil {
		logrus.Debugln("Plugin Path is not accesible, cannot load plugin")
	}
	client := plugin.ClientConfig{
		HandshakeConfig: Handshake,
		Plugins:         PluginMap,
		Cmd:             exec.Command(path),
		AllowedProtocols: []plugin.Protocol{
			plugin.ProtocolGRPC,
		},
	}
	return client
}
