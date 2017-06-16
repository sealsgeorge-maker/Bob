package ovirt

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/gitlab-org/gitlab-ci-multi-runner/helpers"
)

const ovrtCAFile = ""

var ovrt = Ovirt{
	URL:      "https://ovirt.gitlab.com",
	Username: "tester",
	Password: "tester",
	Timeout:  300,
}

//------------------------------------------------------------------------------
// Unit Tests
//------------------------------------------------------------------------------

func TestOvirtControlID(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type ReqJSON struct {
			VM [1]VM `json:"vm"`
		}
		var reqJSON ReqJSON
		reqJSON.VM[0].Name = "Test"
		reqJSON.VM[0].ID = "123456"
		bytes, _ := json.Marshal(reqJSON)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.ID("Test")
	assert.NoError(t, err)
	assert.Contains(t, id, "123456")
}

func TestOvirtControlVM(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		bytes, _ := json.Marshal(vm)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	var vm VM
	err := ovrt.VM(&vm, "123456")
	assert.NoError(t, err)
	assert.Contains(t, vm.Name, "Test")
}

func TestOvirtControlNICID(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type ReqJSON struct {
			NIC [1]NIC `json:"nic"`
		}
		var reqJSON ReqJSON
		reqJSON.NIC[0].Interface = "Test"
		reqJSON.NIC[0].ID = "654321"
		bytes, _ := json.Marshal(reqJSON)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.NICID("123456", "Test")
	assert.NoError(t, err)
	assert.Contains(t, id, "654321")
}

func TestOvirtControlNIC(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var nic NIC
		nic.Name = "Test"
		nic.ID = "654321"
		bytes, _ := json.Marshal(nic)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	var nic NIC
	err := ovrt.NIC(&nic, "123456", "654321")
	assert.NoError(t, err)
	assert.Contains(t, nic.Name, "Test")
}

func TestOvirtControlSnapshotID(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type ReqJSON struct {
			Snapshot [1]Snapshot `json:"snapshot"`
		}
		var reqJSON ReqJSON
		reqJSON.Snapshot[0].Description = "Test"
		reqJSON.Snapshot[0].ID = "654321"
		bytes, _ := json.Marshal(reqJSON)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.SnapshotID("123456", "Test")
	assert.NoError(t, err)
	assert.Contains(t, id, "654321")
}

func TestOvirtControlSnapshot(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var snapshot Snapshot
		snapshot.Description = "Test"
		snapshot.ID = "654321"
		bytes, _ := json.Marshal(snapshot)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	var snapshot Snapshot
	err := ovrt.Snapshot(&snapshot, "123456", "654321")
	assert.NoError(t, err)
	assert.Contains(t, snapshot.Description, "Test")
}

func TestOvirtControlStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		vm.Status = "up"
		bytes, _ := json.Marshal(vm)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	status, err := ovrt.Status("123456")
	assert.NoError(t, err)
	assert.Contains(t, status, "up")
}

func TestOvirtControlWaitForStatus(t *testing.T) {
	flag := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		if flag {
			vm.Status = "up"
		} else {
			vm.Status = "down"
		}
		bytes, _ := json.Marshal(vm)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
		flag = true
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.WaitForStatus("123456", []string{"up"}, 300)
	assert.NoError(t, err)
}

func TestOvirtControlSnapshotStatus(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var snapshot Snapshot
		snapshot.ID = "654321"
		snapshot.SnapshotStatus = "up"
		bytes, _ := json.Marshal(snapshot)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	status, err := ovrt.SnapshotStatus("123456", "654321")
	assert.NoError(t, err)
	assert.Contains(t, status, "up")
}

func TestOvirtControlWaitForSnapshotStatus(t *testing.T) {
	flag := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var snapshot Snapshot
		snapshot.ID = "654321"
		if flag {
			snapshot.SnapshotStatus = "up"
		} else {
			snapshot.SnapshotStatus = "down"
		}
		bytes, _ := json.Marshal(snapshot)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
		flag = true
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.WaitForSnapshotStatus("123456", "654321", "up", 300)
	assert.NoError(t, err)
}

func TestOvirtControlCreateFromTemplate(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		vm.Status = "down"
		bytes, _ := json.Marshal(vm)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			w.WriteHeader(http.StatusAccepted)
		}
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.CreateFromTemplate("Test", "Template", "Cluster")
	assert.NoError(t, err)
	assert.Contains(t, id, "123456")
}

func TestOvirtControlCreateFromSnapshot(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		vm.Status = "down"
		bytes, _ := json.Marshal(vm)
		if strings.Contains(r.URL.String(), "/snapshots") {
			type ReqJSON struct {
				Snapshot [1]Snapshot `json:"snapshot"`
			}
			var reqJSON ReqJSON
			reqJSON.Snapshot[0].Description = "Snapshot"
			reqJSON.Snapshot[0].ID = "654321"
			bytes, _ = json.Marshal(reqJSON)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			w.WriteHeader(http.StatusAccepted)
		}
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.CreateFromSnapshot("Test", "654321", "Snapshot", "Cluster")
	assert.NoError(t, err)
	assert.Contains(t, id, "123456")
}

func TestOvirtControlDelete(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		type ReqJSON struct {
			Job    Link   `json:"job"`
			Status string `json:"status"`
		}
		var reqJSON ReqJSON
		reqJSON.Status = "complete"
		bytes, _ := json.Marshal(reqJSON)
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.Delete("123456")
	assert.NoError(t, err)
}

func TestOvirtControlStart(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		vm.Status = "up"
		bytes, _ := json.Marshal(vm)
		if strings.Contains(r.URL.String(), "/start") {
			type ReqJSON struct {
				Async  string `json:"async"`
				Job    Link   `json:"job"`
				Status string `json:"status"`
				VM     VM     `json:"vm"`
			}
			var reqJSON ReqJSON
			reqJSON.Status = "complete"
			bytes, _ = json.Marshal(reqJSON)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.Start("123456")
	assert.NoError(t, err)
}

func TestOvirtControlShutdown(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var vm VM
		vm.Name = "Test"
		vm.ID = "123456"
		vm.Status = "down"
		bytes, _ := json.Marshal(vm)
		if strings.Contains(r.URL.String(), "/shutdown") {
			type ReqJSON struct {
				Async  string `json:"async"`
				Job    Link   `json:"job"`
				Status string `json:"status"`
				VM     VM     `json:"vm"`
			}
			var reqJSON ReqJSON
			reqJSON.Status = "complete"
			bytes, _ = json.Marshal(reqJSON)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.Shutdown("123456")
	assert.NoError(t, err)
}

func TestOvirtControlCreateSnapshot(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var snapshot Snapshot
		snapshot.ID = "654321"
		snapshot.SnapshotStatus = "ok"
		bytes, _ := json.Marshal(snapshot)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			w.WriteHeader(http.StatusAccepted)
		}
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	id, err := ovrt.CreateSnapshot("123456", "Test")
	assert.NoError(t, err)
	assert.Contains(t, id, "654321")
}

func TestOvirtControlRestoreFromSnapshot(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var snapshot Snapshot
		snapshot.ID = "654321"
		snapshot.SnapshotStatus = "up"
		bytes, _ := json.Marshal(snapshot)
		if strings.Contains(r.URL.String(), "/restore") {
			type ReqJSON struct {
				Async  string `json:"async"`
				Job    Link   `json:"job"`
				Status string `json:"status"`
				VM     VM     `json:"vm"`
			}
			var reqJSON ReqJSON
			reqJSON.Status = "complete"
			bytes, _ = json.Marshal(reqJSON)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(bytes)
	}))
	defer ts.Close()

	ovrt.Client = ovrt.HTTPClient("", 300)
	ovrt.URL = ts.URL

	err := ovrt.RestoreSnapshot("123456", "654321")
	assert.NoError(t, err)
}

//------------------------------------------------------------------------------
// Integration Tests
//------------------------------------------------------------------------------

// TODO: Due to the thin clone bug upstream, we don't test SnapshotBased

func TestOvirtControlTemplateBased(t *testing.T) {
	if helpers.SkipIntegrationTests(t, "curl", "--insecure", ovrt.URL+"/ovirt-engine/api") {
		return
	}

	var nicID = ""
	var snapshotID = ""
	var vmID = ""

	ovrt.Client = ovrt.HTTPClient(ovrtCAFile, 300)

	vmID, err := ovrt.CreateFromTemplate("IntegrationTest", "Template", "Cluster")
	assert.NoError(t, err)
	assert.NotContains(t, "", vmID)

	id, err := ovrt.ID("IntegrationTest")
	assert.NoError(t, err)
	assert.Contains(t, id, vmID)

	var vm VM
	err = ovrt.VM(&vm, "IntegrationTest")
	assert.NoError(t, err)
	assert.Contains(t, vm.ID, vmID)

	snapshotID, err = ovrt.CreateSnapshot(vmID, "Test")
	assert.NoError(t, err)
	assert.NotContains(t, "", snapshotID)

	id, err = ovrt.SnapshotID(vmID, "IntegrationTest")
	assert.NoError(t, err)
	assert.Contains(t, id, snapshotID)

	var snapshot Snapshot
	err = ovrt.Snapshot(&snapshot, vmID, snapshotID)
	assert.NoError(t, err)
	assert.Contains(t, snapshot.ID, snapshotID)

	err = ovrt.Start(vmID)
	assert.NoError(t, err)

	nicID, err = ovrt.NICID(vmID, "virtio")
	assert.NoError(t, err)
	assert.NotContains(t, "", nicID)

	var nic NIC
	err = ovrt.NIC(&nic, vmID, nicID)
	assert.NoError(t, err)
	assert.Contains(t, nic.ID, nicID)

	err = ovrt.Shutdown(vmID)
	assert.NoError(t, err)

	err = ovrt.RestoreSnapshot(vmID, snapshotID)
	assert.NoError(t, err)

	err = ovrt.Delete(vmID)
	assert.NoError(t, err)
}
