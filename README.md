<p align="center">
  <img src="frontend/public/logo-256.png" width="96" height="96" alt="daeX Logo" />
</p>

<h1 align="center">daeX 控制台</h1>

<p align="center">
  <b>新一代 Linux eBPF 透明网关控制台 · 内置 IP 纯净度体检与 Claude / AI 防封护盾</b>
  <br />
  <i>6.8MB 单二进制零依赖 · CleanIP 级纯净度评分 · 严格防封熔断 Kill-Switch · 30 天节点 SLA · 6 语种原生内置</i>
</p>

<p align="center">
  <a href="README.md"><b>简体中文</b></a> | <a href="README_EN.md"><b>English</b></a>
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

## 📸 核心界面预览 (UI Showcase)

### 1. 实时网络流量大盘、纯净度徽章与 AI 探针 (Dashboard)
毫秒级上/下行动态速率折线、内核工作状态、代理/直连双出口公网 IP 与常驻 `A+` 纯净度评分徽章、阿里云/Google/GitHub/YouTube/OpenAI/**Claude** 实时连通性探针，以及局域网设备策略快选。
<p align="center">
  <img src="docs/screenshots/dashboard.png" width="100%" alt="daeX Dashboard" />
</p>

---

### 2. IP 纯净度与 Claude / AI 风控中心 (IP & AI Risk Guard)
针对 Claude / Claude Code、OpenAI、Gemini、Cursor 重度用户的内核级防封护盾：6 维量化风控打分（重点捕捉 `platform.claude.com` OAuth 刷新分叉）、**一键安全加固**（补全全域名规则 + 锁定 `fixed(0)` + 禁 Anthropic UDP/443 QUIC + 强制 AI 加密 DNS），并内置 CleanIP 级 0–100 纯净度体检（原生/广播血统 + 6 大 DNSBL + BGP RPKI + 可选 BYOK 商业欺诈分）。
<p align="center">
  <img src="docs/screenshots/guard-ai-risk.png" width="100%" alt="daeX Claude AI Risk Guard" />
</p>
<p align="center">
  <img src="docs/screenshots/guard-purity.png" width="100%" alt="daeX IP Purity Engine" />
</p>

---

### 3. 定时巡检、严格防封熔断与 30 天节点 SLA 报表 (Patrol, Kill-Switch & 30d SLA)
后台周期巡检出口 IP 漂移与地区红线，触发异常自动切入 **Fail-Closed 严格熔断**（阻断受保护设备 + AI 核心域名并调用 `conntrack` 踢断旧会话，一键无损恢复）；支持穿透 SOCKS5/链式末跳测真实落地纯净度、一键生成 Top-3 纯净 AI 组与 30 天节点 SLA CSV 导出。
<p align="center">
  <img src="docs/screenshots/guard-patrol.png" width="100%" alt="daeX Patrol and Strict Kill-Switch" />
</p>
<p align="center">
  <img src="docs/screenshots/guard-history.png" width="100%" alt="daeX 30-Day History and Node SLA" />
</p>

---

### 4. 独立设备管理中心 & 新手友好全局调优 (Devices & Guided Tuning)
按硬件 MAC 为局域网每台设备独立分配代理组 / 强制直连 / 阻断 / 30 分钟限时直连，并双向同步防封熔断保护清单；高级全局参数与 DNS 防污染弹窗提供 **3 套一键场景预设 + 大白话说明 + 输入格式即时校验**，零门槛上手。
<p align="center">
  <img src="docs/screenshots/devices.png" width="100%" alt="daeX LAN Devices Management" />
</p>
<p align="center">
  <img src="docs/screenshots/advanced-modal.png" width="100%" alt="daeX Guided Global Advanced Tuning" />
</p>

<details>
<summary><b>📂 展开查看全部模块截图（节点测速打分、快速向导、配置管理、分流规则、节点策略、日志审计、服务管理、在线更新、系统设置）</b></summary>

#### 节点多样本测速与深度落地打分榜 (Node Benchmark & Deep Landing)
<p align="center">
  <img src="docs/screenshots/guard-benchmark.png" width="100%" alt="daeX Node Benchmark" />
</p>

#### 4 步沉浸式新手快速设置向导 (Quick Setup Wizard)
<p align="center">
  <img src="docs/screenshots/quick-setup.png" width="100%" alt="daeX Quick Setup" />
</p>

#### 多方案配置管理与语法校验 (Configuration Management)
<p align="center">
  <img src="docs/screenshots/config.png" width="100%" alt="daeX Configuration Management" />
</p>

#### 可视化分流规则引擎与预设库 (Routing Rules)
<p align="center">
  <img src="docs/screenshots/routing.png" width="100%" alt="daeX Routing Rules" />
</p>

#### 节点与出站策略组管理 (Nodes & Policies)
<p align="center">
  <img src="docs/screenshots/nodes.png" width="100%" alt="daeX Nodes and Policies" />
</p>

#### 实时日志与连接审计 (Logs & Connections Audit)
<p align="center">
  <img src="docs/screenshots/logs.png" width="100%" alt="daeX Logs and Connections Audit" />
</p>

#### 系统服务管理与一键自检 (Service & Diagnostics)
<p align="center">
  <img src="docs/screenshots/service.png" width="100%" alt="daeX Service Management" />
</p>

#### 在线系统更新与规则库升级 (System & GeoDB Update)
<p align="center">
  <img src="docs/screenshots/update.png" width="100%" alt="daeX System Update" />
</p>

#### 系统设置、安全防护与自动化备份 (Settings & Automation)
<p align="center">
  <img src="docs/screenshots/settings.png" width="100%" alt="daeX Settings" />
</p>

</details>

---

## 🌟 核心功能特性

- 🚀 **v2.4.0 daeX OS 底座演进（双运行时 + 极简模式 + 联网中心 + 防丢保险箱 + 交互式向导）**：
  - **双运行时与 256MB 低内存引擎（Phase 1）**：自动识别 `systemd` 与 OpenWrt `procd` / `ubus` / `logread` 双运行时；内置 `-low-mem auto`（低内存自动流式查 GeoSite + `GOMEMLIMIT=48MiB`）及 **Lite 轻量规则库（~1.5MB）** / Full 全量规则库在线切换。
  - **路由器联网底座、极简模式与四字导航重构（Phase 2）**：新增 **联网中心（`#/network`）**（WAN / 酒店 WISP 3 分钟认证穿透 / 本地 Wi-Fi AP 与扫码连网 / LAN & DHCP）；支持 **极简模式 / 专业模式** 一键切换；侧边栏收敛为 4 组 10 项规范四字导航；出口风控（`#/guard`）升级为秒出完整表单与平滑滚动进度条体验。
  - **防丢 PIN 保险箱、WebDAV 端到端云同步与物理开关/LED（Phase 3）**：纯 Go 标准库 PBKDF2-SHA256 + AES-256-GCM 节点保险箱（冷启动自动上锁并抹除明文节点回退安全直连）、加密快照 WebDAV 一键云推送/拉取，以及路由器物理拨动开关与 LED 状态灯原生联动。
  - **Tailscale / Headscale 异地组网与防断网守护**：一键安装编排 Tailscale / Headscale，自动在 `dae` 侧放行 `tailscale0` 与 DERP/STUN 流量避免透明代理断联。
  - **5 步交互式终端安装向导（`install.sh`）**：支持 `curl | sudo bash` 交互式引导（配置角色、端口、低内存模式、GeoData 规格与 `dae` 核心安装），已安装主机自动进入 7 项维护菜单，完整支持 `--dry-run` 与 `-y` 静默部署。
- 📈 **v2.3.0 商业威胁情报源 (BYOK) + 30 天历史 SLA 报表 + 深度落地扫描与 Top-3 纯净 AI 组**：
  - **BYOK 商业威胁情报源（AbuseIPDB / IPInfo / IPQualityScore）**：零强制成本，按需填入自有 API Key（本机 `0600` 权限落盘，界面严格脱敏展示），自动并发融合欺诈分（Fraud Score）、90 天举报记录与 ASN/VPN/Hosting 隐私信号进纯净度评分，并支持单源在线测试。
  - **30 天出口 IP 变更档案、风控趋势图与节点 SLA 排行榜（`#/guard` → 30天历史与 SLA）**：无外置依赖轻量化 30 天持久化归档，支持 7/30 天切换、纯净度 vs Claude 风险双曲线 SVG 趋势图、独立出口 IP 变更史、节点可用率/P95/晚高峰均延 SLA 榜单与一键 **CSV 报表导出**。
  - **深度落地真出口扫描 & 一键生成 Top-3 纯净 AI 组**：内置纯 Go 零依赖 HTTP/HTTPS/SOCKS5 端到端拨测与链式代理末跳解析，直接探测节点真实落地 IP 与纯净度并加权修正 AI 评分，支持一键将 Top-3 干净 AI 节点写入目标策略组并锁定 `fixed(0)`。
- 🚨 **v2.2.0 定时出口巡检 + 严格防封熔断（Strict Kill-Switch）+ 节点一键优选锁定**：
  - **后台定时巡检与变动告警（`#/guard` → 定时巡检与熔断）**：按周期（5–60 分钟）自动监控代理出口 IP / 国家漂移、纯净度跌破阈值、DNSBL 黑名单与 Claude 红线，异常秒推 Telegram / 飞书 / Bark / Webhook 并记录完整事件时间线。
  - **严格防封熔断（Fail-Closed Strict Kill-Switch）与无损一键恢复**：支持在「IP 与 AI 风控」与「设备管理 (`#/devices`)」双向标记受保护的高价值 AI 工作站/跨境运营设备；一旦触发红线，自动阻断受保护设备与 Claude/OpenAI 核心域名并调用 `conntrack` 踢断旧会话，同时保存原策略精确快照，支持随时一键无损解除恢复。
  - **节点测速榜一键优选锁定**：多样本测速打分榜新增「锁定出口」与「一键优选最高分 AI 节点」，自动将目标节点置顶并切换目标策略组为 `fixed(0)`，杜绝会话期间出口 IP 跳变。
- 🛡️ **v2.1.0 IP 纯净度与 AI 风控中心（对标 CleanIP + 网关级一键加固）**：
  - **独立「IP 与 AI 风控」一级导航页（`#/guard`）**：内置 0–100 纯净 IP 综合打分（A+~F），并发交叉核验多源 GeoIP、RIR/RDAP **原生 IP vs 广播 IP** 血统、6 大公开 DNSBL 黑名单实时扫描、BGP RPKI 路由校验、住宅/双 ISP/机房/VPN 分类及 6 大业务场景适配矩阵，支持检测当前出口或任意公网 IP，并在首页代理出口旁常驻可点击评级徽章。
  - **Claude / Claude Code 6 维防封体检与一键安全加固**：围绕地区红线（一票否决）、全域名出口一致性（重点盯防 `platform.claude.com` OAuth 刷新分叉）、出口纯净度、策略组防 IP 漂移（`fixed` 锁定）、CF 拦截与 QUIC 禁流、DNS/IPv6 防泄漏给出 0–100 量化风控评分；支持**一键补全 Claude 全量防分叉规则 + 锁定固定单节点 + 禁用 Anthropic UDP 443 (QUIC) + 强制 AI 域名走境外加密 DNS**。
  - **全栈防泄漏诊断（DNS + IPv6 + WebRTC + 环境一致性）**：多探针递归 DNS 溯源（含 Google TXT `EDNS0-Client-Subnet` 透传检测）、IPv4/IPv6 双栈分流漏出对比、AI 核心域名 DNS 防污染核验，以及浏览器端原生 WebRTC STUN 与时区一致性实时探测。
  - **代理节点多样本测速与双场景打分榜**：支持 3/5 次并发采样计算均值延迟、抖动与丢包率，输出「日常综合分」与「AI 专用分」（`S/A/B/C/D`）并一键排序优选；首页连通性快速检测与 24h 趋势图同步内置 Claude 探针。
- 🌟 **v2.0.0 里程碑版 · 独立设备管理中心 + 首页双向实时同步**：
  - **独立「设备管理」左侧一级导航页（`#/devices`）**：汇聚 ARP 邻居发现、内核 `conntrack` 实时流量与会话数、近期热门域名、设备备注与类型图标编辑、独立出站分流策略（`默认规则` / `强制直连` / `直连` / `阻断` / `任意代理组`）、30 分钟限时直连倒计时、一键踢断旧连接与离线记录管理。
  - **首页快速设置与设备管理页双向实时同步**：首页「局域网活跃设备与热门域名」每行新增内联策略快选下拉与快速策略抽屉，与完整版「设备管理」共享同一套托管规则和实时事件同步。
  - **视觉与工程全面成熟**：涵盖多语言 6 语种（1,699 词条 100% 对齐）、配置双向导入导出、DNS 诊断中心、规则 Linter/远程规则集、拖拽策略组编排、内核 eBPF 体检、定时策略/全局 Mixin、RBAC 多角色与多网关切换。
- 🏆 **v1.14.0 竞品对标全补齐套件**：
  - **实时活跃连接 & 按设备流量排行 & 一键踢断**：基于 Linux `conntrack` 实时展示活跃 TCP/UDP 会话、单连接与按 LAN 设备真实字节流量（MB/GB）排行，支持一键开启 `nf_conntrack_acct` 及按单连接/按设备一键踢断旧会话。
  - **单节点结构化参数编辑器 & 策略组拖拽编排**：拆解编辑 VLESS/Reality/VMess/Trojan/SS/Hysteria2/TUIC 全字段协议参数；新增节点/订阅 → 策略组可视化拖拽编排画布，并叠加回显 `dae` 内核健康检查实测延迟。
  - **高级 Global 调优 & DNS 防污染向导**：图形化管理 `dial_mode`、`uTLS` 指纹伪装、`mptcp`、健康检查与限速参数，以及 `dns.routing.response` 防 DNS 污染响应分流一键预设。
  - **Linux 内核与 eBPF 体检中心（System Doctor）**：一键巡检内核版本、BTF、IP 转发、Conntrack 统计、NTP 同步、53 端口、NOFILE 与 GeoData，支持安全一键修复内核参数。
  - **定时分流策略 & 跨 Profile 全局 Mixin**：支持按星期/时段自动切换模式或设备策略，以及跨配置方案持久保留的全局 Mixin 覆写层。
  - **多角色子账号（RBAC）& 多网关聚合切换**：支持创建只读访客（`viewer`）与操作员（`operator`）子账号，并在侧边栏新增多台 daeX 网关实时状态聚合与一键跳转。
- 🚀 **v1.13.0 代理重度用户增强套件**：
  - **设备级分流策略中心**：无需手写 `mac()` 规则，为每台 LAN 设备一键配置直连/代理组/阻断及 30 分钟临时直连（到期自动恢复）。
  - **DNS 诊断中心 & 多维路由模拟**：支持一键 DNS 泄漏检测、UDP/TCP/DoT/DoH 上游并发测速、以及按设备 MAC/IP/端口/进程的多维路由与 DNS 分流模拟。
  - **节点深度体检 & 二维码分享 & 垃圾节点净化向导**：探测单节点 TCP/TLS/ALPN/证书有效期与 IP ASN 纯净度（住宅 vs 机房），生成免依赖可扫二维码，并支持一键排除公告假节点及自动生成区域策略组。
  - **配置双向流转（反向导出 & 订阅拉取）**：一键导出 Clash/Mihomo YAML、sing-box JSON、Base64 订阅，可选开启独立 Token 只读订阅拉取 URL。
  - **规则体检器（Rule Linter）& 远程规则集（Rule Providers）**：静态扫描重复/遮蔽/悬空规则并一键清理；订阅外部 Clash/AdGuard/域名/IP 规则列表自动热更新。
  - **PWA 手机桌面版 + 快捷指令 API + 24h 晚高峰稳定性趋势图**：支持 Service Worker 离线壳与最小权限快捷控制 Token（iOS Shortcuts / Stream Deck / curl），Dashboard 新增 24 小时晚高峰（20–24h）延迟与可用率趋势。
- 🌐 **v1.12.0 可扩展多语言包架构 + 6 大主流语言全量内置**：
  - **插件化多语言注册表架构**：新增 [registry.ts](frontend/src/locales/registry.ts) 单一事实来源注册表、异步按需懒加载分包（首包 `index.js` 零膨胀）、多级回退链（`当前语言 → 回退语言 → en-US → zh-CN`）、浏览器 `navigator.languages` / `?lang=` 自动识别，以及 `<html lang>` / `<html dir>`（兼容未来 RTL 语言）同步。
  - **首批内置 6 大热门语言包（100% 全量 1,451 键精准翻译）**：**简体中文 (`zh-CN`)**、**繁體中文 (`zh-TW`)**、**English (`en-US`)**、**日本語 (`ja-JP`)**、**한국어 (`ko-KR`)**、**Русский (`ru-RU`)**；侧边栏新增浮动语言选择器、`⌘K` 命令面板支持按语言快速搜索切换、系统设置页动态渲染全语言列表。
  - **多语言工程门禁与一键脚手架**：`check-i18n.mjs` 自动发现并严格校验全部语言包的键对称性、重复键与 `{placeholder}` 一致性；新增 `node frontend/scripts/i18n-scaffold.mjs <locale>` 一键生成/同步任意新语言包模板。
- 🔀 **v1.11.0 主流代理配置一键导入与自动转换为 dae**：
  - **全格式自动识别转换引擎**：配置管理页「导入 / 转换配置」支持上传文件（拖拽/选择）或直接粘贴文本，自动识别并无损转换 **Clash / Mihomo (YAML)**、**sing-box (JSON)**、**V2Ray / Xray / v2rayN (JSON)**、**Surge / Shadowrocket / Loon (INI)**、**Quantumult X (CONF)**、**节点 URI 列表 / Base64 订阅** 与 **原生 `.dae`**。
  - **网关网卡自动继承 + 引用完整性校验**：自动继承当前生效配置的 `lan_interface`/`wan_interface`，自动将含中文/Emoji 的策略组名规范化为合法 `dae` 标识符并同步重映射所有分流规则，强制内置局域网与本机回环防失联规则。
  - **实时转换预览与 `dae validate` 预检**：保存前直观展示识别格式、转换节点/订阅/策略组/规则统计、`dae validate` 真实校验状态、跳过项提示与可微调 `.dae` 源码预览，支持「保存为新方案」或「保存并打开编辑」。
- ⚡ **v1.10.0 技术架构深度优化与安全加固**：
  - **后端热路径提速与缓存体系**：引入统一 `AppCache` 状态容器——`daeStatus` 4 秒 TTL + 按 `MainPID`/二进制 `mtime` 缓存版本号（消除首页每 3 秒轮询的 3 次子进程 fork）；`config.dae` 按 `mtime+size` 缓存解析；节点探测改为 **Stale-While-Revalidate 后台异步刷新 + 16 并发上限信号量 + 防并发击穿**；首页高频轮询改用 `?include24h=0` 并按需拉取 `/api/dashboard/history24h`。
  - **GeoSite 内存索引缓存**：[geosite_lookup.go](backend/geosite_lookup.go) 按 `mtime+size` 一次性建立 `siteCode -> protobuf 切片` O(1) 索引，避免每次未命中域名重复整文件读取数 MB `geosite.dat`。
  - **CSRF 防护、优雅退出与 `systemd` 沙箱加固**：新增基于 `Sec-Fetch-Site` + `Origin/Host` 校验的跨站保护中间件；`loadWebUIUser` 接入 `mtime` 缓存与原子写入；后台流量采集、定时任务与健康巡检全量接入 `signal.NotifyContext` 优雅退出；`daex.service` 增加 `PrivateTmp` / `ProtectHome` / `ProtectKernelTunables` / `MemoryMax=128M` / `LimitNOFILE=4096`。
  - **前端统一请求层与大视图拆解**：全站 **106 处裸 `fetch()` 全部收口至 `apiFetch`**（全局统一 401 会话过期跳转），新增 `apiJson<T>` / `apiPostJson<T>` 与集中接口类型契约 `types/api.ts`；将 `LogsView` 与 `NodesView` 的局域网设备、连接审计、订阅策略、AI/流媒体解锁弹窗拆分为 4 个高内聚子组件，单文件各缩减 ~480 行。
- 🚀 **v1.9.0 dae 核心能力深度补全（全链路无损配置 + 三态模式 + 设备管控 + 链式代理 + 真实解锁）**：
  - **无损配置往返与 DNS 防污染响应分流**：可视化表单全面保留 `include {}`、链式代理节点、组级高级字段（`tcp_check_url`/`check_interval`）、`dns.bind`、`dns.routing.response` 与行内注释；DNS 面板新增 `dns.bind` 及 `routing.response` 可视化防污染分流配置与一键预设。
  - **一键三态运行模式切换（规则分流 / 全局代理 / 全部直连）**：首页顶栏一键切换运行模式，切离规则模式前自动持久化原规则快照，支持随时无损一键还原；侧边栏在非规则模式下常驻醒目徽章提示。
  - **局域网设备命名与硬件 MAC 专属分流**：支持为局域网设备保存自定义备注与设备图标，优先按硬件 `mac('...')`（不受 DHCP 换 IP 影响）一键绑定直连 / 阻断 / 任意策略组或清除绑定。
  - **策略组复合过滤实时预览与可视化链式代理编辑器**：策略组支持「订阅 + 地区快捷标签 + 包含/排除关键词 + 一键剔除信息节点」复合过滤并**实时预览命中节点列表**；节点编辑弹窗新增可视化 **Chain Proxy (`hop1 -> hop2`)** 链式代理构建器。
  - **订阅拉取策略与安全自动更新**：支持自定义 `User-Agent`、指定代理/直连拉取订阅及定时自动刷新；自动更新内置双安全门禁（节点数 > 0 校验 + `dae validate` 预检），异常时自动中止重载并推送告警。
  - **AI / 流媒体真实端到端解锁检测**：节点管理页一键并行实测当前网关出口对 **Google / ChatGPT / Claude / YouTube / Netflix（完整库 vs 自制剧）** 的真实解锁状态、地区与延迟。
- 🧩 **v1.8.0 代码工程化深度瘦身与前端自动化测试**：
  - **巨石页面模块化拆解**：将 `ConfigView.vue`（原 8,076 行）按职责拆分为 12 个独立子组件与 composable（配置列表 / 全局参数 / 订阅 / 节点 / DNS / 策略组 / 分流规则 / CodeMirror 源码编辑器 / 编辑弹窗），主视图缩减 82.7%，并优化结构化配置优先渲染避免校验阻塞。
  - **样式体系全面收敛**：将按钮、弹窗、表单与卡片原语统一收敛至 `base.css`，清理冗余与过时主题覆盖；`ConfigView` 产物 CSS 直降 **69.1%**（76.1 kB → 23.5 kB），全站源码 CSS 行数压缩 **48.6%**（14,121 → 7,262 行）。
  - **后端核心按领域拆解**：将 `main.go` 与 `system_update.go` 拆分为 8 个高内聚短文件（`handlers_dashboard/config/settings.go` 与 `update_network/dae/rulelists.go`），保持全部 API 行为与竞态安全完全一致。
  - **前端 Vitest 单元测试接入 CI**：新增 `routingAnalyzer`、`apiClient` 与 `logHighlight`（XSS 转义高亮）共 16 项自动化单元测试，并纳入 GitHub Actions `ci.yml` 强制门禁。
- 🔔 **v1.7.0 运维闭环、24 小时流量与企业级安全加固**：
  - **多通道异常告警通知**：支持 Webhook / Telegram / Bark / 飞书机器人，内置后台健康巡检（`dae` 服务中断、30 秒安全应用自动回滚、订阅余量不足 / 临近到期），支持冷却去重与一键发送测试消息。
  - **整机快照一键导出与恢复**：将主配置、多方案归档与安全白名单元数据打包为 `.tar.gz` 整机快照（自动剔除登录凭据与 Session 密钥），恢复前自动防 tar-bomb 校验、执行 `dae validate` 预检并保留回滚备份。
  - **全链路交互式域名诊断抽屉**：通过 `⌘K` 全局命令面板或首页连通性栏一键呼出，串联展示「DNS + GeoIP 解析 → 命中分流规则 → 端到端 HTTP/TLS 探测」。
  - **物理网卡精准过滤与 24 小时持久化趋势**：默认剔除 `docker*`/`veth*`/`br-*`/`wg*`/`tailscale*` 等虚拟网卡并支持手动指定物理网卡；1 分钟降采样落盘 `data/traffic_24h.json`，重启后仍可查看完整 **24 小时** 流量曲线。
  - **原生 HTTPS/TLS、严格 CSP 与操作审计日志**：新增 `-tls-cert`/`-tls-key`（或环境变量 `DAE_TLS_CERT`/`DAE_TLS_KEY`）原生 TLS 1.2+ 与 HSTS 支持、全站严格 `Content-Security-Policy` 响应头，以及持久化 200 条管理员操作审计日志面板。
- 🎨 **v1.6.0 全栈体验与工程升级**：
  - **PWA & 移动端深度适配**：支持手机浏览器「添加到主屏幕」全屏模式与 iOS 安全区适配；节点列表、配置管理与分流规则在移动端自动切换为单手友好的双行卡片视图。
  - **前端性能瘦身**：`ConfigView` 异步懒加载 CodeMirror 6（首包 gzip 体积直降 75%）；实时日志引入零依赖虚拟滚动，统一 API 客户端提供 401 自动过期处理与短时 SWR 缓存。
  - **可观测性与安全闭环**：首页实时流量图支持 **1 / 5 / 15 分钟**时间窗切换与触屏十字准星，新增「局域网活跃设备与热门域名」概览；分流规则与配置编辑统一支持保存前结构化 Diff + `dae validate` 实时预检，配置列表支持一键克隆。
  - **CI 双端视觉回归门禁**：GitHub Actions 每次提交自动校验 V4 字体/色值 Token、`go test -race` 与移动端/PC 端无头 Chromium 双端零溢出回归。
- 🎨 **v1.5.0 紧凑极简控制台（V4 设计规范）**：参考 UniFi 管理后台重构全站界面，采用 56px 可折叠图标侧栏 + 48px 紧凑顶栏 + `⌘K` / `Ctrl+K` 全局命令面板；严格收敛为 5 档字号（`11–16px`）与 3 档字重，内置自托管离线 Inter + JetBrains Mono 字体子集，深/浅双主题 100% 由语义 CSS 变量驱动。

- 🚀 **单二进制嵌入架构 & Docker 部署**：基于 Go 标准库后端 + 嵌入式 Vue 3 单页前端，无外置依赖，支持单二进制 systemd 与官方 `Dockerfile` / `docker-compose.yml` 容器化部署。
- 🔐 **登录鉴权与局域网安全防护**：强制 HttpOnly Session Cookie 鉴权拦截所有管理 API，密码采用加盐迭代 HMAC-SHA256 哈希落盘（零明文存储），内置默认弱密码顶部提醒与 **仅允许局域网私网访问 (LAN-Only)** 一键开关。
- 🛡️ **30 秒防失联安全应用 & 一键安全直连**：保存并重载配置时可启用 30 秒倒计时确认机制，网络异常未确认则自动回滚旧备份；零可用节点冷启动时首页提供醒目引导与「一键安全直连」应急恢复。
- 🪄 **快速设置向导**：面向非专业用户的 4 步极简向导，智能推荐旁路由/单机网卡参数，支持机场订阅与节点链接一键解析导入，提供真实 TCP/HTTP 三色测速与一键应用归档。
- 📊 **实时网络流量大盘与真实连通性检测**：毫秒级上/下行实时速率流、动态速率折线图表，以及基于真实 TCP 握手与 HTTP 探测的连通性面板（绝不虚构任何延迟或在线状态）。
- 📝 **配置变更 Diff 预览与单条规则停用开关**：保存配置前支持逐行红绿 Diff 变更对比；分流规则引擎支持关键字检索、拖拽排序、规则遮蔽检测与单条规则临时停用/启用（以 `# [disabled]` 注释安全持久保留）。
- 🔍 **实时连接审计与一键快捷分流**：实时解析 `dae` 连接路由与 DNS 事件，支持按目标域名/来源 IP/出站策略筛选，并提供一键添加「直连 / 代理 / 阻断」快捷分流规则。
- 📡 **订阅流量余量监控与后台定时自动备份**：自动解析机场 `Subscription-Userinfo` 响应头，可视化展示已用/总流量进度条与到期时间；后台定时任务按设定周期自动备份配置并清理超出保留份数的旧备份。
- 🔄 **多源容灾在线升级与 daeX 自更新**：内置 DoH 防劫持解析与 GitHub API / 302 重定向 / 国内加速镜像多通道故障转移，支持 `dae` 主程序、`daeX` 控制台自更新与 `geoip.dat`/`geosite.dat` 规则库升级，具备 `.dgst` SHA-256 校验、ELF 自检自动回滚与 `.zip` 离线上传。
- 📱 **移动端响应式抽屉导航 & 双主题双语**：针对 `< 768px` 手机/平板屏幕适配侧边抽屉菜单，支持深色/浅色主题与 100% 中英双语切换。

---

## ⚡ 自动化安装与部署 (一键安装)

### 1. 在线交互式一键安装 (推荐)

在 Linux 服务器或 OpenWrt 路由器（需 root 权限）上执行以下单行命令，将自动启动 **5 步交互式配置向导**（自动识别 `systemd` / OpenWrt `procd`、架构、网卡与内存，并可一并安装 `dae` 核心与 Lite/Full 规则库；已安装主机自动进入 7 项维护菜单）：

```bash
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash
```

> **提示**：如需非交互式静默部署，可追加 `-s -- -y`；先预演检查可追加 `-s -- --dry-run -y`。

### 2. 自定义参数 / 静默安装

支持在安装命令后追加自定义参数（例如自定义端口、角色、低内存模式、规则库规格）：

```bash
# 静默安装：自定义端口 9091、旁路由模式、自动低内存优化、Lite 轻量规则库
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | sudo bash -s -- -y --port 9091 --role bypass --low-mem auto --geodata lite
```

### 3. 从源码目录就地安装

如果你已将本项目代码克隆至服务器，可直接执行根目录下的自动化脚本：

```bash
git clone https://github.com/flamegrain/daex.git /opt/daex
cd /opt/daex

# 执行自动化安装与服务注册
sudo ./install.sh install
```

### 4. Docker / Docker Compose 部署

项目根目录已内置多阶段构建的 [Dockerfile](Dockerfile) 与 [docker-compose.yml](docker-compose.yml)，支持以 `network_mode: host` 方式直接管理宿主机 `dae` 配置与日志：

```bash
git clone https://github.com/flamegrain/daex.git
cd daex

# 一键构建并后台启动容器
docker compose up -d --build

# 查看容器运行状态与日志
docker compose logs -f daex
```

或使用 `docker run` 手动运行：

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

> **挂载说明**：
> - `/usr/local/etc/dae`：宿主机 `dae` 配置文件、方案归档与 WebUI 账户数据目录
> - `/usr/local/share/dae`：`geoip.dat` / `geosite.dat` 规则库目录
> - `/usr/local/bin/dae`：供配置语法校验（`dae validate`）调用的只读二进制挂载
> - `/var/log/daex`：配置备份与日志快照持久化目录
> - 如需在容器内控制宿主机 `systemd` 重载 `dae` 服务，建议优先采用宿主机单二进制方式（方式 1/3）部署。

---

## 🛠️ 安装脚本参数与子命令

`install.sh` 提供了完备的日常运维子命令，方便管理员快速维护服务：

```bash
sudo ./install.sh [命令] [选项]
```

### 常用子命令

| 命令 | 说明 |
|---|---|
| `install` | 检查环境、安装程序并注册 systemd 服务（默认） |
| `doctor` / `check` | 系统运行环境与健康自检（内核、eBPF、配置语法、服务等） |
| `update` | 检查并拉取最新版本更新程序 |
| `restart` | 重启 daex 服务 |
| `status` | 查看当前 daex 服务运行状态与资源占用 |
| `logs` | 实时跟踪查看 daex 的 systemd 服务日志 |
| `stop` | 停止 daex 服务 |
| `start` | 启动 daex 服务 |
| `uninstall` | 安全卸载服务并清理二进制文件（默认保留用户配置） |

### 选项说明

| 参数选项 | 默认值 | 说明 |
|---|---|---|
| `--port <PORT>` | `9091` | WebUI 网页控制台监听端口 |
| `--host <HOST>` | `0.0.0.0` | WebUI 监听地址 |
| `--config <PATH>` | *自动探测* | dae 配置文件路径（如未指定则自动检测已有系统配置） |
| `--bin <PATH>` | `/usr/local/bin/dae` | dae 核心程序绝对路径 |
| `--service <NAME>` | `dae` | 底层管理的 dae 服务名称（兼容 systemd / procd） |
| `--role <ROLE>` | `bypass` | 部署角色（`bypass` 旁路由 / `router` 主路由 / `host` 本机） |
| `--low-mem <MODE>` | `auto` | 低内存模式（`auto` / `on` / `off`，内存 ≤ 384MB 自动开启） |
| `--geodata <PROFILE>` | `auto` | 规则库规格（`auto` / `lite` ~1.5MB / `full` ~28MB） |
| `--install-dae` | `false` | 同步下载并安装最新版 `dae` 核心与 GeoData |
| `--dry-run` | `false` | 仅预演探测与输出计划，不修改系统文件 |
| `--no-start` | `false` | 安装完成后不立即拉起服务 |
| `-y, --yes` | `false` | 非交互式静默安装 |

---

## 🔑 访问与初始登录

安装成功后，终端将输出欢迎信息面板：

- **控制台地址**：`http://<服务器IP>:9091`
- **默认用户名**：`admin`
- **默认登录密码**：`admin123`

> ⚠️ **安全建议**：首次登录后，请立即前往左侧导航栏 **「系统设置」** 页面修改默认登录密码。

---

## 🖥️ systemd 系统服务常用管理

daeX 默认注册为标准的 systemd 服务：`daex.service`。

```bash
# 查看服务运行状态
systemctl status daex

# 重启 WebUI 服务
systemctl restart daex

# 停止 WebUI 服务
systemctl stop daex

# 查看实时运行日志 (Follow)
journalctl -u daex -f

# 设置开机自启
systemctl enable daex
```

---

## ⚙️ 启动参数与环境变量

若需手动启动或在脚本中运行，可使用以下命令行选项或等价的环境变量：

| 启动标志 (Flag) | 环境变量 (ENV) | 默认值 | 作用说明 |
|---|---|---|---|
| `-listen` | `DAE_WEBUI_LISTEN` | `0.0.0.0:9091` | HTTP Web 监听地址与端口 |
| `-dae-config` | `DAE_CONFIG` | *(自动探测)* | 关联的 dae 配置文件路径 |
| `-dae-bin` | `DAE_BIN` | `/usr/local/bin/dae` | dae 核心程序执行路径 |
| `-dae-service` | `DAE_SERVICE` | `dae` | 底层由 systemd 托管的 dae 服务名称 |
| `-backup-dir` | `DAE_BACKUP_DIR` | `<config_dir>/backups` | 配置文件历史备份与快照目录 |
| `-allow-system-config` | *(仅命令行参数)* | `false` | 允许直接加载 `/etc/dae/` 或 `/usr/local/etc/dae/` 生产目录中的配置文件 |

---

## 🩺 系统自检与运行环境诊断 (Doctor)

dae 基于 Linux 内核 eBPF 技术，对操作系统内核版本、BPF 文件系统挂载及路由规则格式有特定要求。项目提供命令行与 Web 控制台双模自检诊断：

### 1. 命令行自检
```bash
sudo ./install.sh doctor
```

自检项目涵盖：
- ✅ **Linux 内核与架构**（要求 Linux 5.8+，推荐 5.15+）
- ✅ **eBPF 文件系统**（验证 `/sys/fs/bpf` 挂载状态）
- ✅ **systemd 服务管理器**（运行模式与服务就绪度）
- ✅ **dae 核心主程序**（二进制执行权限与版本）
- ✅ **dae 配置文件语法**（自动调用 `dae validate -c` 检测合法性）
- ✅ **路由规则库资源**（检查 `geosite.dat` 与 `geoip.dat` 完整性）
- ✅ **daeX 服务运行状态**（systemd 活跃度与 HTTP 端口监听）
- ✅ **配置安全权限**（验证敏感配置文件权限是否符合 `0600`）

---

## 💻 开发者指南 (从源码编译)

### 前置环境需求
- **Go** >= 1.22 (推荐 1.24+)
- **Node.js** >= 18.x
- **pnpm** >= 8.x

### 1. 本地编译
```bash
# 1. 编译前端
cd frontend
pnpm install --frozen-lockfile
pnpm build

# 2. 编译后端并生成二进制 (输出到 bin/daex)
cd ../backend
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(date +%Y%m%d-%H%M)" -o ../bin/daex .
```

---

## 🔒 数据安全与最佳实践

1. **配置文件权限保护**：所有生成的 dae 配置文件与备份均自动受 `0600` 严格文件权限保护，避免非特权用户读取代理凭证。
2. **反向代理与 HTTPS**：推荐配合 Nginx / Caddy 等反向代理工具配置 SSL/TLS 证书，开启 HTTPS 加密访问面板。
3. **安全审计日志**：重要配置修改及版本切换均在备份目录下保留历史快照，支持一键回滚。

---

## 🤝 商业支持、硬件 OEM 预装与团队版合作

daeX 核心控制台永久基于 **MIT 协议开源免费**，个人用户与开发者可直接免费使用全部功能。

如果你是以下团队或厂商，欢迎联系定制与商业化合作：
- **软路由 / 迷你主机硬件厂商（OEM / 白标预装）**：提供 N100 / ARM64 出厂预装镜像集成、品牌视觉白标与长期内核兼容支持；
- **AI 研发工作室 / 跨境运营团队**：需要多台软路由集中管控面板、团队级出口合规审计报表、专属告警通道与私有化部署支持。

👉 **[提交商业 / OEM 合作咨询（GitHub Issue）](https://github.com/flamegrain/daex/issues/new?title=%5BCommercial%2FOEM%5D+)**

---

## 📄 开源许可证

本项目基于 [MIT License](LICENSE) 协议开源。
