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
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	"github.com/docker/docker/client"
	"github.com/docker/go-units"
	"github.com/sirupsen/logrus"
	"github.com/urfave/cli"

	"gitlab.com/gitlab-org/gitlab-runner/commands/internal/configfile"
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

const (
	clearDockerCacheDefaultFilter = "label=com.gitlab.gitlab-runner.managed=true"

	clearDockerCacheActionPruneVolumes = "prune-volumes"
	clearDockerCacheActionPrune        = "prune"
	clearDockerCacheActionSpace        = "space"
	clearDockerCacheActionHelp         = "help"
)

// dockerExecutors is the set of executor names whose [runners.docker]
// host should be cleaned by clear-docker-cache.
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
	Action     string   `short:"a" long:"action" description:"Action to perform: prune | prune-volumes | space"`
}

func NewClearDockerCacheCommand() cli.Command {
	return common.NewCommand(
		"clear-docker-cache",
		"remove unused Docker/Podman containers, networks, images and volumes",
		&ClearDockerCacheCommand{
			ConfigFile: GetDefaultConfigFile(),
		},
	)
}

func (c *ClearDockerCacheCommand) Execute(ctx *cli.Context) {
	action := c.resolveAction(ctx)

	if action == clearDockerCacheActionHelp {
		_ = cli.ShowCommandHelp(ctx, ctx.Command.Name)
		return
	}

	filterArgs, err := parseClearDockerCacheFilters(c.filtersOrDefault())
	if err != nil {
		logrus.Fatalln("invalid --filter:", err)
	}

	hosts := c.resolveHosts()
	if len(hosts) == 0 {
		logrus.Infoln("No Docker/Podman hosts found, skipping clear-docker-cache")
		return
	}

	var errs error
	for _, host := range hosts {
		if err := runClearDockerCacheAction(action, host, filterArgs, os.Stdout); err != nil {
			errs = errors.Join(errs, fmt.Errorf("%s: %w", host, err))
		}
	}
	if errs != nil {
		logrus.Fatalln(errs)
	}
}

func (c *ClearDockerCacheCommand) resolveAction(ctx *cli.Context) string {
	if c.Action != "" {
		return c.Action
	}
	if ctx.NArg() > 0 {
		return ctx.Args().First()
	}
	return clearDockerCacheActionPruneVolumes
}

func (c *ClearDockerCacheCommand) filtersOrDefault() []string {
	if len(c.Filter) > 0 {
		return c.Filter
	}
	return []string{clearDockerCacheDefaultFilter}
}

func (c *ClearDockerCacheCommand) resolveHosts() []string {
	if c.Host != "" {
		return []string{c.Host}
	}

	hosts := dockerHostsFromConfig(c.ConfigFile)
	if len(hosts) == 0 {
		// Fall back to the platform default when no docker runners are
		// configured. Preserves legacy behavior for users running
		// clear-docker-cache without a config.toml.
		hosts = []string{client.DefaultDockerHost}
	}
	return hosts
}

func dockerHostsFromConfig(path string) []string {
	cfg := configfile.New(path)
	if err := cfg.Load(); err != nil {
		logrus.WithError(err).Debugln("Could not load config; using default Docker host")
		return nil
	}
	return collectDockerHosts(cfg.Config())
}

func collectDockerHosts(cfg *common.Config) []string {
	if cfg == nil {
		return nil
	}

	seen := make(map[string]struct{})
	var hosts []string
	for _, runner := range cfg.Runners {
		if runner == nil || !dockerExecutors[runner.RunnerSettings.Executor] {
			continue
		}

		host := ""
		if runner.Docker != nil {
			host = runner.Docker.Host
		}
		if host == "" {
			host = client.DefaultDockerHost
		}

		if _, ok := seen[host]; ok {
			continue
		}
		seen[host] = struct{}{}
		hosts = append(hosts, host)
	}
	return hosts
}

// parseClearDockerCacheFilters converts bash-style --filter values (e.g.
// "label=com.gitlab.gitlab-runner.managed=true") into filters.Args. The
// split is on the first "=" so label values themselves may contain "=".
func parseClearDockerCacheFilters(raw []string) (filters.Args, error) {
	args := filters.NewArgs()
	for _, f := range raw {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		key, value, ok := strings.Cut(f, "=")
		if !ok {
			return args, fmt.Errorf("filter %q is not in key=value form", f)
		}
		args.Add(key, value)
	}
	return args, nil
}

func runClearDockerCacheAction(action, host string, filterArgs filters.Args, out io.Writer) error {
	cli, err := newDockerSystemClient(host)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", host, err)
	}
	defer func() { _ = cli.Close() }()

	fmt.Fprintf(out, "\nHost: %s\n", host)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	switch action {
	case clearDockerCacheActionPrune:
		return pruneCache(ctx, cli, filterArgs, false, out)
	case clearDockerCacheActionPruneVolumes:
		return pruneCache(ctx, cli, filterArgs, true, out)
	case clearDockerCacheActionSpace:
		return showSpace(ctx, cli, out)
	default:
		return fmt.Errorf("unknown action %q (expected one of: prune, prune-volumes, space, help)", action)
	}
}

// dockerSystemClient is the subset of the docker SDK Client used by
// clear-docker-cache. Defined so tests can substitute a fake.
type dockerSystemClient interface {
	ContainersPrune(ctx context.Context, pruneFilters filters.Args) (container.PruneReport, error)
	NetworksPrune(ctx context.Context, pruneFilters filters.Args) (network.PruneReport, error)
	ImagesPrune(ctx context.Context, pruneFilters filters.Args) (image.PruneReport, error)
	VolumesPrune(ctx context.Context, pruneFilters filters.Args) (volume.PruneReport, error)
	DiskUsage(ctx context.Context, options types.DiskUsageOptions) (types.DiskUsage, error)
	Close() error
}

// newDockerSystemClient is overridable in tests.
var newDockerSystemClient = func(host string) (dockerSystemClient, error) {
	return client.NewClientWithOpts(
		client.WithHost(host),
		client.WithAPIVersionNegotiation(),
	)
}

func pruneCache(ctx context.Context, cli dockerSystemClient, filterArgs filters.Args, volumes bool, out io.Writer) error {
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

	if volumes {
		vReport, err := cli.VolumesPrune(ctx, filterArgs)
		if err != nil {
			return fmt.Errorf("volumes prune: %w", err)
		}
		fmt.Fprintf(out, "Volumes deleted:    %d (reclaimed %s)\n",
			len(vReport.VolumesDeleted), units.HumanSize(float64(vReport.SpaceReclaimed)))
	}

	return nil
}

func showSpace(ctx context.Context, cli dockerSystemClient, out io.Writer) error {
	usage, err := cli.DiskUsage(ctx, types.DiskUsageOptions{})
	if err != nil {
		return fmt.Errorf("disk usage: %w", err)
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "TYPE\tTOTAL\tSIZE")

	var imagesSize, containersSize int64
	for _, img := range usage.Images {
		imagesSize += img.Size
	}
	for _, c := range usage.Containers {
		containersSize += c.SizeRw
	}
	var volumesSize int64
	for _, v := range usage.Volumes {
		if v.UsageData != nil && v.UsageData.Size > 0 {
			volumesSize += v.UsageData.Size
		}
	}

	fmt.Fprintf(w, "Images\t%d\t%s\n", len(usage.Images), units.HumanSize(float64(imagesSize)))
	fmt.Fprintf(w, "Containers\t%d\t%s\n", len(usage.Containers), units.HumanSize(float64(containersSize)))
	fmt.Fprintf(w, "Local Volumes\t%d\t%s\n", len(usage.Volumes), units.HumanSize(float64(volumesSize)))
	return w.Flush()
}
