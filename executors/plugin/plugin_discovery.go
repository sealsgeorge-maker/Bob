package plugin

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/hashicorp/go-plugin"
)

func discoverPlugin(path string) (plugin.ClientConfig, error) {
	if _, err := os.Stat(path); err != nil {
		return plugin.ClientConfig{}, fmt.Errorf("plugin path %q is not accessible: %w", path, err)
	}
	client := plugin.ClientConfig{
		HandshakeConfig: Handshake,
		Plugins:         PluginMap,
		Cmd:             exec.Command(path),
		AllowedProtocols: []plugin.Protocol{
			plugin.ProtocolGRPC,
		},
	}
	return client, nil
}
