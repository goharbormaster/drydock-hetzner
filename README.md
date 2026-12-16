# Hetzner Cloud Drydock

<a href="#contributors"><img src="https://img.shields.io/badge/all_contributors-0-orange.svg?style=flat-square" alt="All Contributors"></a>

Provisions Kubernetes nodes as Hetzner Cloud servers via the [Hetzner Cloud API](https://docs.hetzner.cloud/).

The deploy form's **template** is the server image (name like `ubuntu-24.04` or a numeric image ID). Servers are created with an auto-created public IPv4 primary IP (that address is what HarborMaster provisions against), labelled with their cluster name. Additional disks beyond the root disk become Hetzner volumes attached to the server.

## Installation via HarborMaster CLI

Install this drydock into HarborMaster from its GitHub release
(SHA-256-verified) with one command:

```bash
harbormaster drydock install goharbormaster/drydock-hetzner
# or by bare name via the plugin index (latest release):
harbormaster drydock install hetzner
```

Requires the `drydocks:manage` permission on the HarborMaster server.
Afterwards the plugin appears in the Drydocks view with its connection
settings. Building from source is covered below.

## Prerequisites

1. A Hetzner Cloud project with an **API token** (read/write) — Project → Security → API tokens.
2. (Optional) A private network in the project if nodes should also attach to one; the network must already exist (name or ID in the additional/per-node fields).
3. Images: stock distro images (`ubuntu-24.04`, `debian-12`, …) work; the guest must have SSH access as the configured provision user (cloud-init creates the default user on Hetzner images).

## Connection fields

| Field | Required | Description |
|---|---|---|
| `apiToken` | yes | Hetzner Cloud API token (read/write) |
| `baseURL` | no | API base URL (default `https://api.hetzner.cloud/v1`); primarily for tests/self-hosted gateways |

## Additional fields

| Field | Description |
|---|---|
| `serverType` | Server type name/ID (e.g. `cx32`). Empty = automatically pick the cheapest non-deprecated type fitting the requested CPU/RAM |
| `image` | Fallback image when the deploy form sets no template |
| `locations` (list field) | Hetzner default placement | Location codes (`fsn1`, `nbg1`, `hel1`, …), one per row — servers are distributed **round-robin** across them by node number |
| `network` | Private network name/ID to attach (optional) |
| `maxConcurrentVMOperations` | Host-level cap on parallel VM operations (default `1`) |

Per-node field: `network` (private network name/ID for that node's first interface; overrides the deployment-wide network). When a network is attached and the node has a desired IP, that IP is requested from the private network.

## Plugin settings (Settings → Drydocks)

`operationTimeoutSeconds` (300), `ipLookupTimeoutSeconds` (120), `ipPollIntervalSeconds` (3).

## Behavior & limitations

- **CreateVM** finds an existing server by exact name first (`force=false` resumes it and powers on; `force` deletes and recreates), otherwise creates, waits for `running`, creates volumes for extra disks, done.
- **GetVMIP** returns the public IPv4 primary IP (falling back to the first private-network IP), polling until one appears.
- **Root disk size is fixed by the server type** — requesting a larger first disk logs a warning and keeps the type's disk. Choose a fitting `serverType` if root size matters.
- **VIP:** the control-plane VIP is handled by kube-vip inside the cluster (as with other drydocks); floating-IP assignment is not managed by this plugin.
- **DeleteVM** deletes the server and the volumes attached to it.
- Server names must be unique in the project: two HarborMaster clusters using the same node names in one Hetzner project will collide (hostname rules forbid the cluster-ID suffix in node names). Use separate projects per cluster, or accept the collision error.

## Build & install

Built by `cmd/tools/buildplugins` into `plugins/drydocks/<os>/<arch>/hetzner.hdp` (+ this README as `hetzner.md`) like every in-tree plugin, or upload the binary in the Drydocks view / `harbormaster drydock install`.


## Contributors

<!-- ALL-CONTRIBUTORS-LIST:START - Do not remove or modify this section -->
<!-- prettier-ignore-start -->
<!-- markdownlint-disable -->
<!-- markdownlint-restore -->
<!-- prettier-ignore-end -->

<!-- ALL-CONTRIBUTORS-LIST:END -->

This project follows the [all-contributors](https://github.com/all-contributors/all-contributors) specification. Contributions of any kind welcome!
