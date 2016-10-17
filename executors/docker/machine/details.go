package machine

import (
	"fmt"
	"io/ioutil"
	"time"

	"github.com/Sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-ci-multi-runner/helpers"
)

type Details struct {
	Name      string
	Created   time.Time `yaml:"-"`
	Used      time.Time `yaml:"-"`
	UsedCount int
	State     machineState
	Reason    string
}

func (m *Details) isUsed() bool {
	return m.State != machineStateIdle
}

func (m *Details) canBeUsed() bool {
	return m.State == machineStateAcquired
}

func (m *Details) match(machineFilter string) bool {
	var query string
	if n, _ := fmt.Sscanf(m.Name, machineFilter, &query); n != 1 {
		return false
	}
	return true
}

func (m *Details) writeDebugInformation() {
	if logrus.GetLevel() < logrus.DebugLevel {
		return
	}

	var details struct {
		Details
		Time       string
		CreatedAgo time.Duration
	}
	details.Details = *m
	details.Time = time.Now().String()
	details.CreatedAgo = time.Since(m.Created)
	data := helpers.ToYAML(&details)
	ioutil.WriteFile("machines/"+details.Name+".yml", []byte(data), 0600)
}

type machinesDetails map[string]*Details
