# Shande Switch — 产品级技术架构与实施计划 (v2)

> 定位：**可对外推荐、开箱即用的全能双 IDE 插件（VS Code + PyCharm）**。
> 面向 **Claude Code、Codex 及自研项目 API 调用**，整合多渠道非官方/中转与官方 API，支持项目级隔离分配、跨协议转译、故障转移，以及 DevTools 级的 Token 与 Agent 会话深度观测。

---

## 1. 整体架构设计

采用 **「零依赖单实例 Go Core 守护进程 + 嵌入式共享 Web UI + 双端薄壳 IDE 插件（内嵌 + 一键大屏 + 优雅降级）」** 的 Monorepo 架构。

```mermaid
flowchart TD
    subgraph Clients["客户端来源"]
        CC["Claude Code CLI<br/>(Anthropic /v1/messages)"]
        CX["Codex CLI<br/>(OpenAI /v1/responses)"]
        APP["自研项目 / Python 脚本<br/>(OpenAI & Anthropic SDK)"]
    end

    subgraph IDEs["双端薄壳 IDE 插件"]
        VSC["VS Code 插件 (TypeScript)<br/>StatusBar · QuickPick · 终端Env注入 · Webview"]
        PC["PyCharm 插件 (Kotlin)<br/>StatusBar · Action · 终端Env注入 · JCEF/降级Swing"]
        BR["独立浏览器全屏 DevTools<br/>(一键弹出 · 脱离 IDE 亦可用)"]
    end

    subgraph Core["shande-core (Go 单一静态二进制 · 零外部依赖)"]
        API["管理 REST API + WebSocket 实时流<br/>go:embed 共享 React UI (中英双语)"]
        GW["零延迟流式反向代理网关<br/>127.0.0.1:18765"]
        TRANS["协议适配器 & 跨协议转译层<br/>Anthropic ↔ OpenAI Chat / Responses"]
        RT["路由与分配引擎<br/>项目Profile · 模型映射 · 权重 · Failover · 预算"]
        INS["SSE 解析 + Session 聚合 + 上下文拆解器<br/>Token/缓存/思考/区块占比/上下文膨胀曲线"]
        DB[("SQLite WAL (纯 Go)<br/>Session · Request Meta · Gzip 报文日志")]
        SYNC["配置发现/导入/同步与快照回滚<br/>~/.claude · ~/.codex · .env"]
    end

    subgraph Upstreams["多 API 上游通道 (官方 / 中转站 / 自建)"]
        P1["Provider A (Anthropic 中转)"]
        P2["Provider B (OpenAI/Codex 中转)"]
        P3["Provider C (DeepSeek / 备用 / Ollama)"]
    end

    CC --> GW
    CX --> GW
    APP --> GW

    VSC <--> API
    PC <--> API
    BR <--> API
    GW --> RT --> TRANS --> P1 & P2 & P3
    GW -. 零延迟流式 Tee .-> INS --> DB
    API --> DB
    API --> SYNC
```

### 产品级核心原则
1. **零环境依赖**：Core 使用纯 Go（`modernc.org/sqlite`，零 CGO）编译为单一静态二进制，用户安装插件后无需安装 Python/Node/Go。
2. **双体验 + 永不崩溃**：IDE 内侧边栏/面板直接展示完整控制台，同时提供右上角「浏览器全屏打开」；PyCharm 中如遇无 JCEF 环境自动降级为原生 Swing 概览面板 + 浏览器入口。
3. **100% 本地优先与安全**：无遥测、无云端上传；API Key 本地 AES-GCM 加密落盘；界面内置一键「脱敏模式」便于截图分享；外部 CLI 配置同步前自动备份，支持一键回滚。
4. **单实例多 IDE 共享**：通过 `~/.shande-switch/daemon.json` 记录 `{ pid, port, authToken, version }`，多窗口与双 IDE 自动发现复用同一守护进程。

---

## 2. 仓库目录规划 (`d:\Project\ShandePlugin`)

```text
ShandePlugin/
├── core/                      # Go 本地守护进程 & 反向代理网关
│   ├── cmd/shande-core/       # 入口、单实例锁与优雅退出
│   ├── internal/
│   │   ├── config/            # 配置结构、AES-GCM 凭据加密、内置/自定义定价表
│   │   ├── proxy/             # 三协议零延迟流式反向代理 + Anthropic↔OpenAI 跨协议转译
│   │   ├── router/            # Profile/模型映射/权重轮询/Failover 熔断/预算告警
│   │   ├── inspector/         # SSE 重组、Token/缓存/思考提取、Prompt 区块拆解、Session 聚合
│   │   ├── storage/           # 纯 Go SQLite WAL、Gzip 报文存储、自动清理与统计聚合
│   │   ├── syncer/            # 自动发现/导入/同步 ~/.claude & ~/.codex + 快照回滚
│   │   └── server/            # REST API + WebSocket 实时推送 + go:embed 前端静态托管
│   └── ui/                    # 内嵌构建后的 web-ui 产物
├── web-ui/                    # React + TypeScript + Vite + Tailwind (中英双语 i18n)
│   └── src/
│       ├── pages/Overview/    # 总览看板：费用、Token、缓存命中率、趋势图、Onboarding
│       ├── pages/Providers/   # 多 API 端口池：新增/编辑/测速/折扣倍率/模型定价
│       ├── pages/Routes/      # 分配策略：项目 Profile、模型映射、权重、故障转移
│       ├── pages/Sessions/    # Agent 会话追踪：上下文膨胀曲线、缓存失效定位、任务总成本
│       ├── pages/Inspector/   # DevTools 级报文透视：区块占比、对话卡片、Thinking/Tool、原始 JSON
│       └── pages/Settings/    # CLI 自动发现/导入/同步回滚、脱敏模式、日志保留、语言切换
├── vscode-ext/                # VS Code 插件 (TypeScript)
├── jetbrains-plugin/          # PyCharm / IntelliJ 插件 (Kotlin + Gradle)
└── scripts/                   # 跨平台一键构建与打包脚本
```

---

## 3. 核心能力详细规格

### 3.1 代理网关与中转站深度适配
- **三大协议原生透传**：
  - Anthropic Messages：`POST /v1/messages`、`POST /v1/messages/count_tokens`
  - OpenAI Chat Completions：`POST /v1/chat/completions`
  - OpenAI Responses API：`POST /v1/responses`（Codex CLI 主力协议）
- **Anthropic ↔ OpenAI 跨协议转译**：
  - 当 Claude Code（Anthropic 协议）路由到标记为 `openai` 协议的 Provider（如 DeepSeek / OpenAI 中转站）时，自动完成 Request/Tools/System 转换与 SSE 流式事件（`message_start` / `content_block_delta` / `tool_use` / `message_delta`）实时转译。
- **非官方 Base URL 智能归一化**：自动处理结尾斜杠、`/v1`、`/anthropic` 等前缀组合，杜绝 `/v1/v1/...` 404。
- **自定义鉴权与倍率计费**：每个 Provider 支持 `x-api-key`、`Authorization: Bearer` 或自定义 Header，支持自定义 **价格折扣倍率（如 `0.2x`、`0.5x`）** 与单模型价格覆盖。

### 3.2 分配与高可用调度
- **多项目隔离入口**：
  - 全局默认：`http://127.0.0.1:18765/anthropic`、`http://127.0.0.1:18765/openai`
  - 项目隔离：`http://127.0.0.1:18765/p/<profile>/anthropic` 或虚拟 Key `sk-shande-<profile>`
- **策略链**：Profile 路由 → 模型别名/通配映射 → 优先级或加权轮询 → 自动 Failover（遇到 `401/402/403/429/5xx/超时` 自动切下一健康节点，异常节点短暂熔断冷却，记录完整 Failover Trace）→ 日/月预算预警。

### 3.3 Token 与 Agent 会话深度观测
1. **精确 Token 与缓存提取**：提取 `input`、`output`、`cache_creation`、`cache_read`、`reasoning/thinking`，计算缓存命中率、缓存节省金额、TTFT 与 TPS。
2. **单次请求上下文构成解剖（Context Anatomy）**：对 `System Prompt`、`Tool Definitions`、`Conversation History`、`Current Turn` 分区块估算 Token 并按上游权威 `input_tokens` 归一化校准，展示直观占比条。
3. **Agent 会话级聚合（Session Tracking）**：按 Profile + 首条系统/对话指纹与时间窗口聚合连续 Agent Loop，呈现单任务总花费、**上下文膨胀曲线**与**缓存命中率突变点**。
4. **完整报文审计**：支持可读对话卡片视图（折叠 System / Tools / Thinking / Tool Call / Tool Result）与原始 JSON 视图切换，Gzip 压缩落库并支持按天数/上限自动清理。

### 3.4 双 IDE 集成与 30 秒上手体验
- **VS Code 插件**：托管/复用 `shande-core`、状态栏实时显示通道/今日花费/缓存率、QuickPick 秒切通道、Webview 内嵌控制台、通过 `EnvironmentVariableCollection` 按工作区自动注入终端环境变量。
- **PyCharm 插件**：复用同一 `shande-core`、StatusBar Widget、Quick Switch Action、JCEF ToolWindow（无 JCEF 时自动降级 Swing）、通过 `LocalTerminalCustomizer` 注入终端环境变量。
- **Onboarding 导入与配置回滚**：自动检测本机 `~/.claude/settings.json` 与 `~/.codex/config.toml`，一键导入为 Provider，写入前自动落盘备份快照并随时可一键回滚。

---

## 4. 本机工具链路径约定

所有工具链均严格安装在 `D:\DevTools` 目录下（不污染 C 盘与现有 JDK 1.8 默认配置）：
- Go：`D:\DevTools\Go`（`GOPATH=D:\DevTools\Go\gopath`）
- JDK 21：`D:\DevTools\Java\jdk-21`（仅用于 JetBrains 插件 Gradle 构建，保留原有 `JAVA_HOME=D:\DevTools\Java\jdk-1.8`）
- Node 20：`D:\DevTools\nvm\v20.19.0`（用于前端与 VS Code 扩展构建）
