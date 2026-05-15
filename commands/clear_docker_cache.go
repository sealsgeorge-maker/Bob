package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/client"
	"github.com/docker/go-units"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/commands/internal/configfile"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const clearDockerCacheDefaultFilter = "label=com.gitlab.gitlab-runner.managed=true"

var dockerExecutors = map[string]bool{
	"docker":            true,
	"docker-windows":    true,
	"docker-autoscaler": true,
	"docker+machine":    true,
}

type ClearDockerCacheCommand struct {
	ConfigFile string   `short:"c" long:"config" env:"CONFIG_FILE" description:"Config file"`
	Filter     []string `short:"f" long:"filter" env:"FILTER_FLAG" env-delim:"," description:"Filter applied when pruning (default: label=com.gitlab.gitlab-runner.managed=true)"`
	Host       string   `short:"H" long:"host" env:"DOCKER_HOST" description:"Connect to this Docker/Podman host instead of those configured in config.toml"`
}

func NewClearDockerCacheCommand() cli.Command {
	return common.NewCommand(
		"clear-docker-cache",
		"remove unused Docker/Podman containers, networks, images and volumes",
		&ClearDockerCacheCommand{ConfigFile: GetDefaultConfigFile()},
	)
}

func (c *ClearDockerCacheCommand) Execute(ctx *cli.Context) {
	action := "prune-volumes"
	if ctx.NArg() > 0 {
		action = ctx.Args().First()
	}
	if action == "help" {
		_ = cli.ShowCommandHelp(ctx, ctx.Command.Name)
		return
	}

	raw := c.Filter
	if len(raw) == 0 {
		raw = []string{clearDockerCacheDefaultFilter}
	}
	filterArgs, err := parseClearDockerCacheFilters(raw)
	if err != nil {
		logrus.Fatalln("invalid --filter:", err)
	}

	var errs error
	for _, host := range c.resolveHosts() {
		if err := runClearDockerCacheAction(action, host, filterArgs, os.Stdout); err != nil {
			errs = errors.Join(errs, fmt.Errorf("%s: %w", host, err))
		}
	}
	if errs != nil {
		logrus.Fatalln(errs)
	}
}

func (c *ClearDockerCacheCommand) resolveHosts() []string {
	if c.Host != "" {
		return []string{c.Host}
	}

	cfg := configfile.New(c.ConfigFile)
	if err := cfg.Load(); err != nil {
		logrus.WithError(err).Debugln("Could not load config; using default Docker host")
		return []string{client.DefaultDockerHost}
	}

	hosts := dockerHostsFromConfig(cfg.Config())
	if len(hosts) == 0 {
		return []string{client.DefaultDockerHost}
	}
	return hosts
}

func dockerHostsFromConfig(cfg *common.Config) []string {
	if cfg == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var hosts []string
	for _, r := range cfg.Runners {
		if r == nil || !dockerExecutors[r.RunnerSettings.Executor] {
			continue
		}
		host := client.DefaultDockerHost
		if r.Docker != nil && r.Docker.Host != "" {
			host = r.Docker.Host
		}
		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	return hosts
}

// parseClearDockerCacheFilters splits on the first "=" so label values
// themselves may contain "=" (e.g. label=com.example.key=value).
func parseClearDockerCacheFilters(raw []string) (filters.Args, error) {
	args := filters.NewArgs()
	for _, f := range raw {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		k, v, ok := strings.Cut(f, "=")
		if !ok {
			return args, fmt.Errorf("filter %q is not in key=value form", f)
		}
		args.Add(k, v)
	}
	return args, nil
}

func runClearDockerCacheAction(action, host string, filterArgs filters.Args, out io.Writer) error {
	cli, err := client.NewClientWithOpts(client.WithHost(host), client.WithAPIVersionNegotiation())
	if err != nil {
		return fmt.Errorf("connect to %s: %w", host, err)
	}
	defer func() { _ = cli.Close() }()

	fmt.Fprintf(out, "\nHost: %s\n", host)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	switch action {
	case "prune", "prune-volumes":
		cReport, err := cli.ContainersPrune(ctx, filterArgs)
		if err != nil {
			return fmt.Errorf("containers prune: %w", err)
		}
		fmt.Fprintf(out, "Containers deleted: %d (reclaimed %s)\n",
			len(cReport.ContainersDeleted), units.HumanSize(float64(cReport.SpaceReclaimed)))

		nReport, err := cli.NetworksPrune(ctx, filterArgs)
		if err != nil {
			return fmt.Errorf("networks prune: %w", err)
		}
		fmt.Fprintf(out, "Networks deleted:   %d\n", len(nReport.NetworksDeleted))

		iReport, err := cli.ImagesPrune(ctx, filterArgs)
		if err != nil {
			return fmt.Errorf("images prune: %w", err)
		}
		fmt.Fprintf(out, "Images deleted:     %d (reclaimed %s)\n",
			len(iReport.ImagesDeleted), units.HumanSize(float64(iReport.SpaceReclaimed)))

		if action == "prune-volumes" {
			vReport, err := cli.VolumesPrune(ctx, filterArgs)
			if err != nil {
				return fmt.Errorf("volumes prune: %w", err)
			}
			fmt.Fprintf(out, "Volumes deleted:    %d (reclaimed %s)\n",
				len(vReport.VolumesDeleted), units.HumanSize(float64(vReport.SpaceReclaimed)))
		}
		return nil

	case "space":
		usage, err := cli.DiskUsage(ctx, types.DiskUsageOptions{})
		if err != nil {
			return fmt.Errorf("disk usage: %w", err)
		}
		var imgSize, ctSize, volSize int64
		for _, img := range usage.Images {
			imgSize += img.Size
		}
		for _, c := range usage.Containers {
			ctSize += c.SizeRw
		}
		for _, v := range usage.Volumes {
			if v.UsageData != nil {
				volSize += v.UsageData.Size
			}
		}
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "TYPE\tTOTAL\tSIZE")
		fmt.Fprintf(w, "Images\t%d\t%s\n", len(usage.Images), units.HumanSize(float64(imgSize)))
		fmt.Fprintf(w, "Containers\t%d\t%s\n", len(usage.Containers), units.HumanSize(float64(ctSize)))
		fmt.Fprintf(w, "Local Volumes\t%d\t%s\n", len(usage.Volumes), units.HumanSize(float64(volSize)))
		return w.Flush()

	default:
		return fmt.Errorf("unknown action %q (expected: prune, prune-volumes, space, help)", action)
	}
}
