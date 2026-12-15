package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// fakeHetzner is a minimal in-memory Hetzner Cloud API.
type fakeHetzner struct {
	mu               sync.Mutex
	servers          map[int64]*hetznerServer
	volumes          []hetznerVolume
	nextID           int64
	gets             map[int64]int
	created          map[string]any
	createdLocations []string
	volPosted        int
}

func newFakeHetzner() *fakeHetzner {
	return &fakeHetzner{servers: map[int64]*hetznerServer{}, nextID: 100, gets: map[int64]int{}}
}

func (f *fakeHetzner) handler() http.Handler {
	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/v1/servers", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			list := serverListResponse{}
			for _, s := range f.servers {
				list.Servers = append(list.Servers, *s)
			}
			write(w, list)
		case http.MethodPost:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.created = body
			if loc, _ := body["location"].(string); loc != "" {
				f.createdLocations = append(f.createdLocations, loc)
			}
			id := f.nextID
			f.nextID++
			srv := &hetznerServer{ID: id, Name: body["name"].(string), Status: "initializing"}
			srv.PublicNet.IPv4.IP = "203.0.113.10"
			if id == 100 {
				srv.PublicNet.IPv4.IP = "203.0.113.10"
			} else {
				srv.PublicNet.IPv4.IP = fmt.Sprintf("203.0.113.%d", id-99)
			}
			f.servers[id] = srv
			write(w, map[string]any{"server": srv, "action": map[string]any{"id": 1, "status": "running"}})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/servers/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		rest := strings.TrimPrefix(r.URL.Path, "/v1/servers/")
		parts := strings.Split(rest, "/")
		var id int64
		fmt.Sscan(parts[0], &id)
		srv, ok := f.servers[id]
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"server not found"}}`))
			return
		}
		if len(parts) == 2 && parts[1] == "actions" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = body
			// The action name is in the URL for /actions/{action};
			// our client posts to /servers/{id}/actions/{verb} via
			// a single segment after the id — handled below.
			write(w, map[string]any{"action": map[string]any{"id": 2, "status": "success"}})
			return
		}
		switch r.Method {
		case http.MethodGet:
			f.gets[id]++
			if f.gets[id] >= 2 {
				srv.Status = "running"
			}
			write(w, map[string]any{"server": srv})
		case http.MethodDelete:
			delete(f.servers, id)
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux2 := http.NewServeMux()
	mux2.HandleFunc("/v1/server_types", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"server_types":[
			{"id":31,"name":"cx22","cores":2,"memory":4,"disk":40,"deprecated":false,"prices":[{"price_hourly":{"gross":"0.0056"}}]},
			{"id":32,"name":"cx32","cores":4,"memory":8,"disk":80,"deprecated":false,"prices":[{"price_hourly":{"gross":"0.0112"}}]}
		]}`))
	})
	mux2.HandleFunc("/v1/networks", func(w http.ResponseWriter, r *http.Request) {
		write(w, map[string]any{"networks": []map[string]any{{"id": 10, "name": "prod-net"}}})
	})
	mux2.HandleFunc("/v1/volumes", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			write(w, volumeListResponse{Volumes: f.volumes})
		case http.MethodPost:
			var body struct {
				Name   string `json:"name"`
				Size   int    `json:"size"`
				Server int64  `json:"server"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.volPosted++
			id := int64(500 + len(f.volumes))
			srvID := body.Server
			f.volumes = append(f.volumes, hetznerVolume{ID: id, Name: body.Name, Size: body.Size, Server: &srvID})
			write(w, map[string]any{"volume": f.volumes[len(f.volumes)-1]})
		}
	})
	mux2.HandleFunc("/v1/volumes/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
		}
	})
	// Combine: actions need the 3-segment route; wrap mux with a
	// handler that intercepts /actions/ before the generic one.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/actions/") {
			f.mu.Lock()
			defer f.mu.Unlock()
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/servers/"), "/")
			var id int64
			fmt.Sscan(parts[0], &id)
			if srv, ok := f.servers[id]; ok && len(parts) == 3 {
				switch parts[2] {
				case "poweron":
					srv.Status = "running"
				case "shutdown", "poweroff":
					srv.Status = "off"
				}
			}
			write(w, map[string]any{"action": map[string]any{"id": 3, "status": "success"}})
			return
		}
		// Static routes first, then the stateful mux.
		if strings.HasPrefix(r.URL.Path, "/v1/server_types") || strings.HasPrefix(r.URL.Path, "/v1/networks") || strings.HasPrefix(r.URL.Path, "/v1/volumes") {
			mux2.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func newTestClient(t *testing.T, fake *fakeHetzner) (*HetznerClient, *httptest.Server) {
	t.Helper()
	ts := httptest.NewServer(fake.handler())
	t.Cleanup(ts.Close)
	c := &HetznerClient{}
	if err := c.Init(model.PluginConfig{Conn: map[string]string{
		"apiToken": "test-token",
		"baseURL":  ts.URL,
	}}); err != nil {
		t.Fatal(err)
	}
	return c, ts
}

func TestHetznerCreateGetIPPowerDelete(t *testing.T) {
	fake := newFakeHetzner()
	c, _ := newTestClient(t, fake)

	create := model.CreateVMArgs{
		VMArgs:   model.VMArgs{ClusterName: "demo", Name: "demo-worker-01"},
		CPU:      2,
		RAM:      4096,
		Template: "ubuntu-24.04",
		Disks:    []model.Disk{{SizeGB: 40}, {SizeGB: 20}},
	}
	if err := c.CreateVM(create); err != nil {
		t.Fatal(err)
	}
	if fake.created["image"] != "ubuntu-24.04" {
		t.Fatalf("create body image = %v", fake.created["image"])
	}
	if fake.created["server_type"] != float64(31) && fmt.Sprint(fake.created["server_type"]) != "31" {
		t.Fatalf("create body server_type = %v, want cx22 id 31", fake.created["server_type"])
	}
	if fake.volPosted != 1 {
		t.Fatalf("volumes posted = %d, want 1 (second disk)", fake.volPosted)
	}

	ip, err := c.GetVMIP(create.VMArgs)
	if err != nil || ip != "203.0.113.10" {
		t.Fatalf("GetVMIP = %q, %v", ip, err)
	}
	state, err := c.GetVMPowerState(create.VMArgs)
	if err != nil || state != model.PowerStateOn {
		t.Fatalf("power = %q, %v", state, err)
	}

	if err := c.StopVM(create.VMArgs); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.GetVMPowerState(create.VMArgs); st != model.PowerStateOff {
		t.Fatalf("after stop power = %q, want off", st)
	}
	if err := c.StartVM(create.VMArgs); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.GetVMPowerState(create.VMArgs); st != model.PowerStateOn {
		t.Fatalf("after start power = %q, want on", st)
	}

	if err := c.DeleteVM(model.DeleteVMArgs{VMArgs: create.VMArgs}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetVMIP(create.VMArgs); err == nil {
		t.Fatal("GetVMIP after delete must fail")
	}
	// Idempotent delete.
	if err := c.DeleteVM(model.DeleteVMArgs{VMArgs: create.VMArgs}); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}

// Locations rotate round-robin across nodes by node number.
func TestHetznerMultiLocationRoundRobin(t *testing.T) {
	fake := newFakeHetzner()
	c, _ := newTestClient(t, fake)
	if c.additional == nil {
		c.additional = map[string]string{}
	}
	c.additional["locations"] = "fsn1, nbg1"

	names := []string{"demo-worker-01.k8s.local", "demo-worker-02.k8s.local", "demo-worker-03.k8s.local"}
	for _, name := range names {
		create := model.CreateVMArgs{
			VMArgs:   model.VMArgs{ClusterName: "demo", Name: name},
			CPU:      2,
			RAM:      4096,
			Template: "ubuntu-24.04",
		}
		if err := c.CreateVM(create); err != nil {
			t.Fatalf("CreateVM %s: %v", name, err)
		}
	}
	want := []string{"fsn1", "nbg1", "fsn1"}
	if len(fake.createdLocations) != len(want) {
		t.Fatalf("createdLocations = %v, want %v", fake.createdLocations, want)
	}
	for i := range want {
		if fake.createdLocations[i] != want[i] {
			t.Errorf("create %d location = %q, want %q", i, fake.createdLocations[i], want[i])
		}
	}
}
