<p align="center">
  <img src="frontend/public/logo-256.png" width="88" height="88" alt="daeX Logo" />
</p>

<h1 align="center">daeX</h1>

<p align="center">
  <b><code>dae</code> is fast. Hand-editing <code>config.dae</code> over SSH at midnight—and losing your Claude account to a dirty exit IP—isn't.</b>
</p>

<p align="center">
  A single-binary Web console that turns <code>dae</code> into a plug-and-play transparent gateway.<br />
  Zero runtime dependencies, ~5 MB startup RAM, runs from 256MB travel routers to N100 mini-PCs—with built-in <b>MosDNS v5 Management</b>, <b>IP Purity checks</b>, <b>Claude Anti-Ban Kill-Switch</b>, <b>30s auto-rollback</b>, and <b>per-MAC device routing</b>.
</p>

<p align="center">
  <a href="README_EN.md"><b>English</b></a> · <a href="README.md"><b>简体中文</b></a> · <a href="#quick-install"><b>One-Line Install</b></a> · <a href="#screenshots"><b>Screenshots</b></a> · <a href="https://github.com/flamegrain/daex/releases/latest"><b>Releases</b></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Version-v2.5.0-006fff.svg" alt="Version" />
  <img src="https://img.shields.io/badge/Startup%20RAM-~5MB-2ec27e.svg" alt="RAM" />
  <img src="https://img.shields.io/badge/Stack-Go%20%7C%20Vue3-blue.svg" alt="Stack" />
  <img src="https://img.shields.io/badge/Core-Linux%20eBPF-orange.svg" alt="Kernel" />
  <img src="https://img.shields.io/badge/i18n-6%20Languages-6f42c1.svg" alt="Locales" />
  <img src="https://img.shields.io/badge/License-MIT-green.svg" alt="License" />
</p>

```bash
# Linux / Armbian / OpenWrt — launches a 5-step interactive installer (can install dae core & MosDNS too)
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

<p align="center">
  <img src="docs/screenshots/en/dashboard.png" width="100%" alt="daeX Real-Time Dashboard" />
</p>

---

## Why daeX?

[dae](https://github.com/daeuniverse/dae) runs transparent proxying directly in the Linux kernel via eBPF without TUN overhead. Running it daily as a home or office gateway, however, runs into a few practical headaches:

| Real-World Pain | What daeX Does |
| :--- | :--- |
| **One typo in `config.dae` locks you out** | Visual editor + line-by-line diff + `dae validate` pre-check, plus a **30-second Safe Apply** countdown that rolls back automatically if you lose access. |
| **DNS pollution, ad spam & DNS loops when pairing MosDNS with `dae`** | Full visual **MosDNS v5 Manager**: supports `dae_upstream` (auto-links `config.dae` upstream with `pname(mosdns) && l4proto(udp) && dport(53) -> must_direct` anti-loop guard) and `dae_frontend` local cache frontend; ships with 8 rule lists, 215k+ adblock & GeoData auto-updates, Prometheus + Top-10 live stats, and automatic rollback on bad YAML. |
| **Claude / OpenAI accounts get flagged out of nowhere** | Catches split OAuth refreshes (`platform.claude.com`), silent node switching, and blacklisted datacenter IPs. One click pins `fixed(0)`, blocks QUIC/UDP 443, forces remote encrypted DNS, and trips a Fail-Closed Kill-Switch on redlines. |
| **Everyone on the LAN wants different routing** | Assign rules per hardware MAC (clean AI group for work laptops, direct for TVs, 30-min temp bypass for guests) and flip into **Simple Mode** when non-technical users open it on their phone. |
| **256MB travel routers & hotel Wi-Fi** | Works on both `systemd` and OpenWrt `procd`. Auto-enables low-memory mode + **1.5 MB Lite GeoData** under 384MB RAM, handles hotel captive portals with a 3-min bypass, and locks plaintext nodes behind a cold-start **PIN Vault** + encrypted WebDAV sync. |
| **Migrating from Clash / sing-box takes forever** | Paste or drop Clash / Mihomo / sing-box / V2Ray / Surge / Quantumult X / Base64 configs to convert straight into a validated `.dae` profile with your active NICs preserved. |

---

## Screenshots

### MosDNS v5 Smart DNS & Deep `dae` Integration (`#/mosdns`, New in v2.5.0)
Skip hand-writing hundreds of lines of YAML or fighting DNS loops between MosDNS and `dae`. `daeX` ships a complete visual **MosDNS v5 control plane** (dual `systemd` + OpenWrt `procd` support):
- **3 `dae` Integration Modes + 6-Point One-Click Verification**: Choose **As `dae` DNS Upstream** (auto-updates `config.dae` and injects a UDP/53 anti-loop guard), **Local Cache Frontend -> `dae` Transparent Split**, or **Standalone**. Verify service health, `dae` linkage, domestic/foreign resolution, 0 ms lazy cache hits, and Prometheus metrics in one click.
- **Full Preset Controls & Auto-Rollback**: Configure basic/advanced options (lazy cache persistence, TTL clamping, Type 65/AAAA/DoH canary blocking, Apple CN optimization, Cloudflare preferred IPs, and HTTP API on `127.0.0.1:8338`) or edit custom YAML directly—with automatic rollback if MosDNS fails startup validation.
- **Live Stats Dashboard, 8 Rule Lists & Scheduled GeoData**: Track live QPS, block rate, cache hit rate, and latency sparklines, Top-10 queried/blocked/client leaderboards, and filterable live query logs; edit Whitelist, Blocklist, Greylist, DDNS, Hosts, Redirect, PTR Blocklist, and Streaming rules online; schedule automatic GeoIP, GeoSite, and 215k+ adblock database updates.

<p align="center">
  <img src="docs/screenshots/en/mosdns-settings.png" width="100%" alt="MosDNS v5 Settings & 6-Point dae Integration Report" />
</p>
<p align="center">
  <img src="docs/screenshots/en/mosdns-stats.png" width="100%" alt="MosDNS Live Statistics, Top-10 Leaderboards & Query Logs" />
</p>
<p align="center">
  <img src="docs/screenshots/en/mosdns-rules.png" width="100%" alt="MosDNS 8 Custom Rule Lists Editor" />
</p>
<p align="center">
  <img src="docs/screenshots/en/mosdns-geodata.png" width="100%" alt="MosDNS GeoIP, GeoSite & Adblock Auto-Updater" />
</p>

### IP Purity & Claude Anti-Ban Guard (`#/guard`)
Scores your current egress or any public IP from 0 to 100 (Native vs Broadcast RIR check, 6 public DNSBL lists, BGP RPKI, plus optional BYOK keys for AbuseIPDB / IPInfo / IPQualityScore). Runs a 6-point audit tailored for Claude / Claude Code and lets you apply every fix in one click.

<p align="center">
  <img src="docs/screenshots/en/guard-ai-risk.png" width="100%" alt="Claude AI Risk Audit & Hardening" />
</p>
<p align="center">
  <img src="docs/screenshots/en/guard-purity.png" width="100%" alt="IP Purity Score & DNSBL Check" />
</p>

### Scheduled Patrol, Fail-Closed Kill-Switch & 30-Day Node SLA
Checks exit IP/region drift every 5–60 minutes. On redline triggers, alerts via Telegram / Feishu / Bark / Webhook and trips a **Fail-Closed Kill-Switch** that blocks protected devices + AI domains and kills live `conntrack` sessions—with lossless one-click restore. Tracks 30 days of exit IP history and node SLA with CSV export.

<p align="center">
  <img src="docs/screenshots/en/guard-patrol.png" width="100%" alt="Scheduled Patrol & Strict Kill-Switch" />
</p>
<p align="center">
  <img src="docs/screenshots/en/guard-history.png" width="100%" alt="30-Day Egress History & Node SLA" />
</p>

### Per-Device MAC Routing & Guided Global Tuning
No need to hand-write `mac('...')` rules. See live per-device traffic, active connections, and recent domains, switch policies from a dropdown, or kill stale sessions immediately. Global tuning and DNS anti-pollution come with 3 scene presets, plain-English explanations, and live syntax checks.

<p align="center">
  <img src="docs/screenshots/en/devices.png" width="100%" alt="LAN Device Management" />
</p>
<p align="center">
  <img src="docs/screenshots/en/advanced-modal.png" width="100%" alt="Guided Global Advanced Tuning" />
</p>

<details>
<summary><b>Show 9 more screens (Node Benchmark, Quick Setup, Profiles, Routing, Nodes, Logs, Service, Updates, Settings)</b></summary>

#### Multi-Sample Node Benchmark & Deep Landing Probe
<p align="center">
  <img src="docs/screenshots/en/guard-benchmark.png" width="100%" alt="Node Benchmark" />
</p>

#### 4-Step Quick Setup Wizard
<p align="center">
  <img src="docs/screenshots/en/quick-setup.png" width="100%" alt="Quick Setup" />
</p>

#### Profile Management & Validation
<p align="center">
  <img src="docs/screenshots/en/config.png" width="100%" alt="Profiles" />
</p>

#### Visual Routing Rules & Presets
<p align="center">
  <img src="docs/screenshots/en/routing.png" width="100%" alt="Routing Rules" />
</p>

#### Nodes, Subscriptions & Policy Groups
<p align="center">
  <img src="docs/screenshots/en/nodes.png" width="100%" alt="Nodes and Groups" />
</p>

#### Live Logs & Conntrack Audit
<p align="center">
  <img src="docs/screenshots/en/logs.png" width="100%" alt="Logs and Connections" />
</p>

#### Service Management & System Doctor
<p align="center">
  <img src="docs/screenshots/en/service.png" width="100%" alt="Service & Doctor" />
</p>

#### System Updates & GeoData Profile (Lite / Full)
<p align="center">
  <img src="docs/screenshots/en/update.png" width="100%" alt="System Update" />
</p>

#### Settings, PIN Vault & Backups
<p align="center">
  <img src="docs/screenshots/en/settings.png" width="100%" alt="Settings" />
</p>

</details>

---

## What's Inside

### Setup, Migration & Daily Use
- **5-Step CLI Wizard + 4-Step Web Wizard**: Detects NICs, CPU arch, RAM, and init system (`systemd` / `procd`), with one-click Emergency Direct recovery if 0 nodes are reachable on boot.
- **Universal Config Converter**: Import Clash / Mihomo YAML, sing-box JSON, V2Ray / Xray JSON, Surge / Shadowrocket / Loon, Quantumult X, Base64 subscriptions, or raw node URIs straight into `.dae` (and export back out).
- **Rule / Global / Direct Mode Switch**: Flip runtime modes from the header bar; switching back to Rule mode restores your exact original ruleset.
- **Simple / Pro View Toggle**: Clean 4-card overview for everyday use, full power-user UI one click away, plus installable mobile PWA support.

### MosDNS v5 Smart DNS & `dae` Integration (New in v2.5.0)
- **One-Click Install & Dual-Runtime Lifecycle**: Install official MosDNS v5 (`amd64` / `arm64` / `armv7`) directly from `install.sh` (`--install-mosdns`) or inside the WebUI, managed natively via `systemd` or OpenWrt `procd`.
- **Loop-Free `dae` Linkage**: Switch between `dae_upstream` (auto-synced `config.dae` + UDP/53 anti-loop guard), `dae_frontend` (local cache/adblock frontend passing misses to `dae`), and `standalone`, with a built-in 6-point integration verifier.
- **Preset + Custom YAML & 8 Custom Rule Lists**: Dynamic domestic/remote DoH/DoT/UDP upstreams, lazy cache persistence, Apple CN optimization, Cloudflare preferred IPs, Type 65/AAAA/DoH canary blocking, plus online editors for Whitelist, Blocklist, Greylist, DDNS, Hosts, Redirect, PTR Blocklist, and Streaming lists.
- **Prometheus Telemetry & Real-Time Query Audit**: Scrapes `/metrics` and tails `query_summary` logs for live QPS/block/cache/latency sparklines, Top-10 leaderboards, searchable query logs, one-click live cache flush, and automatic log size rotation.
- **Scheduled GeoIP / GeoSite / Adblock Updates**: Daily/weekly automated updates for `geoip_cn.txt`, `geosite_cn.txt`, `geosite_geolocation-!cn.txt`, `geosite_apple_cn.txt`, and `geosite_category-ads-all.txt` with optional GitHub proxy mirrors.

### Egress Guard & Node Ranking
- **IP Purity Engine**: Cross-checks multi-source GeoIP, RIR/RDAP Native vs Broadcast status, 6 DNSBL blacklists, and BGP RPKI, with optional BYOK AbuseIPDB / IPInfo / IPQualityScore keys stored locally (`0600`).
- **Claude / AI Risk Audit & Hardening**: Checks region redlines, full-domain consistency (including `platform.claude.com`), group pinning (`fixed`), Anthropic UDP/443 QUIC blocking, and DNS/IPv6/WebRTC leaks, then fixes them atomically.
- **Real Landing-IP Probe & Top-3 Clean Group**: Probes actual exit IPs through HTTP / SOCKS5 / chained hops alongside 3/5-sample jitter & packet-loss scoring, then builds a `fixed(0)` Top-3 Clean AI group in one click.
- **Patrol, Kill-Switch & 30-Day Archive**: Background monitoring with Telegram / Feishu / Bark / Webhook alerts, automatic Fail-Closed Kill-Switch (`conntrack` flush + lossless restore), and 30-day IP/SLA history with CSV export.

### Devices, Routing & Diagnostics
- **Per-MAC Policies**: Survives DHCP IP changes; assign a proxy group, Force Direct, Block, or a 30-minute temporary bypass from either the Dashboard or Devices view.
- **Live Conntrack & Traffic Ranking**: View active TCP/UDP flows and per-device byte totals, and terminate stale sessions individually or per device.
- **DNS Lab & Rule Linter**: Built-in DNS leak checks, UDP/TCP/DoT/DoH upstream benchmarks, multi-field route simulator (MAC / IP / domain / port), static duplicate/shadowed rule linter, and remote rule providers.

### Router Base, Low-Memory & Travel Security
- **Dual Runtime + 256MB Low-Memory Engine**: Native `systemd` and OpenWrt `procd` / `ubus` / `logread` support; `-low-mem auto` switches to streaming GeoSite lookups + `GOMEMLIMIT=48MiB` on low-RAM boards, paired with one-click **Lite (~1.5 MB)** vs **Full (~28 MB)** GeoData switching.
- **Network Hub (`#/network`)**: On OpenWrt routers, manage WAN, local Wi-Fi AP (with scannable QR code), LAN / DHCP, and **3-Minute Hotel WISP Captive Portal Bypass**.
- **Tailscale / Headscale Mesh**: One-click setup with automatic `dae` bypass rules for `tailscale0` and DERP/STUN traffic so remote access never breaks.
- **Anti-Loss PIN Vault, WebDAV Sync & Hardware Switch/LED**: Pure-Go PBKDF2-SHA256 + AES-256-GCM vault locks automatically on cold boot and scrubs plaintext nodes into safe direct mode; push/pull encrypted snapshots over WebDAV; integrates with router physical toggle switches and sysfs LEDs.

### Security & Localization
- **Locked Down by Default**: HttpOnly session cookies, salted iterative password hashing, one-click **LAN-Only (RFC1918)** guard, native `-tls-cert` / `-tls-key` HTTPS, admin audit log, RBAC sub-accounts (`viewer` / `operator`), and multi-gateway switching.
- **6 Built-In Languages**: English, 简体中文, 繁體中文, 日本語, 한국어, Русский (2,372 keys with 100% CI-enforced parity), lazy-loaded per locale.

---

## Quick Install

### 1. Interactive One-Line Install (Recommended)

Requires `root`. First run launches the **5-step setup wizard** (role, port, low-memory mode, GeoData bundle, and optional `dae` core + **MosDNS v5** installation); re-running on an existing host opens an **8-item maintenance menu**:

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

Preview detection without changing anything:

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- --dry-run -y
```

### 2. Unattended Install

```bash
# Bypass gateway, port 9091, auto low-memory engine, Lite GeoData + MosDNS v5 linked to dae
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- \
  -y --port 9091 --role gateway --low-mem auto --geodata lite --install-mosdns --mosdns-mode dae_upstream --mosdns-port 5335
```

### 3. Install from Source Clone

```bash
git clone https://github.com/flamegrain/daex.git /opt/daex
cd /opt/daex
sudo ./install.sh install
```

### 4. Docker / Docker Compose

```bash
git clone https://github.com/flamegrain/daex.git
cd daex
docker compose up -d --build
```

Or run with `docker run`:

```bash
docker build -t daex:v2.5.0 .

docker run -d \
  --name daex \
  --restart unless-stopped \
  --network host \
  -e TZ=Asia/Shanghai \
  -e DAE_WEBUI_LISTEN=0.0.0.0:9091 \
  -e DAE_CONFIG=/usr/local/etc/dae/config.dae \
  -v /usr/local/etc/dae:/usr/local/etc/dae \
  -v /usr/local/share/dae:/usr/local/share/dae \
  -v /usr/local/bin/dae:/usr/local/bin/dae:ro \
  -v /var/log/daex:/var/log/daex \
  daex:v2.5.0
```

> For full host `systemd` lifecycle control (`reload` / `restart` of `dae`), the native single-binary install (Method 1) is simpler.

---

## Initial Login

Open the URL printed at the end of installation:

- **URL**: `http://<SERVER_IP>:9091`
- **Username**: `admin`
- **Password**: `admin123`

> Change the default password right away under **Settings**. If the machine has a public IP, turn on **LAN-Only** or configure HTTPS.

---

## CLI Subcommands & Flags

```bash
sudo ./install.sh [command] [options]
```

| Command | Purpose |
| :--- | :--- |
| `install` | Install binary and register service (default) |
| `doctor` / `check` | Check kernel, `/sys/fs/bpf`, service health, `dae validate`, GeoData, and permissions |
| `update` | Pull the latest release and upgrade `daex` |
| `status` / `logs` | Check service status, RAM usage, or follow logs |
| `start` / `stop` / `restart` | Control service lifecycle |
| `uninstall` | Remove service and binary (keeps config files by default) |

<details>
<summary><b>Show all installer options & <code>daex</code> binary flags</b></summary>

#### `install.sh` Options

| Option | Default | Description |
| :--- | :--- | :--- |
| `--port <PORT>` | `9091` | WebUI listen port |
| `--host <HOST>` | `0.0.0.0` | WebUI bind address |
| `--config <PATH>` | *Auto-detected* | Path to `dae` config |
| `--bin <PATH>` | `/usr/local/bin/dae` | Path to `dae` binary |
| `--service <NAME>` | `dae` | Underlying `dae` service name (`systemd` / `procd`) |
| `--role <ROLE>` | `bypass` | Deployment role: `bypass` / `router` / `host` |
| `--low-mem <MODE>` | `auto` | Low-memory mode: `auto` / `on` / `off` (auto at ≤ 384MB RAM) |
| `--geodata <PROFILE>` | `auto` | GeoData bundle: `auto` / `lite` (~1.5MB) / `full` (~28MB) |
| `--install-dae` | `false` | Also download and install latest `dae` core & GeoData |
| `--install-mosdns` | `false` | Also download, install & configure MosDNS v5 (`systemd` / `procd`) |
| `--mosdns-port <PORT>` | `5335` | MosDNS listen port (defaults to `53` in `dae_frontend` mode) |
| `--mosdns-mode <MODE>` | `dae_upstream` | MosDNS & `dae` integration mode: `dae_upstream` / `dae_frontend` / `standalone` |
| `--dry-run` | `false` | Print detection and install plan without modifying files |
| `--no-start` | `false` | Skip starting the service after install |
| `-y, --yes` | `false` | Non-interactive unattended install |

#### `daex` Binary Flags & Env Vars

| Flag | ENV | Default | Description |
| :--- | :--- | :--- | :--- |
| `-listen` | `DAE_WEBUI_LISTEN` | `0.0.0.0:9091` | HTTP(S) bind address and port |
| `-dae-config` | `DAE_CONFIG` | *Auto-detected* | Path to `dae` config |
| `-dae-bin` | `DAE_BIN` | `/usr/local/bin/dae` | Path to `dae` binary |
| `-dae-service` | `DAE_SERVICE` | `dae` | Service unit name (`systemd` / `procd`) |
| `-backup-dir` | `DAE_BACKUP_DIR` | `<config_dir>/backups` | Config backup & snapshot directory |
| `-low-mem` | `DAE_LOW_MEM` | `auto` | Low-memory mode (`auto` / `on` / `off`) |
| `-mem-limit` | — | `0` (auto) | Go soft memory limit in MiB |
| `-tls-cert` | `DAE_TLS_CERT` | — | Path to TLS certificate PEM for native HTTPS |
| `-tls-key` | `DAE_TLS_KEY` | — | Path to TLS private key PEM for native HTTPS |
| `-allow-system-config` | — | `false` | Allow reading/writing `/etc/dae/` or `/usr/local/etc/dae/` |

#### Common systemd Commands

```bash
systemctl status daex
systemctl restart daex
journalctl -u daex -f
```

</details>

---

## Build from Source

Requires **Go >= 1.24**, **Node.js >= 22**, and **pnpm >= 10** (the Go backend uses stdlib only—zero external Go modules).

```bash
# 1. Build frontend into backend/internal/webui/dist
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. Build single binary into bin/daex
cd ../backend
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o ../bin/daex .
```

---

## Commercial / OEM & License

`daeX` is permanently open-source under the **[MIT License](LICENSE)**—free for individual developers and HomeLab setups.

For mini-PC / soft-router hardware OEM pre-installation (N100 / ARM64) or multi-gateway team deployments with centralized compliance reporting, open an issue to get in touch:

👉 **[Open a Commercial / OEM Inquiry (GitHub Issue)](https://github.com/flamegrain/daex/issues/new?title=%5BCommercial%2FOEM%5D+)**
