package machine

import (
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/helpers"
)

type machineDetails struct {
	Name       string
	Created    time.Time `yaml:"-"`
	Used       time.Time `yaml:"-"`
	UsedCount  int
	State      machineState
	Reason     string
	RetryCount int
	LastSeen   time.Time

	// targets carries the target-location labels (target_zone,
	// target_region, target_project, target_architecture,
	// target_machine_type) attached to gitlab_runner_autoscaling_*
	// metric emissions. Populated by Inspect-driven reads of the
	// docker-machine config.json — see targetLabelsFromInspect.
	//
	// Two write paths converge here:
	//   - ensureDetails populates on first observation of a machine
	//     name. For machines rehydrated on process restart (existing
	//     VMs discovered via List), config.json already exists and
	//     yields the labels immediately.
	//   - createWithGrowthCapacity overwrites after a newly-created
	//     machine's Create call returns, picking up any post-create
	//     mutations the driver made (notably regional MIG's
	//     discovered-zone write-back).
	//
	// Cached on the struct so used/removed emissions later in the
	// lifecycle don't need to re-Inspect or carry a *RunnerConfig
	// reference. yaml:"-" excludes it from writeDebugInformation's
	// CSV dump; it isn't state-recovery data — config.json is.
	targets targetLabels `yaml:"-"`

	lock sync.Mutex
}

type machineInfo struct {
	Name       string
	Created    time.Time `yaml:"-"`
	Used       time.Time `yaml:"-"`
	UsedCount  int
	State      machineState
	Reason     string
	RetryCount int
	LastSeen   time.Time
}

func (m *machineDetails) Lock() {
	m.lock.Lock()
}

func (m *machineDetails) Unlock() {
	m.lock.Unlock()
}

func (m *machineDetails) info() machineInfo {
	return machineInfo{
		Name:       m.Name,
		Created:    m.Created,
		Used:       m.Used,
		UsedCount:  m.UsedCount,
		State:      m.State,
		Reason:     m.Reason,
		RetryCount: m.RetryCount,
		LastSeen:   m.LastSeen,
	}
}

func (m *machineDetails) isPersistedOnDisk() bool {
	// Machines in creating phase might or might not be persisted on disk
	// this is due to async nature of machine creation process
	// where to `docker-machine create` is the one that is creating relevant files
	// and it is being executed with undefined delay
	return m.State != machineStateCreating
}

func (m *machineDetails) isUsed() bool {
	return m.State != machineStateIdle
}

func (m machineInfo) isStuckOnRemove() bool {
	return m.State == machineStateRemoving && m.RetryCount >= removeRetryTries
}

func (m machineInfo) isDead() bool {
	return m.State == machineStateIdle &&
		time.Since(m.LastSeen) > machineDeadInterval
}

func (m *machineDetails) canBeUsed() bool {
	return m.State == machineStateAcquired
}

func (m *machineDetails) match(machineFilter string) bool {
	var query string
	if n, _ := fmt.Sscanf(m.Name, machineFilter, &query); n != 1 {
		return false
	}
	return true
}

func (m *machineDetails) writeDebugInformation() {
	if logrus.GetLevel() < logrus.DebugLevel {
		return
	}

	var details struct {
		Details    machineInfo
		Time       string
		CreatedAgo time.Duration
	}

	details.Details = m.info()
	details.Time = time.Now().String()
	details.CreatedAgo = time.Since(m.Created)
	data := helpers.ToYAML(&details)
	_ = os.WriteFile("machines/"+details.Details.Name+".yml", []byte(data), 0o600)
}

func (m *machineDetails) logger() *logrus.Entry {
	return logrus.WithFields(logrus.Fields{
		"name":      m.Name,
		"lifetime":  time.Since(m.Created),
		"used":      time.Since(m.Used),
		"usedCount": m.UsedCount,
		"reason":    m.Reason,
	})
}

type machinesDetails map[string]*machineDetails
