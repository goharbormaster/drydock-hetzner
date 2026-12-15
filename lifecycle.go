package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

var errServerNotFound = errors.New("server not found")

type hetznerServer struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"` // initializing|running|off
	Image  *struct {
		Name string `json:"name"`
	} `json:"image"`
	ServerType struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Cores  int    `json:"cores"`
		Memory int    `json:"memory"` // GB
		Disk   int    `json:"disk"`   // GB
	} `json:"server_type"`
	PublicNet struct {
		IPv4 struct {
			IP string `json:"ip"`
		} `json:"ipv4"`
	} `json:"public_net"`
	PrivateNetworks []struct {
		Network int64  `json:"network"`
		IP      string `json:"ip"`
	} `json:"private_networks"`
}

type serverListResponse struct {
	Servers []hetznerServer `json:"servers"`
}

type hetznerServerType struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Cores      int    `json:"cores"`
	Memory     int    `json:"memory"` // GB
	Disk       int    `json:"disk"`   // GB
	Deprecated bool   `json:"deprecated"`
	Prices     []struct {
		PriceHourly struct {
			Gross string `json:"gross"`
		} `json:"price_hourly"`
	} `json:"prices"`
}

type serverTypeListResponse struct {
	ServerTypes []hetznerServerType `json:"server_types"`
}

type hetznerVolume struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Size   int    `json:"size"`
	Status string `json:"status"`
	Server *int64 `json:"server"`
}

type volumeListResponse struct {
	Volumes []hetznerVolume `json:"volumes"`
}

func (c *HetznerClient) findServerByName(ctx context.Context, name string) (*hetznerServer, error) {
	var resp serverListResponse
	if err := c.doJSON(ctx, httpGet, "/servers", nil, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Servers {
		if resp.Servers[i].Name == name {
			return &resp.Servers[i], nil
		}
	}
	return nil, errServerNotFound
}

func (c *HetznerClient) getServer(ctx context.Context, id int64) (*hetznerServer, error) {
	var resp struct {
		Server hetznerServer `json:"server"`
	}
	if err := c.doJSON(ctx, httpGet, fmt.Sprintf("/servers/%d", id), nil, &resp); err != nil {
		return nil, err
	}
	return &resp.Server, nil
}

const httpGet = "GET"

// resolveServerType picks the server type for a VM: explicit
// additional.serverType (name or id) wins; otherwise the cheapest
// non-deprecated type whose cores/memory fit the request.
func (c *HetznerClient) resolveServerType(ctx context.Context, cpu, ramMB int) (any, error) {
	typeID := strings.TrimSpace(c.additional["serverType"])
	var resp serverTypeListResponse
	if err := c.doJSON(ctx, httpGet, "/server_types", nil, &resp); err != nil {
		return nil, err
	}
	if typeID != "" {
		for _, st := range resp.ServerTypes {
			if st.Name == typeID || strconv.FormatInt(st.ID, 10) == typeID {
				return jsonRaw(st.ID), nil
			}
		}
		return nil, fmt.Errorf("server type %q not found in this account", typeID)
	}
	needGB := float64(ramMB) / 1024.0
	type priced struct {
		st    hetznerServerType
		price float64
	}
	var candidates []priced
	for _, st := range resp.ServerTypes {
		if st.Deprecated || st.Cores < cpu || float64(st.Memory) < needGB {
			continue
		}
		price := 1e18
		if len(st.Prices) > 0 {
			if v, err := strconv.ParseFloat(st.Prices[0].PriceHourly.Gross, 64); err == nil {
				price = v
			}
		}
		candidates = append(candidates, priced{st: st, price: price})
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no Hetzner server type fits %d CPU / %d MiB RAM; set the serverType additional field explicitly", cpu, ramMB)
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].price < candidates[j].price })
	return jsonRaw(candidates[0].st.ID), nil
}

// jsonRaw marshals a ready-made JSON value (server type ids may be
// numeric or names); kept tiny to avoid a second marshal pass.
type jsonRaw int64

func (j jsonRaw) MarshalJSON() ([]byte, error) { return []byte(strconv.FormatInt(int64(j), 10)), nil }

// resolveNetworkID maps a network name/ID (additional or per-node)
// to its numeric ID; empty input stays empty.
func (c *HetznerClient) resolveNetworkID(ctx context.Context, ref string) (int64, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, nil
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		return id, nil
	}
	var resp struct {
		Networks []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"networks"`
	}
	if err := c.doJSON(ctx, httpGet, "/networks", nil, &resp); err != nil {
		return 0, err
	}
	for _, n := range resp.Networks {
		if n.Name == ref {
			return n.ID, nil
		}
	}
	return 0, fmt.Errorf("private network %q not found", ref)
}

func (c *HetznerClient) serverAction(ctx context.Context, id int64, action string) error {
	return c.doJSON(ctx, "POST", fmt.Sprintf("/servers/%d/actions/%s", id, action), map[string]any{}, nil)
}

func (c *HetznerClient) waitServerRunning(ctx context.Context, id int64) (*hetznerServer, error) {
	interval := c.serverPollInterval
	if interval <= 0 {
		interval = defaultServerPollInterval
	}
	for {
		srv, err := c.getServer(ctx, id)
		if err != nil {
			return nil, err
		}
		if srv.Status == "running" {
			return srv, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (c *HetznerClient) ensureVolumes(ctx context.Context, srv *hetznerServer, disks []model.Disk) error {
	// Disk 0 is the server-type root disk (fixed size — cannot be
	// resized on Hetzner); further disks become volumes.
	for i, disk := range disks {
		if i == 0 {
			if disk.SizeGB > srv.ServerType.Disk && srv.ServerType.Disk > 0 {
				slog.Warn("root disk request exceeds server type disk; keeping server-type size",
					"server", srv.Name, "requestedGB", disk.SizeGB, "serverTypeGB", srv.ServerType.Disk)
			}
			continue
		}
		volName := fmt.Sprintf("%s-data-%d", srv.Name, i)
		var list volumeListResponse
		if err := c.doJSON(ctx, httpGet, "/volumes", nil, &list); err != nil {
			return err
		}
		exists := false
		for _, v := range list.Volumes {
			if v.Name == volName {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		body := map[string]any{
			"name":      volName,
			"size":      disk.SizeGB,
			"server":    srv.ID,
			"automount": true,
		}
		if err := c.doJSON(ctx, "POST", "/volumes", body, nil); err != nil {
			return fmt.Errorf("create volume %q: %w", volName, err)
		}
		slog.Info("created volume", "server", srv.Name, "volume", volName, "sizeGB", disk.SizeGB)
	}
	return nil
}

// splitCommaList parses a comma-separated additional-field value:
// trims entries, drops empties, de-duplicates preserving order.
func splitCommaList(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		v := strings.TrimSpace(part)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// nodeIndexFromName extracts the 0-based node index from a generated
// node name (`...-03.k8s.local` → 2). Unparseable names yield 0.
func nodeIndexFromName(name string) int {
	base := name
	if i := strings.Index(base, "."); i >= 0 {
		base = base[:i]
	}
	parts := strings.Split(base, "-")
	n, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || n < 1 {
		return 0
	}
	return n - 1
}

// locationForVM picks the Hetzner location for a new server:
// round-robin across the `locations` stringlist by node number,
// falling back to the legacy single `location`.
func (c *HetznerClient) locationForVM(vmName string) string {
	if list := splitCommaList(c.additional["locations"]); len(list) > 0 {
		return list[nodeIndexFromName(vmName)%len(list)]
	}
	return ""
}

func (c *HetznerClient) CreateVM(cfg model.CreateVMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()

	existing, err := c.findServerByName(ctx, cfg.Name)
	if err != nil && !errors.Is(err, errServerNotFound) {
		return fmt.Errorf("looking up server %q: %w", cfg.Name, err)
	}
	if existing != nil {
		if !cfg.Force {
			slog.Info("server already exists and force=false, resuming it", "cluster", cfg.ClusterName, "name", cfg.Name, "id", existing.ID)
			if existing.Status != "running" {
				if err := c.serverAction(ctx, existing.ID, "poweron"); err != nil {
					return fmt.Errorf("powering on existing server %q: %w", cfg.Name, err)
				}
			}
			return c.ensureVolumes(ctx, existing, cfg.Disks)
		}
		if err := c.deleteServerAndVolumes(ctx, existing); err != nil {
			return err
		}
	}

	image := strings.TrimSpace(cfg.Template)
	if image == "" {
		image = strings.TrimSpace(c.additional["image"])
	}
	if image == "" {
		return fmt.Errorf("no image given: set the deploy template or the image additional field")
	}
	serverType, err := c.resolveServerType(ctx, cfg.CPU, cfg.RAM)
	if err != nil {
		return err
	}

	body := map[string]any{
		"name":        cfg.Name,
		"server_type": serverType,
		"image":       image,
		"labels":      map[string]string{"harbormaster.io/cluster": cfg.ClusterName},
	}
	if loc := c.locationForVM(cfg.Name); loc != "" {
		body["location"] = loc
	}
	networkRef := strings.TrimSpace(c.additional["network"])
	var desiredIP string
	if len(cfg.Networks) > 0 {
		if v := strings.TrimSpace(cfg.Networks[0].NetworkConfig["network"]); v != "" {
			networkRef = v
		}
		desiredIP = strings.TrimSpace(cfg.Networks[0].IP)
	}
	if networkRef != "" {
		networkID, err := c.resolveNetworkID(ctx, networkRef)
		if err != nil {
			return err
		}
		entry := map[string]any{"network": networkID}
		if desiredIP != "" {
			entry["ip"] = desiredIP
		}
		body["networks"] = []map[string]any{entry}
	}

	var created struct {
		Server hetznerServer `json:"server"`
	}
	slog.Info("creating Hetzner server", "cluster", cfg.ClusterName, "name", cfg.Name, "image", image)
	if err := c.doJSON(ctx, "POST", "/servers", body, &created); err != nil {
		return fmt.Errorf("create server %q: %w", cfg.Name, err)
	}
	srv, err := c.waitServerRunning(ctx, created.Server.ID)
	if err != nil {
		return fmt.Errorf("waiting for server %q to run: %w", cfg.Name, err)
	}
	slog.Info("server created", "cluster", cfg.ClusterName, "name", cfg.Name, "id", srv.ID, "status", srv.Status)
	return c.ensureVolumes(ctx, srv, cfg.Disks)
}

func (c *HetznerClient) deleteServerAndVolumes(ctx context.Context, srv *hetznerServer) error {
	var vols volumeListResponse
	if err := c.doJSON(ctx, httpGet, "/volumes", nil, &vols); err == nil {
		for _, v := range vols.Volumes {
			if v.Server != nil && *v.Server == srv.ID {
				_ = c.doJSON(ctx, "DELETE", fmt.Sprintf("/volumes/%d", v.ID), nil, nil)
			}
		}
	}
	return c.doJSON(ctx, "DELETE", fmt.Sprintf("/servers/%d", srv.ID), nil, nil)
}

func (c *HetznerClient) DeleteVM(cfg model.DeleteVMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	srv, err := c.findServerByName(ctx, cfg.Name)
	if err != nil {
		if errors.Is(err, errServerNotFound) {
			slog.Debug("server not found, skipping deletion", "cluster", cfg.ClusterName, "name", cfg.Name)
			return nil
		}
		return fmt.Errorf("looking up server %q: %w", cfg.Name, err)
	}
	if err := c.deleteServerAndVolumes(ctx, srv); err != nil {
		return fmt.Errorf("deleting server %q: %w", cfg.Name, err)
	}
	slog.Info("deleted server", "cluster", cfg.ClusterName, "name", cfg.Name, "id", srv.ID)
	return nil
}

func (c *HetznerClient) GetVMIP(cfg model.VMArgs) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.ipTimeout())
	defer cancel()
	for {
		srv, err := c.findServerByName(ctx, cfg.Name)
		if err != nil {
			return "", err
		}
		if ip := srv.PublicNet.IPv4.IP; ip != "" {
			return ip, nil
		}
		if len(srv.PrivateNetworks) > 0 && srv.PrivateNetworks[0].IP != "" {
			return srv.PrivateNetworks[0].IP, nil
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("timed out waiting for an IP for server %q", cfg.Name)
		case <-time.After(c.pollInterval()):
		}
	}
}

func (c *HetznerClient) StartVM(cfg model.VMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	srv, err := c.findServerByName(ctx, cfg.Name)
	if err != nil {
		return err
	}
	if srv.Status == "running" {
		return nil
	}
	return c.serverAction(ctx, srv.ID, "poweron")
}

func (c *HetznerClient) StopVM(cfg model.VMArgs) error {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	srv, err := c.findServerByName(ctx, cfg.Name)
	if err != nil {
		return err
	}
	if srv.Status == "off" {
		return nil
	}
	if err := c.serverAction(ctx, srv.ID, "shutdown"); err != nil {
		slog.Warn("graceful shutdown failed, falling back to poweroff", "server", cfg.Name, "error", err)
		return c.serverAction(ctx, srv.ID, "poweroff")
	}
	return nil
}

func (c *HetznerClient) GetVMPowerState(cfg model.VMArgs) (model.PowerState, error) {
	ctx, cancel := context.WithTimeout(context.Background(), c.opTimeout())
	defer cancel()
	srv, err := c.findServerByName(ctx, cfg.Name)
	if err != nil {
		return model.PowerStateUnknown, err
	}
	switch srv.Status {
	case "running":
		return model.PowerStateOn, nil
	case "off", "initializing":
		return model.PowerStateOff, nil
	default:
		return model.PowerStateUnknown, nil
	}
}
