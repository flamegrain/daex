<p align="center">
  <img src="frontend/public/logo-256.png" width="96" height="96" alt="daeX Logo" />
</p>

<h1 align="center">daeX Console</h1>

<p align="center">
  <b>Next-Generation Linux eBPF Transparent Gateway Console · Built-in IP Purity Engine & Claude / AI Anti-Ban Guard</b>
  <br />
  <i>6.8MB Single Binary · Zero Runtime Deps · CleanIP-Grade Scoring · Fail-Closed Kill-Switch · 30-Day SLA · 6 Languages</i>
</p>

<p align="center">
  <a href="README_EN.md"><b>English</b></a> | <a href="README.md"><b>简体中文</b></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Version-v2.4.0-006fff.svg" alt="Version" />
  <img src="https://img.shields.io/badge/RAM-~6.8MB-2ec27e.svg" alt="RAM" />
  <img src="https://img.shields.io/badge/Language-Go%20%7C%20Vue3%20%7C%20TypeScript-blue.svg" alt="Language" />
  <img src="https://img.shields.io/badge/Core-Linux%20eBPF-orange.svg" alt="Kernel" />
  <img src="https://img.shields.io/badge/i18n-6%20Locales-6f42c1.svg" alt="Locales" />
  <img src="https://img.shields.io/badge/License-MIT-green.svg" alt="License" />
</p>

---

## 📸 UI Showcase

### 1. Real-Time Traffic Dashboard, Live IP Purity Pill & AI Probes
Millisecond upload/download throughput charts, kernel health, dual proxy/direct egress IPs with a live clickable `A+` purity badge, connectivity probes (Aliyun, Google, GitHub, YouTube, OpenAI & **Claude**), and inline LAN device policy controls.
<p align="center">
  <img src="docs/screenshots/en/dashboard.png" width="100%" alt="daeX Dashboard" />
</p>

---

### 2. IP Purity & Claude / AI Anti-Ban Guard Center (`#/guard`)
Purpose-built kernel-level guard for Claude / Claude Code, OpenAI, Gemini, and Cursor users: 6-pillar risk audit (specifically catching `platform.claude.com` OAuth token refresh splits), **one-click atomic hardening** (full domain binding + `fixed(0)` pinning + Anthropic UDP/443 QUIC block + encrypted AI DNS), plus CleanIP-grade 0–100 purity scoring (Native vs Broadcast, 6x DNSBL, BGP RPKI, and optional BYOK commercial fraud scoring).
<p align="center">
  <img src="docs/screenshots/en/guard-ai-risk.png" width="100%" alt="daeX Claude AI Risk Guard" />
</p>
<p align="center">
  <img src="docs/screenshots/en/guard-purity.png" width="100%" alt="daeX IP Purity Engine" />
</p>

---

### 3. Scheduled Patrol, Fail-Closed Strict Kill-Switch & 30-Day Node SLA
Background egress patrol watches for IP/region drift and purity drops — tripping a **Fail-Closed Strict Kill-Switch** that blocks protected LAN devices & AI core domains, terminates live `conntrack` sessions, and preserves an exact snapshot for lossless one-click restore. Includes E2E SOCKS5/HTTP/Chain landing-IP purity scanning, Top-3 Clean AI group builder, and 30-day SLA CSV exports.
<p align="center">
  <img src="docs/screenshots/en/guard-patrol.png" width="100%" alt="daeX Patrol and Strict Kill-Switch" />
</p>
<p align="center">
  <img src="docs/screenshots/en/guard-history.png" width="100%" alt="daeX 30-Day History and Node SLA" />
</p>

---

### 4. LAN Device Center & Beginner-Friendly Global Tuning
Hardware MAC-based per-device routing (`Proxy Group` / `Force Direct` / `Block` / `30m Temp Direct`) synced two-way with Kill-Switch protection, paired with a guided Global Advanced & DNS Anti-Pollution modal offering **3 one-click scene presets, plain-language hints, and live syntax validation**.
<p align="center">
  <img src="docs/screenshots/en/devices.png" width="100%" alt="daeX LAN Devices Management" />
</p>
<p align="center">
  <img src="docs/screenshots/en/advanced-modal.png" width="100%" alt="daeX Guided Global Advanced Tuning" />
</p>

<details>
<summary><b>📂 Expand All Additional Modules (Node Benchmark, Quick Setup, Profiles, Routing, Nodes, Logs, Service, Updates, Settings)</b></summary>

#### Multi-Sample Node Benchmark & Deep Landing Probe
<p align="center">
  <img src="docs/screenshots/en/guard-benchmark.png" width="100%" alt="daeX Node Benchmark" />
</p>

#### 4-Step Quick Setup Wizard
<p align="center">
  <img src="docs/screenshots/en/quick-setup.png" width="100%" alt="daeX Quick Setup" />
</p>

#### Profile Management & Syntax Validation
<p align="center">
  <img src="docs/screenshots/en/config.png" width="100%" alt="daeX Configuration Management" />
</p>

#### Visual Routing Rules Engine & Preset Templates
<p align="center">
  <img src="docs/screenshots/en/routing.png" width="100%" alt="daeX Routing Rules" />
</p>

#### Outbound Nodes & Grouping Policies
<p align="center">
  <img src="docs/screenshots/en/nodes.png" width="100%" alt="daeX Nodes and Policies" />
</p>

#### Live Logs & Connections Audit
<p align="center">
  <img src="docs/screenshots/en/logs.png" width="100%" alt="daeX Logs and Connections Audit" />
</p>

#### System Service Management & Health Diagnostics
<p align="center">
  <img src="docs/screenshots/en/service.png" width="100%" alt="daeX Service Management" />
</p>

#### System Updates & GeoDB Rule Lists
<p align="center">
  <img src="docs/screenshots/en/update.png" width="100%" alt="daeX System Update" />
</p>

#### Settings, Security & Automation
<p align="center">
  <img src="docs/screenshots/en/settings.png" width="100%" alt="daeX Settings" />
</p>

</details>

---

## 🌟 Key Features

- 🚀 **v2.4.0 daeX OS Platform Evolution (Dual-Runtime, Simple Mode, Network Hub, Anti-Loss Vault & Interactive Wizard)**:
  - **Dual-Runtime & 256MB Low-Memory Engine (Phase 1)**: Auto-detects `systemd` and OpenWrt `procd` / `ubus` / `logread`; adds `-low-mem auto` (streaming GeoSite lookup + `GOMEMLIMIT=48MiB`) and online switching between **Lite GeoData (~1.5MB)** and Full GeoData (~28MB).
  - **Router Network Hub, Simple Mode & Streamlined Navigation (Phase 2)**: New **Network Center (`#/network`)** for WAN, Hotel WISP with 3-minute Captive Portal Bypass, local Wi-Fi AP with QR code, and LAN/DHCP; global **Simple / Pro Mode** switcher; compact 4-group sidebar IA; instant full-form Exit Guard layout with smooth rolling progress bars.
  - **Anti-Loss PIN Vault, E2E WebDAV Cloud Sync & Hardware Switch/LED (Phase 3)**: Pure-Go PBKDF2-SHA256 + AES-256-GCM credential vault with cold-start auto-lock (scrubbing plaintext nodes into safe direct mode), encrypted WebDAV cloud snapshot push/pull, and native router GPIO switch / sysfs LED integration.
  - **Tailscale / Headscale Mesh & Anti-Outage Guard**: One-click Tailscale/Headscale orchestration with automatic `dae` bypass rules for `tailscale0` and DERP/STUN traffic.
  - **5-Step Interactive TUI Installer (`install.sh`)**: Works seamlessly via `curl | sudo bash` (dual `systemd`/`procd` detection, role, port, low-memory engine, GeoData profile, and optional `dae` core install), auto-entering a 7-item maintenance menu on existing installations while supporting `--dry-run` and `-y` unattended deployments.
- 📈 **v2.3.0 BYOK Commercial Threat Intel + 30-Day History & SLA Reports + Deep Landing Probe**:
  - **BYOK Commercial Threat Intelligence (AbuseIPDB / IPInfo / IPQualityScore)**: Optional zero-lock-in connectors storing keys locally (`0600`, masked in UI) to fuse commercial fraud scores, 90-day abuse reports, and ASN privacy flags directly into IP purity scoring with per-provider live testing.
  - **30-Day Egress IP Archive, Risk Trend & Node SLA Leaderboard (`#/guard` → 30d History & SLA)**: Dependency-free 30-day persistent archive with 7D/30D windowing, dual Purity vs Claude risk SVG trend chart, unique egress IP change history, node uptime/P95/peak-hour SLA leaderboard, and one-click **CSV report export**.
  - **Deep Landing Egress Probe & Top-3 Clean AI Group Builder**: Pure-Go HTTP/HTTPS/SOCKS5 E2E prober + chain final-hop landing resolver blends real landing IP purity into node AI scores, plus one-click creation/update of a `fixed(0)` Clean AI group from the Top 3 scoring nodes.
- 🚨 **v2.2.0 Scheduled Egress Patrol + Strict Fail-Closed Kill-Switch + One-Click AI Node Lock**:
  - **Background Egress Patrol & Drift Alerting (`#/guard` → Patrol & Kill-Switch)**: Periodically monitors proxy egress IP/country drift, IP purity threshold drops, DNSBL hits, and Claude risk redlines (5–60 min interval), dispatching Telegram / Feishu / Bark / Webhook alerts with a persisted patrol timeline.
  - **Strict Fail-Closed Kill-Switch & Lossless One-Click Restore**: Mark sensitive AI workstations or cross-border devices from either `#/guard` or `#/devices` (two-way synced); on redline triggers, atomically blocks protected devices and AI core domains, terminates live `conntrack` flows, and preserves an exact pre-trip snapshot for instant one-click recovery.
  - **One-Click Top AI Node Lock**: Lock any benchmarked node (or the highest-scoring AI node) directly to `fixed(0)` on your chosen policy group with `dae validate` pre-check and atomic reload.
- 🛡️ **v2.1.0 IP Purity & AI Risk Guard Center (CleanIP-Grade Intelligence + One-Click Gateway Hardening)**:
  - **First-Class "IP & AI Guard" View (`#/guard`)**: 0–100 IP purity scoring (`A+`–`F`) combining multi-source GeoIP cross-validation, RIR/WHOIS **Native vs Broadcast IP** classification, concurrent 6-list DNSBL blacklist scan, BGP RPKI ROA validation, residential/ISP/datacenter/VPN profiling, 6-scenario suitability matrix, arbitrary IP lookup, and a live clickable purity grade pill on the Dashboard egress bar.
  - **6-Pillar Claude / Claude Code Anti-Ban Risk Audit & One-Click Hardening**: Scores jurisdiction redlines (veto), full-domain exit consistency (specifically catching `platform.claude.com` OAuth token refresh splits), IP purity, group anti-drift (`fixed` locking), Cloudflare WAF/QUIC stability, and DNS/IPv6 leak safety — paired with atomic one-click hardening (`dae validate` + auto-backup + reload) for Claude domains, `fixed(0)` policy locking, Anthropic UDP/443 QUIC blocking, and remote encrypted AI DNS routing.
  - **Full-Stack Leak Diagnostics (DNS + IPv6 + WebRTC + Browser Env)**: Multi-probe DNS resolver tracing (`edns.ip-api.com`, Google TXT with ECS leak detection, Akamai), IPv4/IPv6 split-leak checks, AI core domain DNS poisoning audits, plus client-side WebRTC STUN & timezone consistency probes.
  - **Multi-Sample Proxy Node Benchmark & Dual-Scenario Scoring**: Runs 3/5-sample latency, jitter, and packet loss benchmarks to score every node for both Daily and AI (`S`–`D`) suitability; adds built-in Claude connectivity & 24h stability tracking on the Dashboard.
- 🌟 **v2.0.0 Milestone Release · First-Class Device Management Center + Real-Time Dashboard Sync**:
  - **Dedicated "Devices" Top-Level Sidebar View (`#/devices`)**: Unifies ARP neighbor discovery, live `conntrack` traffic & active session counts, recent top domains, inline alias & device-type icon editing, per-device outbound policies (`Default` / `Force Direct` / `Direct` / `Block` / any proxy group), 30m temporary direct bypass countdown, one-click session termination, and saved offline device cleanup.
  - **Two-Way Sync with Dashboard Quick Controls**: Dashboard's "LAN Devices & Top Domains" panel now features inline per-device quick policy selectors and quick-policy drawer synchronized in real time with the full Devices page.
  - **Complete 2.0 Platform**: 6 full locales (1,699 keys with 100% parity), bidirectional config import/export, DNS Diagnostics Hub, Rule Linter & Remote Rule Providers, Drag-and-Drop Group Board, Linux eBPF Kernel Doctor, Schedules & Global Mixin, RBAC sub-accounts, and Multi-Gateway switcher.
- 🏆 **v1.14.0 Competitive Parity & Ultimate Console Suite**:
  - **Live Conntrack Sessions, Per-Device Traffic Ranking & One-Click Kill**: Real-time kernel TCP/UDP active connections, per-LAN-device byte traffic ranking (MB/GB) with one-click `nf_conntrack_acct` enablement, and single-flow / per-device session termination.
  - **Structured Node Parameter Editor & Drag-and-Drop Group Board**: Edit VLESS/Reality/VMess/Trojan/SS/Hysteria2/TUIC parameters in structured forms, visually drag subscriptions/nodes into policy groups, and view `dae` kernel health-check latencies.
  - **Advanced Global Tuning & DNS Anti-Pollution Wizard**: Visual controls for `dial_mode`, `uTLS` fingerprint imitation, `mptcp`, check intervals, bandwidth limits, and `dns.routing.response` anti-pollution presets.
  - **Linux Kernel & eBPF Environment Doctor**: One-click diagnostics for kernel version, BTF, IP forwarding, conntrack accounting, NTP clock sync, port 53, FD limits, and geodata with safe sysctl fixes.
  - **Scheduled Routing Policies & Cross-Profile Global Mixin**: Daily/weekly mode or per-device schedules plus persistent personal routing overrides auto-applied across profile switches.
  - **Multi-Role Sub-Accounts (RBAC) & Multi-Gateway Switcher**: Scoped `viewer` (read-only) and `operator` sub-accounts plus a sidebar multi-gateway aggregator with live status/mode probing.
- 🚀 **v1.13.0 Proxy Power-User Suite**:
  - **Per-Device Routing Policy Center**: Assign independent Direct / Proxy Group / Block policies or 30-minute temporary direct bypass with auto-revert for any LAN device without writing `mac()` rules.
  - **DNS Diagnostics Hub & Multi-Dim Route Simulator**: One-click DNS leak detection, concurrent UDP/TCP/DoT/DoH upstream latency benchmarks, and full simulation by device MAC/IP, domain/DIP, port, protocol, and process.
  - **Deep Node Inspection, QR Share & Junk/Region Wizard**: Inspect per-node TCP/TLS/ALPN/cert expiry and IP ASN purity (Residential vs Datacenter), share via pure-SVG QR codes, auto-exclude notice pseudo-nodes, and generate regional groups in one click.
  - **Reverse Config Export & Tokenized Pull Subscription**: Export active dae nodes & rules to Clash/Mihomo YAML, sing-box JSON, or Base64 subscription with an optional read-only tokenized pull URL.
  - **Static Rule Linter & Remote Rule Providers**: Detect and auto-clean duplicate/shadowed/dangling rules, and subscribe to external Clash/AdGuard/domain/IP rule lists with scheduled sync.
  - **Installable PWA + Quick Control API + 24h Peak-Hour Stability Chart**: Added Service Worker shell, scoped Quick Control token (iOS Shortcuts / Stream Deck / curl), and 24h peak-hour (20:00–24:00) latency & uptime tracking.
- 🌐 **v1.12.0 Extensible Multi-Language Pack Architecture + 6 Bundled Popular Locales**:
  - **Registry-Driven i18n Architecture**: Introduced [registry.ts](frontend/src/locales/registry.ts) as the single source of truth with async Vite chunk lazy-loading (zero initial bundle bloat), multi-level fallback chains (`current → fallback → en-US → zh-CN`), browser `navigator.languages` / `?lang=` auto-detection, and `<html lang>` / `<html dir>` (RTL-ready) sync.
  - **6 Bundled Mainstream Language Packs (100% 1,451-Key Coverage)**: **简体中文 (`zh-CN`)**, **繁體中文 (`zh-TW`)**, **English (`en-US`)**, **日本語 (`ja-JP`)**, **한국어 (`ko-KR`)**, and **Русский (`ru-RU`)**—accessible via the sidebar language popover, `⌘K` Command Palette, and dynamic Settings selector.
  - **Multi-Locale CI Gate & Scaffolder CLI**: Upgraded `check-i18n.mjs` to auto-discover and strictly validate 100% key and `{placeholder}` parity across all locale files, plus `node frontend/scripts/i18n-scaffold.mjs <locale>` for 1-command addition of future languages.
- 🔀 **v1.11.0 Universal Proxy Config Import & Auto-Conversion to dae**:
  - **Multi-Format Auto-Detection Engine**: Upload (drag-and-drop) or paste configs from **Clash / Mihomo (YAML)**, **sing-box (JSON)**, **V2Ray / Xray / v2rayN (JSON)**, **Surge / Shadowrocket / Loon (INI)**, **Quantumult X (CONF)**, **Node URI / Base64 Lists**, or **native `.dae`** to convert directly into `dae` syntax.
  - **Gateway-Aware & Referentially Valid Output**: Automatically inherits active `lan_interface` / `wan_interface`, sanitizes CJK/emoji group names into valid `dae` identifiers while remapping all routing targets, and injects essential LAN/gateway bypass rules.
  - **Live Conversion Preview & `dae validate` Pre-Check**: Inspect detected source format, node/subscription/group/rule counts, live `dae validate` status, skipped-item warnings, and editable generated `.dae` source before saving as a new profile.
- ⚡ **v1.10.0 Architecture Optimization & Security Hardening**:
  - **Backend Hot-Path Caching & Bounded Async Probing**: Added a unified `AppCache` coordinator—4s TTL + `MainPID`/binary-`mtime` cached `daeStatus` (eliminating 3 subprocess forks per 3s Dashboard poll), `mtime+size` cached `config.dae` parsing, non-blocking Stale-While-Revalidate node probing with a 16-slot concurrency semaphore and in-flight deduplication, and lightweight `?include24h=0` polling with on-demand `/api/dashboard/history24h`.
  - **O(1) GeoSite In-Memory Index**: `geosite_lookup.go` builds a single `mtime+size`-keyed `siteCode -> protobuf slice` index per file version, eliminating repeated multi-MB `geosite.dat` disk reads on uncached domain lookups.
  - **CSRF Guard, Graceful Shutdown & `systemd` Sandboxing**: Added `Sec-Fetch-Site` + `Origin/Host` CSRF protection middleware on mutating `/api/*` endpoints, `mtime`-cached atomic `webui_user.json` access, root `signal.NotifyContext` propagation into all background workers, and hardened `daex.service` (`PrivateTmp`, `ProtectHome`, `ProtectKernelTunables`, `MemoryMax=128M`, `LimitNOFILE=4096`).
  - **Unified Frontend API Client & View Modularization**: Migrated all **106 raw `fetch()` calls** to `apiFetch` (ensuring global 401 session-expiry handling), added typed `apiJson<T>` / `apiPostJson<T>` helpers and shared `types/api.ts` contracts, and extracted 4 focused subcomponents from `LogsView` and `NodesView` (~480 lines trimmed from each).
- 🚀 **v1.9.0 Core dae Power-User Upgrade (Lossless Round-Trip, 3-State Mode, LAN MAC Routing, Chain Proxy & Unlock Probe)**:
  - **Lossless Config Round-Trip & DNS Anti-Pollution (`routing.response`)**: Preserves `include {}`, chain proxy nodes, group-level extra settings (`tcp_check_url`, `check_interval`), `dns.bind`, `dns.routing.response`, unknown top-level blocks, and inline comments across visual form saves; adds `dns.bind` and full visual `routing.response` anti-pollution editor with one-click preset.
  - **3-State Runtime Routing Mode Switcher (`Rule` / `Global` / `Direct`)**: One-click Dashboard header segmented switcher with automatic original-rule snapshot for instant lossless restoration, plus persistent sidebar badge whenever operating outside Rule mode.
  - **LAN Device Aliases & Hardware MAC Policy Binding**: Assign persistent names and icons to LAN clients and bind per-device outbound policies (`direct` / `block` / any custom group / reset) via hardware `mac('...')` rules that survive DHCP IP changes.
  - **Composite Group Filter with Live Preview & Visual Chain Proxy Builder**: Combine subscription tag, quick region chips, include/exclude keywords, and one-click info-node stripping with **live matched node previews**; build multi-hop `hop1 -> hop2` chain proxies visually inside the Node Edit modal.
  - **Subscription Fetch Policy & Guarded Auto-Refresh**: Configure custom `User-Agent`, direct/proxy transport (`http`/`socks5`), and scheduled auto-refresh protected by dual safety gates (non-zero node count + `dae validate` pre-check before reload, aborting with alert on failure).
  - **Real End-to-End AI & Streaming Unlock Probe**: Concurrently probes actual gateway exit unlock status, region, and latency for **Google, ChatGPT/OpenAI, Claude, YouTube, and Netflix (Full vs Originals-only)**.
- 🧩 **v1.8.0 Deep Codebase Slimming & Frontend Unit Test Gate**:
  - **Modular ConfigView Decomposition**: Split the 8,076-line `ConfigView.vue` monolith into 12 focused subcomponents and composables (Profile List, Global, Subscriptions, Nodes, DNS, Groups, Routing, lazy CodeMirror 6 editor, and Edit Modals), shrinking the orchestrator by 82.7% while populating forms immediately before background validation finishes.
  - **CSS Primitive Convergence**: Consolidated shared button, modal, form, badge, and card primitives into `base.css` and stripped dead/redundant styles—cutting `ConfigView` built CSS by **69.1%** (`76.1 kB` → `23.5 kB`) and total source CSS lines by **48.6%** (`14,121` → `7,262`).
  - **Domain-Driven Backend Decomposition**: Split `main.go` and `system_update.go` into 8 cohesive domain files (`handlers_dashboard/config/settings.go` and `update_network/dae/rulelists.go`) verified with `go vet` and `go test -race`.
  - **Vitest Unit Tests in CI**: Added 16 automated Vitest unit tests covering `routingAnalyzer`, `apiClient` (401/SWR/dedup), and XSS-safe `logHighlight`, enforced in GitHub Actions `ci.yml`.
- 🔔 **v1.7.0 Ops Loop, 24h Traffic Persistence & Security Hardening**:
  - **Multi-Channel Alert Notifications**: Supports Webhook, Telegram, Bark, and Feishu bots with cooldown deduplication, test delivery, and background health monitoring (`dae.service` outage, 30s Safe-Apply auto-rollback, subscription low-quota / near-expiry).
  - **Whole-System Snapshot Export & Restore**: One-click `.tar.gz` export of primary config, archived profiles, and allowlisted metadata (strictly excluding auth credentials & session secrets); restore enforces tar-bomb limits, pre-import backup, and `dae validate` pre-check.
  - **Full-Pipeline Interactive Domain Diagnostics Drawer**: Accessible via `⌘K` Command Palette or Dashboard Connectivity header, inspecting DNS + GeoIP → Matched Routing Rule → End-to-End HTTP/TLS probe in one view.
  - **Physical NIC Filtering & 24h Persistent Traffic History**: Automatically excludes virtual/Docker/tunnel NICs (`veth*`, `docker*`, `br-*`, `wg*`, `tailscale*`) with manual NIC selector; persists 1-minute downsampled 24h traffic ring buffer across restarts (`24h` window on Dashboard).
  - **Native HTTPS/TLS, Strict CSP & Admin Audit Log**: Added `-tls-cert`/`-tls-key` (`DAE_TLS_CERT`/`DAE_TLS_KEY`) TLS 1.2+ with HSTS, strict `Content-Security-Policy` headers, and a persistent 200-entry admin operation audit log in Settings.
- 🎨 **v1.6.0 Full-Stack Experience & Engineering Upgrade**:
  - **PWA & Native-like Mobile Experience**: Installable Web App manifest with iOS safe-area insets; responsive 2-line mobile card views (`≤ 640px`) for Nodes, Config Profiles, and Routing Rules.
  - **Frontend Performance & Architecture**: Lazy-loaded CodeMirror 6 in `ConfigView` (cutting gzip chunk size by 75%), zero-dependency virtualized log streaming (`VirtualList`), and unified `apiClient` with 401 session-expiry handling and SWR caching.
  - **Observability & Pre-apply Safety**: 1m / 5m / 15m throughput history windows with mouse & touch crosshair scrubbing, Dashboard LAN Devices & Top Domains widget, one-click profile cloning, and live `dae validate` pre-check inside the Diff preview modal for both Config and Routing views.
  - **Automated Dual-Viewport CI Gate**: GitHub Actions enforces typography/color tokens, `go test -race`, and headless Chromium regression checks across both Mobile (`390×844`) and Desktop (`1440×900`).
- 🎨 **v1.5.0 Compact Minimal Console (V4 Design Spec)**: UniFi-inspired high-density interface with a collapsible 56px icon rail (expandable to 200px), 48px top bar, and `⌘K` / `Ctrl+K` command palette; strict 5-step type scale (`11–16px`), 3 font weights, bundled offline Inter + JetBrains Mono subsets, and pure token-driven dark/light themes.

- 🚀 **Single Embedded Binary & Docker Support**: Go standard library backend with an embedded Vue 3 SPA. Zero external runtime dependencies, deployable via systemd or the included `Dockerfile` & `docker-compose.yml`.
- 🔐 **Session Authentication & LAN-Only Guard**: Enforced HttpOnly session cookie auth across all management APIs, salted iterative HMAC-SHA256 password storage (zero plaintext), default-password warning banner, and one-click **LAN-Only (RFC1918)** access restriction.
- 🛡️ **30s Safe Apply Auto-Rollback & Emergency Direct**: Optional 30-second confirmation countdown when reloading configs—automatically reverts to the previous backup if unconfirmed; includes a cold-start banner and one-click "Emergency Direct" recovery when 0 nodes are reachable.
- 🪄 **Guided Quick Setup**: 4-step wizard tailored for bypass gateways and client modes with real TCP/HTTP 3-color latency probing and one-click activation.
- 📊 **Real-time Traffic Monitor & Honest Probing**: Millisecond-level traffic stream, interactive throughput curves, and real TCP/HTTP connectivity checks (never fabricates latencies or active states).
- 📝 **Config Diff Preview & Per-Rule Enable/Disable**: Line-by-line Diff preview modal before saving; search/filter routing rules and toggle individual rules on/off non-destructively via `# [disabled]` comments.
- 🔍 **Live Connections Audit & Quick Rules**: Parses real-time `dae` connection/DNS routing events with filtering and one-click **Direct / Proxy / Block** rule insertion.
- 📡 **Subscription Traffic/Expiry & Auto-Backup Scheduler**: Parses `Subscription-Userinfo` headers for usage progress bars and expiry dates, plus a real background auto-backup cron with automatic retention pruning.
- 🔄 **Resilient Multi-Mirror Updates & daeX Self-Update**: Built-in DoH anti-hijack resolution and failover across GitHub API, 302 redirects, and acceleration mirrors for `dae` core, `daeX` console self-update, and `geoip.dat`/`geosite.dat`, with `.dgst` SHA-256 checks, ELF self-check auto-rollback, and offline `.zip` upload.
- 📱 **Mobile Responsive Drawer & Bilingual Themes**: Mobile-friendly `< 768px` drawer navigation, dark/light themes, and 100% English / Simplified Chinese support.

---

## ⚡ Automated Installation

### 1. Interactive One-Line Online Install (Recommended)

Run the following command on your Linux server or OpenWrt router (root privileges required) to launch the **5-step interactive setup wizard** (auto-detects `systemd` / OpenWrt `procd`, arch, NICs, and RAM; opens a 7-item maintenance menu if already installed):

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

> **Tip**: Append `-s -- -y` for unattended installs, or `-s -- --dry-run -y` to preview the plan without modifying the host.

### 2. Custom / Unattended Parameters Install

Customize port, gateway role, low-memory mode, or GeoData profile non-interactively:

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- -y --port 9091 --role bypass --low-mem auto --geodata lite
```

### 3. Install from Source Clone

```bash
git clone https://github.com/flamegrain/daex.git /opt/daex
cd /opt/daex
sudo ./install.sh install
```

### 4. Docker / Docker Compose Deployment

A multi-stage [Dockerfile](Dockerfile) and [docker-compose.yml](docker-compose.yml) are included in the repository root for containerized deployment with `network_mode: host`:

```bash
git clone https://github.com/flamegrain/daex.git
cd daex

# Build and start in background
docker compose up -d --build

# Follow container logs
docker compose logs -f daex
```

Or run directly with `docker run`:

```bash
docker build -t daex:v2.4.0 .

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
  daex:v2.4.0
```

> **Volume Notes**:
> - `/usr/local/etc/dae`: Host `dae` configuration profiles and WebUI account data
> - `/usr/local/share/dae`: `geoip.dat` and `geosite.dat` rule databases
> - `/usr/local/bin/dae`: Read-only bind mount for `dae validate` syntax checks
> - `/var/log/daex`: Persistent directory for config backups and log snapshots
> - If you need full host `systemd` lifecycle control (`systemctl reload/restart dae`), the native single-binary systemd installation (Method 1/3) is recommended.

---

## 🛠️ CLI Options & Subcommands

The `install.sh` management script provides daily maintenance subcommands:

```bash
sudo ./install.sh [command] [options]
```

### Subcommands

| Command | Description |
|---|---|
| `install` | Install binaries and register systemd service (default) |
| `doctor` / `check` | Check system environment and eBPF readiness |
| `update` | Check and pull latest release |
| `restart` | Restart daex service |
| `status` | View current service status and resource usage |
| `logs` | Follow real-time systemd service logs |
| `stop` | Stop daex service |
| `start` | Start daex service |
| `uninstall` | Safely uninstall service and binaries |

### Command Options

| Option | Default | Description |
|---|---|---|
| `--port <PORT>` | `9091` | WebUI listen port |
| `--host <HOST>` | `0.0.0.0` | WebUI bind address |
| `--config <PATH>` | *Auto-detected* | Path to dae configuration file |
| `--bin <PATH>` | `/usr/local/bin/dae` | Path to dae binary |
| `--service <NAME>` | `dae` | Name of underlying dae service (`systemd` / `procd`) |
| `--role <ROLE>` | `bypass` | Deployment role (`bypass` / `router` / `host`) |
| `--low-mem <MODE>` | `auto` | Low-memory mode (`auto` / `on` / `off`; auto when RAM ≤ 384MB) |
| `--geodata <PROFILE>` | `auto` | GeoData bundle (`auto` / `lite` ~1.5MB / `full` ~28MB) |
| `--install-dae` | `false` | Also download and install latest `dae` core & GeoData |
| `--dry-run` | `false` | Preview detection & install plan without making changes |
| `--no-start` | `false` | Do not immediately start service after installation |
| `-y, --yes` | `false` | Non-interactive silent installation |

---

## 🔑 Access & Initial Login

Once installed, navigate to the console in your browser:

- **URL**: `http://<YOUR_SERVER_IP>:9091`
- **Default Username**: `admin`
- **Default Password**: `admin123`

> ⚠️ **Security Notice**: Please change the default password immediately under **Settings** after first login.

---

## 🖥️ Systemd Service Management

`daex` is registered as a standard systemd service: `daex.service`.

```bash
# Check status
systemctl status daex

# Restart service
systemctl restart daex

# Stop service
systemctl stop daex

# Follow logs
journalctl -u daex -f

# Enable on boot
systemctl enable daex
```

---

## ⚙️ Environment Variables & Flags

| Flag | ENV | Default | Description |
|---|---|---|---|
| `-listen` | `DAE_WEBUI_LISTEN` | `0.0.0.0:9091` | HTTP bind address and port |
| `-dae-config` | `DAE_CONFIG` | *(Auto-detected)* | Path to dae configuration |
| `-dae-bin` | `DAE_BIN` | `/usr/local/bin/dae` | Executable path of dae |
| `-dae-service` | `DAE_SERVICE` | `dae` | Systemd service unit name |
| `-backup-dir` | `DAE_BACKUP_DIR` | `<config_dir>/backups` | Configuration snapshots directory |
| `-allow-system-config` | *(CLI flag only)* | `false` | Allow loading `/etc/dae/` or `/usr/local/etc/dae/` in production |

---

## 🩺 System Diagnostics (Doctor)

Verify kernel compatibility, BPF mounts, and configurations:

```bash
sudo ./install.sh doctor
```

Verification steps:
- ✅ **Linux Kernel & Architecture** (Kernel 5.8+, 5.15+ recommended)
- ✅ **eBPF Filesystem** (Mounted at `/sys/fs/bpf`)
- ✅ **Systemd Manager** (Active state and units)
- ✅ **dae Core Binary** (Permissions and version output)
- ✅ **Configuration Validation** (`dae validate -c`)
- ✅ **Asset Databases** (`geosite.dat` and `geoip.dat`)
- ✅ **Permissions** (Ensures `0600` access mode on secrets)

---

## 💻 Build from Source

### Prerequisites
- **Go** >= 1.22
- **Node.js** >= 18.x
- **pnpm** >= 8.x

### Build Steps
```bash
# 1. Build Frontend
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. Build Backend Binary
cd ../backend
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o ../bin/daex .
```

---

## 🤝 Commercial Support, Hardware OEM & Team Edition

The core **daeX** console is permanently open-source under the **MIT License** and free for individual developers and HomeLab users.

If you are interested in commercial collaboration:
- **Mini-PC / Soft-Router Hardware OEMs**: Pre-installed N100 / ARM64 firmware images, white-label branding, and long-term kernel compatibility maintenance;
- **AI Engineering Studios & Distributed Teams**: Multi-gateway fleet management, centralized egress compliance audit reports, custom alert channels, and private deployment support.

👉 **[Open a Commercial / OEM Inquiry (GitHub Issue)](https://github.com/flamegrain/daex/issues/new?title=%5BCommercial%2FOEM%5D+)**

---

## 📄 License

This project is licensed under the [MIT License](LICENSE).
