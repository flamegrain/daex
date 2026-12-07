# daeX v2.3.0 — X (Twitter) 发布与推广执行手册 (Launch Kit)

> **定位声明**：daeX 是一款完全开源（MIT）的 **Linux eBPF 透明网关控制台与 AI 出口风控治理工具**。所有对外传播均聚焦软件工程能力、eBPF 内核效率、IP 纯净度评估与账号合规稳定性治理，不推荐、不涉及、不贩卖任何节点或代理服务商。

---

## 1. 视觉资产清单与 3 分钟上线配置

所有视觉物料均已按 `@2x Retina` 规范生成并完成 100% 隐私脱敏（仅使用 RFC 5737 测试网段 `203.0.113.x` / `198.51.100.x`）：

| 用途 | 文件路径 | 尺寸 | 操作步骤 |
|---|---|---|---|
| **GitHub Social Preview** | `docs/promo/github-social-preview.png` | `1280×640 @2x` | GitHub 仓库 → **Settings** → **General** → **Social preview** → **Edit** → Upload image |
| **X (Twitter) 主页横幅** | `docs/promo/twitter-banner.png` | `1500×500 @2x` | X 个人资料 → **Edit profile** → 上传 Header（已预留左下角头像安全区） |
| **X 首发中文主图** | `docs/promo/twitter-launch-card-zh.png` | `1200×675 @2x` | 首发中文主帖配图（16:9，信息流免裁剪） |
| **X 首发英文主图** | `docs/promo/twitter-launch-card-en.png` | `1200×675 @2x` | 首发英文主帖配图（16:9，面向 r/selfhosted & 国际开发者） |
| **功能拆解高清截图（中/英）** | `docs/screenshots/` & `docs/screenshots/en/` | `1440×900 @2x` | 包含 Dashboard、Claude 6 维风控、IP 纯净度、节点测速、Kill-Switch、30 天 SLA、设备管理、新手友好调优弹窗共 8 张 |

### X 账号资料模板 (Bio)

- **中文版**：
  > 开源 Linux eBPF 透明网关控制台 **daeX** 作者 | 6.8MB 单二进制 · IP 纯净度评分 · Claude/AI 防封护盾 · Fail-Closed Kill-Switch | Build in Public → github.com/flamegrain/daex
- **English**：
  > Building **daeX** — Open-source Linux eBPF transparent gateway console (6.8MB Go binary) | CleanIP-grade purity scoring, Claude/AI anti-ban hardening & fail-closed Kill-Switch → github.com/flamegrain/daex

---

## 2. Launch Day 首发推文串（可直接复制发布）

> **X 算法铁律**：主帖（1/N）**绝对不放外链**（避免被限流），把 GitHub 链接和单行安装命令放在 **2/N（首条自回复）**；主帖配图用 `twitter-launch-card-zh.png`（或 35 秒录屏视频）。

### 🇨🇳 中文首发 Thread（推荐发布时间：工作日 20:30–22:00 UTC+8）

#### 1/5（主帖 · 配图：`docs/promo/twitter-launch-card-zh.png`）
```text
用 Claude / Claude Code 最头疼的不是额度，而是莫名其妙被风控封号。

过去几周，我把基于 Linux eBPF 内核的开源软路由控制台 daeX 升级到了 v2.3.0 —— 专门给软路由、HomeLab 和 AI 开发者装上一套「内核级防封护盾」：

✅ 0–100 纯净 IP 体检（原生/广播血统 + 6 大 DNSBL + BGP RPKI + 可选 BYOK 商业欺诈分）
✅ Claude / Claude Code 6 维风控体检 + 一键安全加固（专治 platform.claude.com OAuth 刷新分叉、锁 fixed(0)、禁 UDP/443 QUIC）
✅ 严格防封熔断（Strict Kill-Switch）：出口 IP 漂移或掉进受限区，自动阻断受保护设备并踢断旧会话，一键无损恢复
✅ 深度落地扫真 IP + 30 天节点 SLA 报表导出
✅ 纯 Go + Vue 3 单二进制，常驻内存 6.8MB，MIT 完全开源

下面 3 条拆解每个核心机制 👇
```

#### 2/5（首条回复 · 放 GitHub 链接 + 一行安装命令）
```text
项目开源地址（MIT）：
https://github.com/flamegrain/daex

Debian / Ubuntu / PVE LXC / N100 / 树莓派一行安装：
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | bash

也支持 Docker Compose，以及 Clash / sing-box / Surge / V2Ray 配置一键无损导入转 dae。如果对你有帮助，欢迎点个 Star ⭐
```

#### 3/5（痛点拆解 · 配图：`docs/screenshots/guard-ai-risk.png`）
```text
为什么很多人的 Claude Code 用着用着就触发风控？

实测最常见的 3 个隐蔽雷区：
1️⃣ 只给 claude.ai 配了规则，漏掉了 platform.claude.com（OAuth 令牌刷新走了另一条线路，瞬间双 IP 分叉）
2️⃣ AI 策略组开着自动测速轮询，对话中途出口 IP 跨区跳变
3️⃣ Anthropic UDP/443 (QUIC) 在弱网下丢包断流或绕过分流

在 daeX「IP 与 AI 风控」里点一次扫描就能把这 6 个维度全部打分查清，勾选后一键原子加固（自动 dae validate 校验 + 备份 + 重载）。
```

#### 4/5（硬核护城河 · 配图：`docs/screenshots/guard-patrol.png` 和 `docs/screenshots/guard-history.png`）
```text
静态体检只是第一步，真正防翻车的是「后台巡检 + Fail-Closed 熔断」：

• 在设备管理里把你的工作站 / MacBook 标为「防封保护设备」
• 定时巡检一旦发现出口 IP 漂移到受限地区，或纯净度跌破阈值：
  → 自动切入严格熔断，阻断受保护设备与 AI 核心域名，并调 conntrack 踢断旧连接
  → 保留原策略快照，修好节点后一键无损恢复

同时无外置数据库记录 30 天出口 IP 变更史与节点 P95 / 晚高峰 SLA，可一键导出 CSV。
```

#### 5/5（新手友好 + 互动收尾 · 配图：`docs/screenshots/advanced-modal.png`）
```text
这次也把「高级全局参数 & DNS 防污染」做了彻底的新手友好重构：
不再面对一堆冷冰冰的 dae 底层字段，直接提供 3 套场景一键预设（日常稳定 / Claude & AI 防封 / 高速低延迟）+ 大白话说明 + 输入格式即时校验。

你平时用软路由跑 Claude Code / AI 开发踩过哪些网络坑？或者最希望 daeX 下一个版本加上什么功能？评论区聊聊，高票需求直接进下周迭代 👇
```

---

### 🌍 English Launch Thread（Recommended: Tue–Thu 09:00–11:00 US Eastern）

#### 1/4（Main Tweet · Attach `docs/promo/twitter-launch-card-en.png`）
```text
I built daeX — an open-source Linux eBPF transparent gateway console (single Go binary, 6.8MB RAM) with a built-in CleanIP-grade IP Purity Engine & Claude / AI Anti-Ban Guard.

What ships in v2.3.0 (MIT):
• 0–100 IP Purity scoring (Native vs Broadcast, 6x DNSBL, BGP RPKI + optional BYOK AbuseIPDB / IPInfo / IPQS)
• 6-pillar Claude / Claude Code risk audit + 1-click hardening (catches platform.claude.com OAuth splits, pins fixed(0), blocks UDP/443 QUIC)
• Strict Fail-Closed Kill-Switch: blocks protected LAN devices & kills conntrack flows on IP/region drift, with lossless 1-click restore
• E2E landing-IP probe + 30-day Node SLA & CSV reports
• Lossless Clash / sing-box / Surge → dae converter

Repo & 1-line install below 👇
```

#### 2/4（First Reply · GitHub Link）
```text
GitHub (MIT, x86_64 & ARM64, 6 languages built-in):
https://github.com/flamegrain/daex

1-line install on Debian / Ubuntu / Proxmox LXC / Raspberry Pi:
curl -fsSL https://raw.githubusercontent.com/flamegrain/daex/master/install.sh | bash

Zero external database, zero Node.js runtime — everything (Vue 3 UI + Go backend) compiles into one static binary.
```

#### 3/4（Technical Deep-Dive · Attach `docs/screenshots/en/guard-ai-risk.png` & `docs/screenshots/en/guard-history.png`）
```text
Why we added a dedicated 6-pillar audit for Claude / Claude Code:

Most users route claude.ai and api.anthropic.com, but miss platform.claude.com (OAuth token refresh) or leave load-balancing enabled on their AI group — silently splitting one coding session across two egress IPs.

daeX checks live egress consistency across all 6 domains, verifies DNS/IPv6 leak safety, and applies validated fixes atomically.
```

#### 4/4（Engagement CTA · Attach `docs/screenshots/en/devices.png`）
```text
Pair it with per-device LAN policy control (hardware MAC rules + live conntrack traffic) and mark your dev workstation as Kill-Switch Protected.

Would love feedback from the #SelfHosted, #HomeLab, and #Linux networking crowd — what telemetry or gateway guardrail would you want next?
```

---

## 3. 35 秒演示视频录屏分镜脚本（高完播率黄金节奏）

> 建议使用 OBS / Screen Studio 录制 `1920×1080 60fps` 无声视频（带局部放大特写），导出 MP4 后直接上传至 X 主帖，或配轻节奏 Lo-Fi 背景音。**录屏前务必确认页面已处于隐私脱敏/Mock 模式或使用测试节点。**

| 时间轴 | 画面内容 | 字幕大字（屏幕底部居中） |
|---|---|---|
| **00–04s** | 首页 Dashboard：实时流量双曲线跳动，鼠标悬停在顶部 `A+ 94` 绿色纯净度徽章上并点击进入 `#/guard` | `6.8MB 单二进制 Linux eBPF 软路由控制台` |
| **04–12s** | `#/guard` AI/Claude 风控页：展示 6 维进度条（96/100），右侧勾选 4 项加固项，点击「一键加固并重载」 | `专治 Claude Code OAuth 分叉 · 一键锁 fixed(0) + 禁 QUIC` |
| **12–20s** | 切换「纯净 IP 体检」→「节点测速打分」：展示原生/住宅标签、6 大 DNSBL 全绿、深度落地真 IP 评分与「一键生成 Top-3 纯净 AI 组」 | `CleanIP 级 0–100 体检 · 穿透测真实落地 IP` |
| **20–28s** | 切换「定时巡检与熔断」→「30 天历史与 SLA」：高亮受保护设备清单、Strict Kill-Switch 开关、30 天双曲线 SVG 趋势与导出 CSV | `IP 漂移自动熔断断流 · 30 天节点 SLA 报表` |
| **28–35s** | 切黑底终屏卡（`twitter-launch-card-zh.png`），叠加一行安装命令与 GitHub 地址 | `MIT 开源免费 · github.com/flamegrain/daex` |

---

## 4. 前两周内容排期表 (Week 1–2 Content Calendar)

发布节奏：**每周 3 篇高质量原创**（周二干货长文 / 周四实机短视频 / 周日 Build-in-Public 或互动投票）+ 每天 15 分钟在 `#ClaudeCode`、`#SelfHosted`、`#HomeLab`、`#eBPF`、`#OpenWrt` 话题下提供有价值的技术评论。

| 日期 | 内容类型 | 标题 / 切入角度 | 配图素材 |
|---|---|---|---|
| **Day 1（首发）** | 首发 Thread（中 + 英） | daeX v2.3.0 开源发布：Linux eBPF 透明网关 + AI 防封护盾 | `twitter-launch-card-zh.png` / `-en.png` |
| **Day 3** | 干货技术长帖 | 《为什么你的 Claude Code 老被风控？抓包复盘 `platform.claude.com` OAuth 分叉与 QUIC 陷阱》——讲透 4 个排查步骤，文末自然提“已把整套检测做成开源工具 daeX” | `docs/screenshots/guard-ai-risk.png` |
| **Day 5** | 15 秒实操短贴 | 演示「设备管理 ↔ Strict Kill-Switch 双向联动」：只锁工作站，不影响客厅 Apple TV 和 PS5 | `docs/screenshots/devices.png` + `guard-patrol.png` |
| **Day 8** | Build-in-Public 对比帖 | “有用户吐槽我的高级参数弹窗对非专业用户太不友好——于是我花了一晚上把它彻底重做”：放旧版 vs 新版对比图（3 套场景预设 + 实时格式纠错） | `docs/screenshots/advanced-modal.png` |
| **Day 10** | 性能与架构科普 | 《为什么我放弃 Node.js + Docker 全家桶，用 Go stdlib + Vue 3 写了一个 6.8MB 内存的软路由面板？》附 `systemd` 内存实测截图 | `docs/screenshots/dashboard.png` |
| **Day 12** | 互动投票贴 | 投票：「你最希望软路由 AI 防封控制台下个版本优先做哪个？」① 多网关集中管理 ② 微信/钉钉告警 ③ 家庭宽带双线容灾 ④ 商业版托管规则库 | 无图（纯 Poll 互动率更高） |

---

## 5. 评论区合规边界与商业线索承接话术

1. **有人问“推荐什么纯净住宅节点/机场”时（严守合规红线）**：
   > 抱歉不推荐任何节点或服务商哈，daeX 只做开源的中立网关软件与本地检测工具。你可以用面板里的「纯净 IP 体检」和「深度落地扫描」自己验证手上已有线路的原生属性和 DNSBL 清白度。
2. **有人问“有没有预装硬件盒子 / 企业版 / OEM 定制”时（转化商业线索）**：
   > 目前核心版 100% MIT 开源免费。如果你是软路由硬件厂商（OEM 预装）、跨境团队或 AI 工作室，需要多节点集中管控 / 白标定制 / 长期 SLA 支持，欢迎在 GitHub 提一个 `[Commercial/OEM]` Issue 或直接 X 私信聊聊具体场景！
