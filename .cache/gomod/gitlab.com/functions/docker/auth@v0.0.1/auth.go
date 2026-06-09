package auth

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// AuthEntry holds base64-encoded credentials for a single registry.
type AuthEntry struct {
	Auth string `json:"auth,omitempty"`
}

// DockerConfig represents the structure of a Docker config.json file.
type DockerConfig struct {
	Auths       map[string]AuthEntry `json:"auths,omitempty"`
	CredHelpers map[string]string    `json:"credHelpers,omitempty"`
	CredsStore  string               `json:"credsStore,omitempty"`
}

// OutputFile is the envelope format written to output and export files.
type OutputFile struct {
	Name  string          `json:"name"`
	Value json.RawMessage `json:"value"`
}

// Params holds the resolved inputs for configuring Docker auth.
// All paths must be fully resolved — the library does not apply defaults
// (e.g. it will not locate ~/.docker/config.json when ConfigPath is empty).
type Params struct {
	ConfigPath string // Path to an existing Docker config.json. If empty or non-existent, an empty config is used.
	Registry   string
	Username   string
	Password   string
	HelperName string
	StoreName  string
	OutputFile string
	ExportFile string
}

func (p Params) validate() error {
	if p.OutputFile == "" && p.ExportFile == "" {
		return fmt.Errorf("at least one of output file or export file is required")
	}

	hasAuth := p.Username != ""
	hasHelper := p.HelperName != ""
	hasStore := p.StoreName != ""

	count := 0
	for _, b := range []bool{hasAuth, hasHelper, hasStore} {
		if b {
			count++
		}
	}

	if count == 0 {
		return fmt.Errorf("provide one of username, helper name, or store name")
	}
	if count > 1 {
		return fmt.Errorf("only one of username, helper name, or store name can be set")
	}

	switch {
	case hasAuth:
		if p.Registry == "" {
			return fmt.Errorf("registry is required when username is set")
		}
		if p.Password == "" {
			return fmt.Errorf("password is required when username is set")
		}
	case hasHelper:
		if p.Registry == "" {
			return fmt.Errorf("registry is required when helper name is set")
		}
	}

	return nil
}

// Run validates p, reads the existing Docker config, applies the requested auth
// configuration, and writes the result to the specified output files.
func Run(p Params) error {
	if err := p.validate(); err != nil {
		return err
	}

	cfg, err := readConfig(p.ConfigPath)
	if err != nil {
		return err
	}

	switch {
	case p.Username != "":
		authString := p.Username + ":" + p.Password
		encoded := base64.StdEncoding.EncodeToString([]byte(authString))
		cfg.Auths[p.Registry] = AuthEntry{Auth: encoded}

	case p.HelperName != "":
		cfg.CredHelpers[p.Registry] = p.HelperName

	case p.StoreName != "":
		cfg.CredsStore = p.StoreName
	}

	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling docker config: %w", err)
	}

	outputPaths := []string{p.OutputFile, p.ExportFile}
	outputNames := []string{"auth", "DOCKER_AUTH_CONFIG"}

	for i, path := range outputPaths {
		if path == "" {
			continue
		}

		var output OutputFile
		if i == 0 { // output-file: JSON as raw object
			output = OutputFile{
				Name:  outputNames[i],
				Value: cfgJSON,
			}
		} else { // export-file: JSON as string
			cfgJSONString, err := json.Marshal(string(cfgJSON))
			if err != nil {
				return fmt.Errorf("marshalling config JSON as string: %w", err)
			}
			output = OutputFile{
				Name:  outputNames[i],
				Value: cfgJSONString,
			}
		}

		outputJSON, err := json.Marshal(output)
		if err != nil {
			return fmt.Errorf("marshalling output: %w", err)
		}

		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("creating directory for %s: %w", path, err)
		}

		if err := os.WriteFile(path, outputJSON, 0o600); err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
	}

	return nil
}

func readConfig(path string) (DockerConfig, error) {
	cfg := DockerConfig{
		Auths:       make(map[string]AuthEntry),
		CredHelpers: make(map[string]string),
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("reading config: %w", err)
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("parsing config: %w", err)
	}

	if cfg.Auths == nil {
		cfg.Auths = make(map[string]AuthEntry)
	}
	if cfg.CredHelpers == nil {
		cfg.CredHelpers = make(map[string]string)
	}

	return cfg, nil
}
