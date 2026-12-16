<p align="center">
  <img src="frontend/public/logo-256.png" width="88" height="88" alt="daeX Logo" />
</p>

<h1 align="center">daeX</h1>

<p align="center">
  <b><code>dae</code> 很快，但没人喜欢半夜 SSH 盲改 <code>config.dae</code>，更没人想看着 Claude 账号因为脏 IP 莫名被封。</b>
</p>

<p align="center">
  把 <code>dae</code> 变成插电即用的透明网关：单个二进制、零外置依赖、启动仅占 ~5 MB 内存。<br />
  256MB 小路由到 N100 软路由都能跑——内置 <b>MosDNS v5 深度联动管理</b>、<b>IP 纯净度体检</b>、<b>Claude 防封熔断</b>、<b>30 秒防失联回滚</b> 与 <b>按设备 MAC 分流</b>。
</p>

<p align="center">
  <a href="README.md"><b>简体中文</b></a> · <a href="README_EN.md"><b>English</b></a> · <a href="#快速安装"><b>一行安装</b></a> · <a href="#界面实拍"><b>界面预览</b></a> · <a href="https://github.com/flamegrain/daex/releases/latest"><b>下载发布版</b></a>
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
# Linux / Armbian / OpenWrt 一行启动 5 步交互式安装向导（可一并装好 dae 核心与 MosDNS 服务）
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

<p align="center">
  <img src="docs/screenshots/dashboard.png" width="100%" alt="daeX 实时流量与状态总览" />
</p>

---

## 为什么做 daeX？

[dae](https://github.com/daeuniverse/dae) 是 Linux 上性能最好的 eBPF 透明代理，直接跑在内核态，不经过 TUN 折腾。但真拿它当主力旁路由 / 软路由用，有几个很实际的麻烦：

| 常见痛点 | daeX 的做法 |
| :--- | :--- |
| **手写 `config.dae` 容易改炸断网** | 可视化编辑 + 修改前红绿 Diff + 自动跑 `dae validate`；应用时开 **30 秒确认倒计时**，断联没点确认自动回滚上一版。 |
| **DNS 污染、广告泛滥、缓存缺失，手配 MosDNS + `dae` 极易回环** | 全可视化 **MosDNS v5 管理中心**：支持 `dae_upstream`（自动接管 `dae` DNS 上游并注入 `pname(mosdns) && l4proto(udp) && dport(53) -> must_direct` 防回环）与 `dae_frontend` 本地缓存前端双模式；内置 8 大规则列表、21 万条广告库自动更新、Prometheus + Top-10 实时统计大盘，配置失败自动回滚。 |
| **Claude / OpenAI 账号无预警风控封号** | 盯着 `platform.claude.com` 等 OAuth 域名有没有走偏、节点是不是在偷偷飘 IP、落地 IP 有没有进黑名单；一键锁死 `fixed(0)` + 禁 QUIC + 强制远程加密 DNS，触红线直接熔断并踢断旧会话。 |
| **家里人共用一个网关，需求互相打架** | 按硬件 MAC 给每台设备单独设规则（工作机走干净 AI 组、电视走直连、访客给 30 分钟临时直连），还能一键切 **极简模式**，手机打开谁都能看懂。 |
| **256MB 小路由内存不够 / 酒店出差怕丢配置** | 同时支持 `systemd` 和 OpenWrt `procd`；内存 ≤ 384MB 自动开启低内存引擎 + **1.5 MB Lite 规则库**；支持酒店 Wi-Fi 3 分钟认证放行、防丢 PIN 保险箱（重启自动清空明文节点）和 WebDAV 加密备份。 |
| **老用户从 Clash / sing-box 迁过来太费劲** | 直接粘贴或拖入 Clash / Mihomo / sing-box / V2Ray / Surge / QX / Base64 订阅，自动继承网卡、规整组名并校验生成可用 `.dae`。 |

---

## 界面实拍

### MosDNS v5 智能 DNS 管理与 `dae` 深度联动（`#/mosdns`，v2.5.0 重磅新增）
不用再折腾手写数百行 YAML 或担心与 `dae` 互相劫持产生 DNS 回环。`daeX` 原生内置完整的 **MosDNS v5 可视化管理中心**（支持 `systemd` 与 OpenWrt `procd` 双底座），提供：
- **三种 `dae` 整合模式 + 6 项一键联动自检**：支持「作为 `dae` DNS 上游」（自动改写 `config.dae` 上游并注入 UDP/53 防回环规则）、「本地缓存前端 → `dae` 透明分流」与「独立运行」；一键验证服务状态、联动关系、国内/海外解析、0 ms 乐观缓存命中与 Prometheus 指标连通性。
- **全套精细控制与安全回滚**：覆盖基本选项、高级缓存/TTL/Type65/AAAA/DoH 逃逸屏蔽、Cloudflare 优选 IP 与 HTTP API（默认 `127.0.0.1:8338` 防端口冲突），保存并应用时自动验证进程健康，异常秒级回滚上一份可用配置。
- **实时统计大盘、8 大自定义规则列表与数据库自动更新**：内置 QPS / 拦截率 / 缓存命中 / 平均延迟 4 项实时趋势卡片、查询域名 / 拦截域名 / 活跃客户端 Top-10 榜单与可筛选实时查询日志；支持白名单、黑名单、灰名单、DDNS、Hosts、重定向、PTR 黑名单、流媒体 8 类规则在线编辑，以及 GeoIP / GeoSite / 21 万+ 广告过滤规则库的定时自动更新。

<p align="center">
  <img src="docs/screenshots/mosdns-settings.png" width="100%" alt="MosDNS v5 基本设置与 dae 6 项一键联动自检" />
</p>
<p align="center">
  <img src="docs/screenshots/mosdns-stats.png" width="100%" alt="MosDNS 实时统计大盘、Top-10 榜单与查询日志" />
</p>
<p align="center">
  <img src="docs/screenshots/mosdns-rules.png" width="100%" alt="MosDNS 8 大自定义规则列表在线编辑" />
</p>
<p align="center">
  <img src="docs/screenshots/mosdns-geodata.png" width="100%" alt="MosDNS GeoIP、GeoSite 与广告过滤数据库定时更新" />
</p>

### 出口风控与 Claude 防封体检（`#/guard`）
查当前出口或任意公网 IP 的 0–100 纯净度（原生/广播血统、6 个公开 DNSBL 黑名单、BGP RPKI，支持自带 AbuseIPDB / IPInfo / IPQualityScore Key）。针对 Claude / Claude Code 做 6 项硬检查，发现分叉、飘 IP 或 QUIC 漏流，直接点「一键加固」。

<p align="center">
  <img src="docs/screenshots/guard-ai-risk.png" width="100%" alt="Claude AI 风险体检与一键加固" />
</p>
<p align="center">
  <img src="docs/screenshots/guard-purity.png" width="100%" alt="IP 纯净度评分与黑名单检查" />
</p>

### 后台巡检、红线熔断与 30 天节点 SLA
按 5–60 分钟周期盯出口 IP 和地区红线，一旦异常立刻推告警并触发 **Fail-Closed 熔断**——阻断受保护设备和 AI 核心域名，同时用 `conntrack` 踢断旧连接；修好后一键无损还原原规则。还能看过去 30 天的出口变更记录与节点 SLA，支持导出 CSV。

<p align="center">
  <img src="docs/screenshots/guard-patrol.png" width="100%" alt="定时巡检与严格防封熔断" />
</p>
<p align="center">
  <img src="docs/screenshots/guard-history.png" width="100%" alt="30 天出口历史与节点 SLA" />
</p>

### 按设备 MAC 管理 & 新手友好的全局调优
不用手写 `mac('...')`，看得到每台局域网设备的实时流量、活跃连接和最近访问的域名，下拉即可切策略或一键踢断旧连接。高级参数和 DNS 防污染自带 3 套场景预设和白话提示，填错格式当场报错。

<p align="center">
  <img src="docs/screenshots/devices.png" width="100%" alt="局域网终端设备管理" />
</p>
<p align="center">
  <img src="docs/screenshots/advanced-modal.png" width="100%" alt="高级全局参数与 DNS 防污染设置" />
</p>

<details>
<summary><b>展开查看其余 9 个模块截图（节点测速、快速向导、配置管理、分流规则、节点策略、实时日志、服务管理、系统更新、系统设置）</b></summary>

#### 节点多样本测速与真实落地打分
<p align="center">
  <img src="docs/screenshots/guard-benchmark.png" width="100%" alt="节点测速与落地纯净度打分" />
</p>

#### 4 步快速向导
<p align="center">
  <img src="docs/screenshots/quick-setup.png" width="100%" alt="快速设置向导" />
</p>

#### 多方案配置管理与校验
<p align="center">
  <img src="docs/screenshots/config.png" width="100%" alt="配置方案管理" />
</p>

#### 分流规则与预设模板
<p align="center">
  <img src="docs/screenshots/routing.png" width="100%" alt="分流规则编辑" />
</p>

#### 节点、订阅与策略组编排
<p align="center">
  <img src="docs/screenshots/nodes.png" width="100%" alt="节点与策略组" />
</p>

#### 实时日志与活跃连接审计
<p align="center">
  <img src="docs/screenshots/logs.png" width="100%" alt="实时日志与连接审计" />
</p>

#### 服务管理与内核自检
<p align="center">
  <img src="docs/screenshots/service.png" width="100%" alt="服务状态与系统自检" />
</p>

#### 在线更新与规则库切换（Lite / Full）
<p align="center">
  <img src="docs/screenshots/update.png" width="100%" alt="在线更新与规则库" />
</p>

#### 系统设置、防丢保险箱与备份
<p align="center">
  <img src="docs/screenshots/settings.png" width="100%" alt="系统设置" />
</p>

</details>

---

## 功能清单

### 上手、迁移与日常控制
- **5 步终端向导 + 4 步网页向导**：自动识别网卡、架构、内存和 init 系统（`systemd` / `procd`），零节点冷启动时可一键切回安全直连。
- **主流格式直接转 `.dae`**：支持导入 Clash / Mihomo YAML、sing-box JSON、V2Ray / Xray JSON、Surge / Shadowrocket / Loon、Quantumult X、Base64 订阅与节点 URI，也支持反向导出。
- **规则 / 全局 / 直连三态切换**：首页顶栏一键切模式，切回规则模式时原样恢复旧规则。
- **极简 / 专业双模式**：日常只看 4 张核心卡片，需要改规则、看日志或调内核参数时一键切专业模式；手机浏览器支持 PWA 添加到主屏幕。

### MosDNS v5 智能 DNS 与 `dae` 深度联动（v2.5.0 新增）
- **一键安装与双底座托管**：`install.sh` 交互向导与 `--install-mosdns` 参数可同步部署 MosDNS v5（`amd64` / `arm64` / `armv7`），面板内也支持一键在线安装与启停/重启管理。
- **无缝整合 `dae` 防回环**：内置 `dae_upstream`（自动同步 `config.dae` 上游与防回环规则）、`dae_frontend`（本地缓存与广告过滤前端 → `dae` 透明分流）与 `standalone` 三种模式，点击「检测 dae 联动」即可完成 6 项端到端验证。
- **完整策略与 8 大规则列表**：支持内置预设与自定义 YAML 双模式；包含国内/远程 DoH/DoT/UDP 动态上游、乐观缓存持久化、Apple CN 优化、Cloudflare 优选 IP、Type65/AAAA/DoH 逃逸拦截，以及白名单/黑名单/灰名单/DDNS/Hosts/重定向/PTR 黑名单/流媒体 8 类自定义规则。
- **Prometheus 统计大盘 + 实时查询审计**：采集 `/metrics` 与 `query_summary` 日志，展示 QPS/拦截/缓存/延迟趋势曲线、Top-10 三栏排行与可搜索筛选的实时查询记录，支持在线一键清空内存缓存与日志大小自动轮转。
- **GeoIP / GeoSite / 广告规则库自动更新**：按日/周定时拉取 `geoip_cn.txt`、`geosite_cn.txt`、`geosite_geolocation-!cn.txt`、`geosite_apple_cn.txt` 与 `geosite_category-ads-all.txt`（支持自定义 GitHub 反代），更新后自动重载生效。

### 出口风控与节点优选
- **IP 纯净度引擎**：并发交叉核对多源 GeoIP、RIR/RDAP 原生与广播判定、6 个 DNSBL 黑名单、BGP RPKI 校验；可选接入自有 AbuseIPDB / IPInfo / IPQS Key（本地 `0600` 权限保存，不经任何第三方中转）。
- **Claude / AI 防封体检与加固**：检查地区红线、全域名出口一致性（含 `platform.claude.com`）、策略组是否锁定固定节点、Anthropic UDP/443 QUIC 与 DNS/IPv6/WebRTC 泄漏；一键补全规则并重载。
- **真实落地拨测 & Top-3 干净组**：穿透 HTTP / SOCKS5 / 链式代理末跳测真实落地 IP 与 3/5 样本抖动丢包，按「日常」和「AI」双维度打分，一键生成锁定 `fixed(0)` 的 Top-3 纯净 AI 策略组。
- **定时巡检 + 严格熔断 + 30 天记录**：后台周期巡检，异常触发 Telegram / 飞书 / Bark / Webhook 告警与自动熔断，持久化保留 30 天出口 IP 变更与节点 SLA，可导出 CSV。

### 设备分流与网络诊断
- **按硬件 MAC 管设备**：不怕 DHCP 换 IP；支持单独指定代理组 / 强制直连 / 阻断 / 30 分钟临时直连，首页与设备页实时同步。
- **实时活跃连接与流量排行**：直接读 Linux `conntrack`，看每台设备占了多少流量、连着哪些域名，支持按单连接或按设备一键踢断旧会话。
- **DNS 诊断 & 规则检查**：内建 DNS 泄漏检测、UDP/TCP/DoT/DoH 并发测速、按 MAC/IP/域名/端口模拟路由命中、静态规则去重与遮蔽检查（Rule Linter）、远程规则集自动更新。

### 路由器底座、低内存与出行安全
- **双运行时 + 256MB 低内存模式**：原生支持 `systemd` 与 OpenWrt `procd` / `ubus` / `logread`；`-low-mem auto` 会在小内存设备自动切换流式 GeoSite 查询与 `GOMEMLIMIT=48MiB`，并可在界面直接切 **Lite（~1.5 MB）** 或 **Full（~28 MB）** 规则库。
- **联网中心（`#/network`）**：在 OpenWrt 设备上可直接管 WAN、本地 Wi-Fi AP（带扫码连网二维码）、LAN / DHCP 以及 **酒店 WISP 3 分钟认证放行**（刷出酒店登录页后自动恢复透明代理）。
- **Tailscale / Headscale 组网**：一键安装并自动往 `dae` 写入 `tailscale0` 与 DERP / STUN 放行规则，避免开代理后异地组网失联。
- **防丢 PIN 保险箱 + WebDAV 云同步 + 硬件联动**：纯 Go 标准库 PBKDF2-SHA256 + AES-256-GCM 加密节点凭据，设备断电冷启动自动上锁并擦除明文节点回退直连；支持加密快照推送/拉取到 WebDAV；自动识别路由器物理拨动开关与 LED 状态灯。

### 安全与多语言
- **默认防裸奔**：HttpOnly Session Cookie 登录鉴权、加盐迭代哈希存密码、一键开启 **仅允许局域网访问（RFC1918）**、原生 `-tls-cert` / `-tls-key` HTTPS、操作审计日志、RBAC 多角色子账号（`viewer` / `operator`）以及多网关切换。
- **原生 6 语种**：简体中文、繁體中文、English、日本語、한국어、Русский（2,372 条词条 100% 对齐），按需懒加载不拖慢首屏。

---

## 快速安装

### 1. 一行交互式安装（推荐）

需要 `root` 权限。首次运行自动进入 **5 步交互式向导**（选角色、端口、低内存模式、规则库规格、是否同步安装 `dae` 核心与 **MosDNS v5 服务**）；已安装的主机再次运行会自动打开 **8 项维护菜单**（更新 / 重启 / 安装配置 MosDNS / 看日志 / 自检 / 卸载等）：

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

想先看检测结果不动系统，加 `--dry-run`：

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- --dry-run -y
```

### 2. 非交互式静默安装

```bash
# 旁路由模式、端口 9091、自动低内存优化、Lite 轻量规则库，并一并安装 MosDNS 联动 dae
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- \
  -y --port 9091 --role gateway --low-mem auto --geodata lite --install-mosdns --mosdns-mode dae_upstream --mosdns-port 5335
```

### 3. 从源码目录安装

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

或直接 `docker run`：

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

> 容器内默认不接管宿主机 `systemd`；需要完整控制宿主机 `dae` 服务启停与热重载，直接用宿主机单二进制安装（方式 1）最省心。

---

## 首次登录

装完后浏览器打开终端输出的地址：

- **地址**：`http://<服务器IP>:9091`
- **默认账号**：`admin`
- **默认密码**：`admin123`

> 登录后请第一时间到 **「系统设置」** 改掉默认密码，外网可访问的机器建议打开「仅允许局域网访问」或配置 HTTPS。

---

## 脚本子命令与常用参数

```bash
sudo ./install.sh [命令] [选项]
```

| 子命令 | 作用 |
| :--- | :--- |
| `install` | 安装二进制并注册服务（默认） |
| `doctor` / `check` | 检查内核版本、`/sys/fs/bpf`、服务状态、`dae validate`、规则库和文件权限 |
| `update` | 拉取最新 Release 升级 `daex` |
| `status` / `logs` | 看运行状态、内存占用或实时日志 |
| `start` / `stop` / `restart` | 启停或重启服务 |
| `uninstall` | 卸载服务和二进制（默认保留配置文件） |

<details>
<summary><b>展开查看全部安装脚本选项 & <code>daex</code> 二进制启动参数</b></summary>

#### `install.sh` 选项

| 选项 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--port <PORT>` | `9091` | 控制台监听端口 |
| `--host <HOST>` | `0.0.0.0` | 控制台监听地址 |
| `--config <PATH>` | *自动探测* | `dae` 配置文件路径 |
| `--bin <PATH>` | `/usr/local/bin/dae` | `dae` 核心路径 |
| `--service <NAME>` | `dae` | 托管的 `dae` 服务名（兼容 `systemd` / `procd`） |
| `--role <ROLE>` | `bypass` | 部署角色：`bypass`（旁路由）/ `router`（主路由）/ `host`（本机） |
| `--low-mem <MODE>` | `auto` | 低内存模式：`auto` / `on` / `off`（内存 ≤ 384MB 自动开启） |
| `--geodata <PROFILE>` | `auto` | 规则库规格：`auto` / `lite`（~1.5MB）/ `full`（~28MB） |
| `--install-dae` | `false` | 同步下载并安装最新版 `dae` 核心与 GeoData |
| `--install-mosdns` | `false` | 同步下载安装并配置 MosDNS v5 服务（支持 `systemd` / `procd`） |
| `--mosdns-port <PORT>` | `5335` | 指定 MosDNS 监听端口（`dae_frontend` 模式默认 `53`） |
| `--mosdns-mode <MODE>` | `dae_upstream` | MosDNS 与 `dae` 联动模式：`dae_upstream` / `dae_frontend` / `standalone` |
| `--dry-run` | `false` | 仅预演探测与输出计划，不写盘 |
| `--no-start` | `false` | 安装完不立即启动服务 |
| `-y, --yes` | `false` | 跳过交互提示静默安装 |

#### `daex` 二进制标志与环境变量

| 标志 (Flag) | 环境变量 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `-listen` | `DAE_WEBUI_LISTEN` | `0.0.0.0:9091` | HTTP(S) 监听地址 |
| `-dae-config` | `DAE_CONFIG` | *自动探测* | `dae` 配置文件路径 |
| `-dae-bin` | `DAE_BIN` | `/usr/local/bin/dae` | `dae` 二进制路径 |
| `-dae-service` | `DAE_SERVICE` | `dae` | `dae` 服务名（`systemd` / `procd`） |
| `-backup-dir` | `DAE_BACKUP_DIR` | `<config_dir>/backups` | 配置备份与快照目录 |
| `-low-mem` | `DAE_LOW_MEM` | `auto` | 低内存模式（`auto` / `on` / `off`） |
| `-mem-limit` | — | `0`（自动） | 手动指定 Go 软内存上限（MiB） |
| `-tls-cert` | `DAE_TLS_CERT` | — | 原生 HTTPS 证书路径（PEM） |
| `-tls-key` | `DAE_TLS_KEY` | — | 原生 HTTPS 私钥路径（PEM） |
| `-allow-system-config` | — | `false` | 允许读写 `/etc/dae/` 或 `/usr/local/etc/dae/` |

#### 常用 systemd 命令

```bash
systemctl status daex
systemctl restart daex
journalctl -u daex -f
```

</details>

---

## 从源码编译

前置要求：**Go >= 1.24**、**Node.js >= 22**、**pnpm >= 10**（后端零第三方 Go 依赖，仅使用标准库）。

```bash
# 1. 构建前端（自动产出到 backend/internal/webui/dist）
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. 编译单二进制到 bin/daex
cd ../backend
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o ../bin/daex .
```

---

## 商业 / OEM 合作与开源协议

`daeX` 核心控制台以 **[MIT License](LICENSE)** 永久开源，个人与 HomeLab 用户免费使用全部功能。

如果你是软路由 / 迷你主机硬件厂商（需要 N100 / ARM64 出厂预装或白标定制），或是需要多台网关集中管控、团队合规审计与私有化部署的研发/跨境团队，可以直接在 GitHub 提单联系：

👉 **[提交 OEM / 团队定制咨询（GitHub Issue）](https://github.com/flamegrain/daex/issues/new?title=%5BCommercial%2FOEM%5D+)**
