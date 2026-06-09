package provider

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/go-hclog"
)

type InstanceGroup interface {
	Init(ctx context.Context, logger hclog.Logger, settings Settings) (ProviderInfo, error)

	// Update updates instance data from the instance group, passing a function
	// to perform instance reconciliation.
	Update(ctx context.Context, fn func(instance string, state State)) error

	// Increase requests more instances to be created. It returns how many
	// instances were successfully requested.
	Increase(ctx context.Context, n int) (succeeded int, err error)

	// Decrease removes the specified instances from the instance group. It
	// returns instance IDs of successful requests for removal.
	Decrease(ctx context.Context, instances []string) (succeeded []string, err error)

	// ConnectInfo returns additional information about an instance,
	// useful for creating a connection.
	ConnectInfo(ctx context.Context, instance string) (ConnectInfo, error)

	// Heartbeat returns an error if there has been an issue detected with a given instance.
	// useful for checking if an instance is still alive.
	Heartbeat(ctx context.Context, instance string) error

	// Suspend requests suspension of the specified instances. The provisioner
	// filters inputs to StateRunning, StateSuspending, and StateSuspended
	// before calling this method. Implementations should treat
	// already-suspended instances as a no-op success.
	//
	// This is a fire-and-forget request: implementations should initiate the
	// suspend and return without waiting for completion. The actual state
	// transition (StateRunning -> StateSuspending -> StateSuspended) is observed
	// via subsequent Update calls.
	//
	// Partial success is expected: succeeded contains instance IDs where the
	// request was accepted. Instances not in succeeded will be retried.
	// err may be set alongside a non-empty succeeded list to report issues
	// with the remaining instances.
	Suspend(ctx context.Context, instances []string) (succeeded []string, err error)

	// Resume requests resumption of the specified instances. The provisioner
	// filters inputs to StateSuspended and StateResuming before calling this
	// method; implementations can assume those are the only input states.
	//
	// This is a fire-and-forget request: implementations should initiate the
	// resume and return without waiting for completion. The actual state
	// transition (StateSuspended -> StateResuming -> StateRunning) is observed
	// via subsequent Update calls.
	//
	// Partial success is expected: succeeded contains instance IDs where the
	// request was accepted. err may be set alongside a non-empty succeeded
	// list to report issues with the remaining instances.
	Resume(ctx context.Context, instances []string) (succeeded []string, err error)

	// Shutdown performs any cleanup tasks required when the plugin is to shutdown.
	Shutdown(ctx context.Context) error
}

// State is the state of an instance.
type State string

const (
	StateCreating State = "creating"
	StateRunning  State = "running"
	StateDeleting State = "deleting"
	StateDeleted  State = "deleted"
	StateTimeout    State = "timeout"
	StateSuspending State = "suspending"
	StateSuspended  State = "suspended"
	StateResuming   State = "resuming"
)

// Capability represents a feature that a provider plugin may support.
type Capability string

const (
	CapabilitySuspendResume Capability = "suspend_resume"
)

// ProviderInfo is information about the provider returned from Init().
type ProviderInfo struct {
	ID           string
	MaxSize      int
	Version      string
	BuildInfo    string
	Capabilities []Capability
}

type Settings struct {
	ConnectorConfig
}

// ConnectorConfig is used to describe how an instance is setup for
// connecting to.
type ConnectorConfig struct {
	OS   string `json:"os"`   // the OS of the instance
	Arch string `json:"arch"` // The CPU architecture of the instance

	Protocol             Protocol      `json:"protocol"`
	ProtocolPort         int           `json:"protocol_port"`
	Username             string        `json:"username"`
	Password             string        `json:"password"`
	Key                  []byte        `json:"key"`
	UseStaticCredentials bool          `json:"use_static_credentials"`
	Keepalive            time.Duration `json:"keepalive"`
	Timeout              time.Duration `json:"timeout"`
}

// Protocol is the protocol supported by an instance: ssh, winrm
type Protocol string

// Valid checks that the protocol is a supported type.
func (p Protocol) Valid() error {
	switch p {
	case ProtocolSSH, ProtocolWinRM, ProtocolWinRMHttps:
		return nil
	}
	return fmt.Errorf("invalid protocol: must be either winrm, ssh, or winrm+https")
}

// Validate port range and allow for 0 default / omit
func IsValidPort(p int) bool { return p >= 0 && p <= 65536 }

const (
	ProtocolSSH        Protocol = "ssh"
	ProtocolWinRM      Protocol = "winrm"
	ProtocolWinRMHttps Protocol = "winrm+https"
)

var DefaultProtocolPorts = map[Protocol]int{
	ProtocolSSH:        22,
	ProtocolWinRM:      5985,
	ProtocolWinRMHttps: 5986,
}

// ConnectInfo provides useful information for connecting to an instance.
type ConnectInfo struct {
	ConnectorConfig
	ID           string `json:"id,omitempty"`            // id of the instance
	ExternalAddr string `json:"external_addr,omitempty"` // external address of the instance
	InternalAddr string `json:"internal_addr,omitempty"` // internal address of the instance

	// Expires is an optional time in the future when details regarding the
	// connection (such as authentication) have expired and need refreshing.
	Expires *time.Time `json:"expires,omitempty"`
}

var (
	ErrInstanceUnhealthy          = errors.New("instance is unhealthy")
	ErrCapabilityNotSupported     = errors.New("capability not supported")
	ErrSuspendResumeNotSupported  = fmt.Errorf("%w: %s", ErrCapabilityNotSupported, CapabilitySuspendResume)
)
