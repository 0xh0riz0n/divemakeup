<div align="center">

<p>
  <a href="./README.md">English</a> · <strong>简体中文</strong>
</p>

<p>
  <img src="./docs/assets/readme/zh/hero.svg" width="100%" alt="Dive Makeup — 开源跨平台 Skydive 替代方案，100% 原生 Go 实时屏幕教学伙伴与可控 AI 桌面协作引擎" />
</p>

<p>
  <strong>开源跨平台 Skydive 替代方案（Skydive Alternative）</strong>——100% 纯 Go + MyGo 原生 GPU 实时屏幕教学伙伴与可控 AI 桌面协作引擎，原生支持 macOS 14+、Windows 10/11 与 Linux。
</p>

<p>
  <a href="https://dive.makeup"><img src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-dive.makeup-2563EB?style=flat&labelColor=E8F3FF" alt="官网 dive.makeup" /></a>
  <a href="https://github.com/web-casa/divemakeup/releases"><img src="https://img.shields.io/github/v/release/web-casa/divemakeup?style=flat&label=Release&labelColor=E8F3FF&color=2563EB" alt="最新版本" /></a>
  <a href="https://github.com/web-casa/divemakeup/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/web-casa/divemakeup/ci.yml?branch=main&style=flat&label=CI&labelColor=E8F3FF&color=059669" alt="CI 状态" /></a>
  <a href="./go.mod"><img src="https://img.shields.io/badge/Go-1.27.5%20%C2%B7%20CGO%3D0-0284C7?style=flat&labelColor=E8F3FF" alt="Go 1.27.5 CGO=0" /></a>
  <a href="./docs/adr/0002-m1-readonly-boundaries.md"><img src="https://img.shields.io/badge/%E9%BB%98%E8%AE%A4%E6%A8%A1%E5%BC%8F-M1%20%E5%8F%AA%E8%AF%BB%E6%95%99%E5%AD%A6-059669?style=flat&labelColor=ECFDF5" alt="默认 M1 只读教学" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/License-Apache--2.0-4F46E5?style=flat&labelColor=EEF2FF" alt="Apache-2.0 协议" /></a>
</p>

<p>
  <a href="#为什么选择-dive-makeup-作为-skydive-开源替代">Skydive 替代对比</a> ·
  <a href="#下载与平台支持">下载安装</a> ·
  <a href="#四步人机协同闭环">工作原理</a> ·
  <a href="#快速上手">快速上手</a> ·
  <a href="#多进程纵深隔离架构">架构与安全</a> ·
  <a href="#质量保障模糊测试与真机-e2e">质量与验证</a> ·
  <a href="#架构决策与合规文档">合规文档</a>
</p>

</div>

---

## 为什么选择 Dive Makeup 作为 Skydive 开源替代？

如果您喜欢 **OpenAI Skydive** 的实时屏幕画圈指引与语音桌面协作体验，但希望在 **Windows 10/11**、**macOS 14+** 上开箱使用，或者需要 **完全开源可审计**、**自带 API Key（BYOK）自由选模型**，**Dive Makeup** 正是为此洁净室从零打造的 **Skydive 开源替代方案**：

| 对比维度 | OpenAI Skydive（闭源商业版） | Dive Makeup（开源跨平台替代方案） |
| :--- | :--- | :--- |
| **系统支持** | 首发仅限 macOS 26+ | **macOS 14+ (`arm64`/`amd64`)**、**Windows 10/11 (`amd64`/`arm64`)**、**Linux Preview** |
| **开源与架构** | ChatGPT 内嵌闭源客户端 | **100% 洁净室 Apache-2.0** 纯 Go + MyGo 原生 GPU（约 30 MB 内存） |
| **模型与费用** | 绑定 ChatGPT Pro / Business Premium | **三层 BYOK 模型自由组合** — 实时对话（通义千问、Gemini Live、OpenAI Realtime、自定义）、决策模型（本地规则/Gemini Decision 2/Cloudflare Clef/Flash）、通用大模型（DeepSeek/OpenAI/Claude/Ollama） |
| **默认权限边界** | 默认高权限桌面控制 | **M1 默认只读教学**（编译期零写入依赖，显式二次确认后按需开启 M1.5 受控执行） |
| **开放 Agent 生态** | 封闭运行时 | 内置官方 **Go MCP SDK (`stdio`)**，直连 Claude Desktop / Cursor / Codex，自带 SQLite WAL 与沙盒 VFS |

---

## 为什么选择 Dive Makeup？

许多桌面 AI Agent 要么捆绑笨重的 Electron/WebView，要么一上来就盲目接管用户的鼠标和键盘。**Dive Makeup** 采用 **100% 纯 Go + MyGo 原生 GPU 界面** 洁净室自研：默认作为极轻量、零误触的 **实时屏幕只读教学伙伴** 运行，仅在您显式二次确认后才按需开启受控执行能力。

| 核心特性 | 带来的真实体验 |
| :--- | :--- |
| **~30 MB 原生 GPU** | 基于 `github.com/egoist/mygo` Signals 响应式原生架构，零 Electron、零 WebView；秒级启动，支持真 `Alpha == 0` 透明点击穿透标注与高分屏清晰渲染。 |
| **M1 默认只读隔离** | 默认界面 `cmd/dive` 在编译层面 **零链接** 任何系统写入、Broker、键鼠注入或 SQLite 依赖，由跨 4 大目标架构的 CI AST 白名单门禁持续把关。 |
| **物理键鼠随时接管** | 双击 `Esc`、点击悬浮条“停止”按钮，或直接触碰物理鼠标/键盘，立即撤销当前执行租约、清空标注并由看门狗 `dive-supervisor` 兜底释放按住的按键，杜绝卡键。 |
| **开放 BYOK、8 语言与 MCP** | 内置实时对话 / L1 决策模型 / L3 通用大模型（DeepSeek/Claude/Ollama）三层配置与一键连通性测试，支持 8 种语言及跟随系统语言自动切换，并通过官方 Go MCP SDK（`stdio`）一键接入 Claude Desktop、Cursor 或 Codex。 |

---

## 四步人机协同闭环

<p align="center">
  <img src="./docs/assets/readme/zh/workflow.svg" width="100%" alt="Dive Makeup 四步人机协同闭环：隐私边界观察、透明画圈指引、隔离审批执行、随时物理接管" />
</p>

- **系统级自画面排除，零自污染**：在 macOS 使用 `SCContentFilter`、在 Windows 使用 `WDA_EXCLUDEFROMCAPTURE` 精确排除自身悬浮条与标注窗，并配合区域遮蔽兜底与自污染自动检测，避免模型“看见自己画的圈”陷入死循环。
- **隐私安全硬下限**：前台切换至密码管理器、系统认证窗、安全输入（SecureInput）、锁屏或受保护终端时自动暂停或遮蔽采集。
- **内置离线沙盒与原生 GPU 回放**：无需 API Key 即可在 3 套内置离线练习工作区体验实时画圈指引，并可在 100% 原生 GPU 时间轴中逐帧回放任务过程。

---

## 下载与平台支持

前往 **[GitHub Releases](https://github.com/web-casa/divemakeup/releases)** 下载对应系统的预编译安装包：

| 操作系统 | 支持架构 | 发布产物 | 支持状态 |
| :--- | :--- | :--- | :--- |
| **macOS 14+** | `arm64`, `amd64` | `.dmg`、`.app.tar.gz` | **完整原生支持** — ScreenCaptureKit、CoreGraphics、AudioCapture、CGEventTap；正式发布流水线已启用 Apple Developer ID 签名与官方公证 |
| **Windows 10/11** | `amd64`, `arm64` | `.msix`、`-portable.zip` | **完整原生支持** — DXGI 桌面采集、`WDA` 窗口排除、`SendInput`、底层物理键鼠抢占钩子 |
| **Linux** | `amd64`, `arm64` | `-preview.tar.gz`、`.deb`、`.rpm` | **Preview 预览版** — MyGo GTK4/Vulkan 原生界面、3 套离线沙盒、Replay 回放、SQLite/VFS、`SO_PEERCRED` IPC 与 MCP stdio（原生 PipeWire/X11 采集与键鼠执行在 M4 前默认安全关闭） |

---

## 快速上手

### 1. 本地编译与启动

环境要求：**Go 1.27.5**（`GOTOOLCHAIN=local`）。请始终通过统一入口 `dive-launcher` 启动，它会按最小权限原则默认仅拉起只读教学界面：

```bash
# 编译全部 7 个兄弟进程二进制
go build -o bin/ ./cmd/...

# 启动 Dive Makeup（默认进入 M1 只读教学模式；支持 --lang zh / --lang en）
./bin/dive-launcher --lang zh
```

### 2. 离线体检、零网络评测与 MCP 配置

```bash
# 运行离线只读健康体检（零网络访问，绝不输出任何凭据）
./bin/dive-launcher --doctor

# 运行零网络确定性评测套件（3 套沙盒 + DSL 解析 + L0 决策规则）
./bin/dive-launcher --eval

# 输出可直接粘贴至 Claude Desktop / Cursor / Codex 的 MCP stdio 配置 JSON
./bin/dive-launcher --print-mcp-config
```

<details>
<summary><strong>开发者完整门禁校验与本地打包命令</strong></summary>

```bash
# 运行全部 CI 安全与跨平台门禁（Zero-MyGo、ADR-0002/0004 白名单、AST 门禁 2b–2e、
# 7 二进制 × 4 架构 CGO_ENABLED=0 交叉编译、全量单测、CGO_ENABLED=1 -race、go vet）
./scripts/check_gates.sh

# 本地构建可复现桌面安装包
VERSION=0.2.5 ARCH=arm64 ./scripts/package_macos.sh
VERSION=0.2.5 ARCH=amd64 ./scripts/package_windows.sh
VERSION=0.2.5 ARCH=amd64 ./scripts/package_linux.sh
```

</details>

---

## 多进程纵深隔离架构

Dive Makeup 将 MyGo 原生 GPU 界面层与 **零 MyGo 纯 Go 核心引擎** 彻底解耦（覆盖 `darwin/arm64`、`darwin/amd64`、`windows/amd64`、`windows/arm64` 的 `CGO_ENABLED=0` 构建）。即便 UI 层未来替换或遭遇异常，写操作权限仍严格封锁在操作系统级身份校验 + HMAC 认证 IPC 与独立审批进程之后。

<p align="center">
  <img src="./docs/assets/readme/zh/architecture.svg" width="100%" alt="Dive Makeup 多进程纵深安全隔离架构图：涵盖 dive-launcher、只读 dive UI、M1.5 受控执行平面与 M2/M3 开放式 Harness" />
</p>

| 二进制进程 | 核心职责 | 硬性安全隔离门禁 |
| :--- | :--- | :--- |
| `cmd/dive-launcher` | `.app` / MSIX 唯一用户入口、模式编排器、`--mcp-stdio`、`--print-mcp-config`、`--doctor`、`--eval` | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store/SQLite（Gate 2e） |
| `cmd/dive` | 原生 GPU 只读教学界面、Onboarding、设置、悬浮条模式切换、原生 Replay 回放 | ADR-0002/0004 白名单、AST 门禁 2b–2d + `uiclient-readonly`、零写入/存储/直连 IPC |
| `cmd/dive-broker` | 会话唯一 `SafetyBroker`、OS 身份 + HMAC-SHA256 双向认证 AF_UNIX IPC、OS 执行器、SQLite 单写者 | 零 MyGo（Gate 1）、未就绪接管监听与目标校验前拒绝启动写入、继承 stdin 管道握手 |
| `cmd/dive-approval` | 极简常驻独立交互审批窗（强制武装后的全新鼠标按压释放手势，屏蔽键盘回车误触） | 严禁链接 DSL/UI/`uiclient`/launcher/Broker/Executor/Store（Gate 3） |
| `cmd/dive-supervisor` | Broker 看门狗与崩溃兜底 `InputLedger` 按键释放器（独立于 Windows Job Object） | 零 MyGo（Gate 1） |
| `cmd/dive-runtime` | 双引擎提议器（实时教学 + OpenAI/Anthropic 兼容经典规划器、L0–L3 分层决策与后置校验） | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store（Gate 2e） |
| `cmd/dive-mcp` | 官方 Go MCP SDK（`stdio`）服务，向外部 Coding Agent 暴露受控桌面工具 | 零 MyGo（Gate 1）、严禁链接 Broker/Executor/Store（Gate 2e）、stdout 纯净 JSON-RPC |

<details>
<summary><strong>展开查看：M1 / M1.5 / M2 / M3 安全与持久化边界细则</strong></summary>

- **统一启动器（[ADR-0004](docs/adr/0004-unified-launcher-roleui-ipc.md)）**：启动默认仅运行只读 `cmd/dive`（不触发辅助功能或输入监控权限弹窗）；仅在用户在界面内显式二次确认后，才通过继承 `stdin` 管道启动 `dive-broker`、`cmd/dive-approval` 与 `dive-supervisor`；`--mcp-stdio` 采用动态按需授权，不落盘静态票据文件。
- **M1 只读教学（[ADR-0002](docs/adr/0002-m1-readonly-boundaries.md)）**：绝不直接导入 `internal/ipc`，所有只读 `RoleUI` 通信严格收口至经 AST 审计的 `internal/uiclient`；仅申请“屏幕录制”与可选“麦克风”。
- **M1.5 受控执行（[ADR-0003](docs/adr/0003-m15-controlled-execution.md)）**：审批挑战 `ApprovalChallenge` 与 `ChallengeNonce` 严格限定在 `SafetyBroker` 与 `cmd/dive-approval` 之间；提供零 CGO 的 macOS CoreGraphics 与 Windows `SendInput` 执行器；内置 L0–L3 分层决策引擎（`gemini-decision-2`、Cloudflare `clef-flash`、OpenCode Go `deepseek-v4.1-flash`）。
- **M2/M3 持久化与开放 Harness（`internal/store`、`internal/engine/classic`、`internal/mcpserver`）**：由 `dive-broker` 独享单写者纯 Go SQLite WAL（`modernc.org/sqlite`，`synchronous=FULL`、`foreign_keys=ON`、`>= 3.51.3` 版本守卫）；支持带主体 ACL 的沙盒 Markdown VFS（`notes.md`、`memory.md`、`preferences.md`、`shared/memory.md`、`task<N>/notes.md`）。

</details>

---

## 质量保障、模糊测试与真机 E2E

Dive Makeup 结合了 Go 原生模糊测试、微基准测试、防漏跑视觉清单门禁与真实桌面操作系统 E2E 自动化验证：

```bash
# 针对 6 大核心包执行 Go 原生模糊测试（dsl、ipc、domain、privacy、realtime/{qwen,gemini}、store）
make fuzz FUZZ_TIME=10s

# 运行核心路径微基准测试（DSL 解析、HMAC IPC 帧编码、多屏旋转坐标变换、1080p 自污染扫描）
make bench

# 运行离线视觉回归套件并强制校验防漏跑清单（78/78 用例全部计入且不可静默跳过）
make visual-offline
```

真机桌面级自动化验收详情（包含 Windows 11 `pywinauto` UIA + 透明穿透 + 强杀 Broker 恢复、macOS `CGWindow`/`AXUIElement` + 密码管理器隐私对抗、以及独立 `@midscene/computer` 黑盒 AI 体验探索）请参见 **[`qa/README.md`](qa/README.md)**。

---

## 架构决策与合规文档

Dive Makeup 为 **100% 洁净室（Clean-Room）** Apache-2.0 开源实现，不含任何 AGPL、GPL、未授权或闭源商业代码及素材。

- [Glacier 陶瓷与液态玻璃界面设计规范](docs/DESIGN.md)
- [产品演进路线图 Roadmap（`v0.2.5` – `v0.4.0`）](docs/ROADMAP.md)
- [ADR-0001：架构基线](docs/adr/0001-architecture-baseline.md)
- [ADR-0002：M1 只读隔离边界](docs/adr/0002-m1-readonly-boundaries.md)
- [ADR-0003：M1.5 受控执行与 SafetyBroker](docs/adr/0003-m15-controlled-execution.md)
- [ADR-0004：统一多进程启动器与只读 RoleUI IPC](docs/adr/0004-unified-launcher-roleui-ipc.md)
- [Clean-Room 来源与合规声明](docs/CLEANROOM.md)
- [Microsoft Store 7.20 合规披露草案](docs/compliance/ms-store-7.20-draft.md)
- [Apache-2.0 开源协议](LICENSE)

> **商标与独立性声明**：*Skydive* 与 *ChatGPT* 为 OpenAI 旗下产品/商标。**Dive Makeup** 是一款独立研发、100% 洁净室 Apache-2.0 开源的 Skydive 替代项目，与 OpenAI 无任何隶属、赞助或背书关系。
