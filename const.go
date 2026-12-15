package main

import (
	"time"

	model "github.com/goharbormaster/harbormaster/pkg/plugins"
)

// Fallback defaults for the operator-editable plugin settings below
// (Settings → Drydocks). Values come from PluginConfig.Settings at
// Init; these constants apply when a setting is unset or invalid.
const (
	defaultAPIBaseURL         = "https://api.hetzner.cloud/v1"
	defaultOperationTimeout   = 5 * time.Minute
	defaultIPLookupTimeout    = 2 * time.Minute
	defaultIPPollInterval     = 3 * time.Second
	defaultServerPollInterval = 5 * time.Second
)

var ConnectionSchema = []model.ConnFieldSchema{
	{
		Key:         "apiToken",
		Hint:        "Hetzner Cloud API token (read/write) for the project holding the servers.",
		Label:       "API token",
		Labels:      map[string]string{"en": "API token"},
		Type:        "password",
		Placeholder: "Hetzner Cloud API token (read/write)",
		Required:    true,
	},
	{
		Key:         "baseURL",
		Hint:        "Hetzner Cloud API base URL (leave the default unless you use a proxy or a mock).",
		Label:       "API base URL",
		Labels:      map[string]string{"en": "API base URL"},
		Type:        "text",
		Placeholder: defaultAPIBaseURL,
		Default:     defaultAPIBaseURL,
	},
}

// SettingsSchema declares plugin settings editable in
// Settings → Drydocks (delivered via PluginConfig.Settings at Init).
var SettingsSchema = []model.SettingsFieldSchema{
	{
		Key:          "operationTimeoutSeconds",
		Hint:         "Per-operation API timeout in seconds (create/start/stop/delete and status polling). Raise it on slow networks.",
		Label:        "Operation timeout (seconds)",
		Labels:       map[string]string{"en": "Operation timeout (seconds)"},
		Type:         "number",
		Placeholder:  "300",
		Default:      "300",
		Description:  "Per-operation Hetzner API timeout (create/delete/power, server status polling).",
		Descriptions: map[string]string{"en": "Per-operation Hetzner API timeout (create/delete/power, server status polling)."},
	},
	{
		Key:          "ipLookupTimeoutSeconds",
		Hint:         "How long to wait for the VM IP address to appear after boot, in seconds.",
		Label:        "IP lookup timeout (seconds)",
		Labels:       map[string]string{"en": "IP lookup timeout (seconds)"},
		Type:         "number",
		Placeholder:  "120",
		Default:      "120",
		Description:  "Overall budget for GetVMIP while waiting for the server's public IPv4.",
		Descriptions: map[string]string{"en": "Overall budget for GetVMIP while waiting for the server's public IPv4."},
	},
	{
		Key:          "ipPollIntervalSeconds",
		Hint:         "Delay between IP address polls while waiting for the VM to report an address, in seconds.",
		Label:        "IP poll interval (seconds)",
		Labels:       map[string]string{"en": "IP poll interval (seconds)"},
		Type:         "number",
		Placeholder:  "3",
		Default:      "3",
		Description:  "Delay between server polls during IP lookup.",
		Descriptions: map[string]string{"en": "Delay between server polls during IP lookup."},
	},
}

// AdditionalSchema declares deployment-wide additional fields.
var AdditionalSchema = []model.AdditionalFieldSchema{
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "serverType",
			Hint:        "Pin servers to this type (empty = smallest fitting the pool CPU/RAM).",
			Label:       "Server type",
			Labels:      map[string]string{"en": "Server type"},
			Type:        "text",
			Placeholder: "auto (cheapest fitting CPU/RAM), or e.g. cx32 / 31",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "image",
			Hint:        "System image name or ID (e.g. ubuntu-24.04) used when the deploy template is empty.",
			Label:       "Fallback image",
			Labels:      map[string]string{"en": "Fallback image"},
			Type:        "text",
			Placeholder: "ubuntu-24.04 (used when the deploy form sets no template)",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "locations",
			Hint:        "Hetzner locations, one per row \u2014 servers rotate round-robin across them by node number.",
			Label:       "Locations",
			Labels:      map[string]string{"en": "Locations"},
			Type:        "stringlist",
			Placeholder: "Location, e.g. fsn1 — click Add for more (nodes round-robin across them)",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "network",
			Hint:        "Hetzner private network (name or ID) to attach servers to (create it beforehand); a per-node value overrides the deployment-wide one.",
			Label:       "Private network",
			Labels:      map[string]string{"en": "Private network"},
			Type:        "text",
			Placeholder: "Existing private network name or ID (optional)",
		},
	},
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "maxConcurrentVMOperations",
			Hint:        "How many VM operations this drydock may run in parallel (1 = sequential, safest on small hosts).",
			Label:       "Max concurrent VM operations",
			Labels:      map[string]string{"en": "Max concurrent VM operations"},
			Type:        "number",
			Placeholder: "1",
			Default:     "1",
		},
	},
}

// PerNodeSchema declares per-network fields: the private network a
// node's first interface attaches to (name or ID; overrides the
// deployment-wide network).
var PerNodeSchema = []model.PerNodeFieldSchema{
	{
		ConnFieldSchema: model.ConnFieldSchema{
			Key:         "network",
			Hint:        "Hetzner private network (name or ID) to attach servers to (create it beforehand); a per-node value overrides the deployment-wide one.",
			Label:       "Private network",
			Labels:      map[string]string{"en": "Private network"},
			Type:        "text",
			Placeholder: "Existing private network name or ID (optional)",
		},
		Target: model.PerNodeTargetNetwork,
	},
}
