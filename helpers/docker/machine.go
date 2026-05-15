package docker

import (
	"context"
)

type Machine interface {
	Create(ctx context.Context, driver, name string, opts ...string) error
	Provision(ctx context.Context, name string) error
	Remove(ctx context.Context, name string) error
	ForceRemove(ctx context.Context, name string) error
	Stop(ctx context.Context, name string) error
	List() (machines []string, err error)
	Exist(ctx context.Context, name string) bool

	CanConnect(ctx context.Context, name string, skipCache bool) bool
	Credentials(ctx context.Context, name string) (Credentials, error)

	// Inspect returns selected fields read from the per-machine state file
	// docker-machine writes after Create. Used to surface post-create
	// reality (the zone a regional MIG placed the instance in, the
	// machine type a Flex MIG selected) as label values on the autoscaling
	// metrics, instead of static operator-supplied values that may not
	// reflect what was actually provisioned.
	//
	// All fields in MachineInfo are best-effort. A missing or malformed
	// state file returns an empty MachineInfo and a non-nil error;
	// callers should treat this as "no discoverable info" rather than a
	// hard failure.
	Inspect(name string) (MachineInfo, error)
}

// MachineInfo carries the subset of docker-machine driver state we read
// off disk for metric-label purposes.
//
// Driver-specific fields (Zone / MachineType / Project) are only populated
// when DriverName matches a driver we have an explicit field schema for —
// currently just "google". For any other driver, only DriverName is set
// and the rest are empty. This is deliberate: we'd rather emit a metric
// with empty target_* labels than surface a value we don't know how to
// interpret (e.g. an AWS zone string going through GCE's strip-last-dash
// region derivation would produce nonsense).
type MachineInfo struct {
	// DriverName is the docker-machine driver that owns this instance
	// (e.g. "google"). Always populated when Inspect returns nil error.
	DriverName string
	// Zone is the cloud zone the instance was actually placed in. For
	// the google driver this is the value of the Driver.Zone field on
	// disk, which the MIG path mutates post-create to reflect regional
	// MIG placement. Empty for other drivers.
	Zone string
	// MachineType is the actual machine type the cloud provider gave us.
	// For Flex MIG this may differ from the operator-preferred type when
	// the MIG falls through its precedence list. Empty for non-google
	// drivers.
	MachineType string
	// Project is the cloud project the instance lives in. From
	// Driver.Project on disk; stable across the instance lifetime. Empty
	// for non-google drivers.
	Project string
}
