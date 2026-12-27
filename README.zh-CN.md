# Roam

[English](README.md) · [架构](docs/architecture.md) · [API](docs/api.md) · [MIT 协议](LICENSE)

![Go](https://img.shields.io/badge/Go-1.27.3+-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-green)

Roam 是跨设备的编码 Agent 工作区，提供 Go 环境服务、基于
[MyGo](https://github.com/egoist/mygo) 的 Android、macOS 和 Windows 客户端，
以及基于 WebAssembly 的 Web 客户端。

一个 Roam 环境管理项目目录、线程与运行记录，并把 Claude Code、Codex CLI、
OpenCode 作为本地 agent 进程跑起来。客户端通过 HTTP 发送动作，通过 SSE 或
WebSocket 接收流式事件。

## 界面截图

截图使用虚构的演示项目与对话。

![Roam 桌面工作区：线程与工作区 Diff](docs/screenshots/desktop-workspace.png)

| 文件与代码 | Git graph |
| --- | --- |
| ![带语法高亮的文件面板](docs/screenshots/desktop-files.png) | ![带分支与提交的 Git graph](docs/screenshots/desktop-git-graph.png) |

| 手机会话列表 | 手机会话界面 |
| --- | --- |
| <img src="docs/screenshots/mobile-chat-list.png" width="260" alt="手机上的 Roam 会话列表"> | <img src="docs/screenshots/mobile-chat.png" width="260" alt="手机上的 Roam 会话界面"> |

## 主要能力

- **环境与 Relay** — 保存的连接、局域网直连优先、跨网络中继回退、出站隧道、
  按环境隔离的草稿与排队消息。Relay 账号可发现名下环境并签发短时 HMAC 请求
  签名，不转发环境 Token。
- **线程** — 流式文本、思考过程与工具卡片，停止/重试/分叉，上下文用量、交互式
  审批、附件、`@` 文件提及与 `/` Skills 和命令。每个线程同时只跑一个 run，
  并带 checkpoint diff。
- **客户端** — 桌面、手机与 Web 的 MyGo 原生界面；响应式输入区与新建会话布局；
  模型搜索；空间不足时的配置浮窗；命令面板；明/暗主题与强调色；中英文切换。
- **代码面板** — 文件树的新建、重命名、删除与右键操作；文件页签支持选择文本、
  查找与自动换行；工作区、运行与提交 Diff 以页签展示，可切换单栏/双栏；终端；
  带搜索、泳道和提交 Diff 的 Git graph；Pull Request、预览与模拟器。
- **服务端** — SQLite 持久化、事件重放、Bearer 鉴权、SSE/WebSocket、Provider
  CLI 适配、checkpoint 与 worktree、经 `gh` 创建 PR，以及 Relay 隧道。

## 环境要求

- **Go 1.27.3 或更新版本**（以 `go.mod` 为准）
- `PATH` 中至少有一个 agent CLI：
  - `claude`（Claude Code）
  - `codex`（Codex CLI）
  - `opencode`（OpenCode）
- `git` 用于 checkpoint、diff、worktree 与提交（可选但推荐）
- `gh` 用于创建和管理 Pull Request（可选）
- 构建移动端还需要 JDK 17、Android SDK 与 NDK，以及 iOS 所需的 Xcode

## 快速开始

```sh
go build -o bin/roam ./cmd/roam
go build -o bin/roam-app ./cmd/roam-app

./bin/roam doctor      # 检查数据目录、token 与 agent CLI
./bin/roam serve       # 127.0.0.1:4870，数据在 ~/.roam
```

`serve` 会打印 token 文件和配对链接：

```
roam://pair?url=http://127.0.0.1:4870&token=...
```

启动客户端，在连接页粘贴配对链接：

```sh
./bin/roam-app
```

随后添加项目目录、创建线程、选择 provider/model/权限并开始对话。

让同一个环境同时提供首页和网页版：

```sh
./scripts/build-web.sh
./bin/roam serve --web web
# 首页：  http://127.0.0.1:4870/
# 网页端：http://127.0.0.1:4870/app/
```

快捷键（非 Apple 平台把 `⌘` 换成 `Ctrl`）：

| 快捷键 | 动作 |
| --- | --- |
| `⌘K` | 搜索会话、消息、命令和提问 |
| `⌘⇧J` | 搜索当前会话中的提问并跳到对应位置 |
| `⌘N` | 新建会话 |
| `⌘⇧N` | 新建项目 |
| `⌘,` | 设置 |
| `⌘B` | 显示或隐藏侧栏 |
| `⌘⇧B` | 显示或隐藏右侧面板 |
| `⌘⇧L` | 专注阅读当前会话或恢复之前的布局 |
| `⌘L` | 聚焦消息输入框 |
| `⌘F` / `⌘⇧F` | 在当前会话内查找 / 搜索会话 |
| `⌘P` | 按文件名或位置快速打开文件，例如 `main.go:42` |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 向前或向后切换命令面板分类或右侧标签页 |

侧栏支持按项目和状态组合筛选，例如只看某个项目的未读会话或草稿。筛选项目后，按 `⌘N` 会在对应环境和项目中新建会话。选择「草稿」后，还能搜索未发送的文字和附件名。

## 迁移旧版安装

Roam 读取 `ROAM_*` 环境变量，使用数据目录中的 `roam.sqlite`。如果服务端仍使用旧名称，
请先停服并备份整个数据目录，再将 `ROAM_HOME` 指向要沿用的目录，把数据库及配套的
`-wal`、`-shm` 文件一起改为新名称。请勿覆盖已有的 Roam 数据库。
客户端可用新生成的 `roam://pair` 链接或 Relay 账号重新连接。使用 Relay 时，请确保中继和环境服务端都支持 `X-Roam-Relay-*` 请求头。

## 远程访问

服务默认只监听 loopback。要让手机或另一台机器连接，监听网络地址：

```sh
./bin/roam serve --listen 0.0.0.0:4870
```

鉴权保持开启；`--no-auth` 只能配合 loopback 地址使用。

- **本机** — 桌面端直接连接内置的本机环境，不需要账号。
- **同一 Wi-Fi** — 扫描配对链接，用环境 Token 直连，不需要账号。
- **跨网络** — 电脑登记到 Relay；手机或 Web 端登录同一账号后自动发现并打开
  该电脑。Relay 只签发短时 HMAC 请求签名，不接收环境 Token。

账号、环境、Relay 与电脑之间的信任边界见
[docs/environments-and-relay.md](docs/environments-and-relay.md)。

## CLI

| 命令 | 说明 |
| --- | --- |
| `roam serve [--home DIR] [--listen HOST:PORT] [--no-auth] [--web DIR] [--relay] [--relay-only] [--connect-relay] [--no-agent] [--quiet]` | 启动环境；`--web` 同时提供网页版；`--relay-only` 只提供 Relay、账号与站点 |
| `roam pair [--home DIR] [--listen HOST:PORT] [--json]` | 打印配对链接 |
| `roam doctor [--home DIR]` | 检查数据库、token、provider CLI 与 Git |
| `roam version` | 版本与平台信息 |

数据目录默认为 `~/.roam`，可用 `ROAM_HOME` 或 `--home` 覆盖：

```
~/.roam/
  token          # 32 字节随机 token
  roam.sqlite    # 状态与事件
  worktrees/     # 线程独立 worktree
  uploads/       # 随消息发送的附件
  logs/roam.log  # 服务日志
  relay.json     # 可选，Relay 地址、环境 ID 与本机隧道凭证
```

## 权限模式

| Roam | Claude Code | Codex |
| --- | --- | --- |
| `supervised` | `manual`，通过本地 MCP helper 询问客户端后执行 | `workspace-write` 沙箱 |
| `accept-edits` | `acceptEdits` | `workspace-write` + `--approve-for-me` |
| `auto` | `auto` | `workspace-write` + `--approve-for-me` |
| `full-access` | `bypassPermissions` | `--dangerously-bypass-approvals-and-sandbox` |

Claude Code 的 `supervised` 会启动本地 MCP helper（`roam mcp`），在工具执行前
询问客户端；没有审批通道时该动作会被拒绝。Codex 和 OpenCode 没有等价的
非交互审批入口，按上表的沙箱/自动策略运行。

## API

动作走 REST，更新通过 SSE 或 WebSocket 推送。需要鉴权的接口接受
`Authorization: Bearer <token>` 或 `?token=<token>`。

常用端点：

| 端点 | 作用 |
| --- | --- |
| `GET /api/v1/state` | 项目、线程、provider、模型与设置的快照 |
| `GET/POST /api/v1/projects`、`/threads` | 项目与线程 |
| `POST /api/v1/threads/{id}/messages` | 发送消息并启动一次 run |
| `GET /api/v1/threads/{id}/files`、`/file`、`/raw` | 浏览与读取 checkout |
| `GET /api/v1/threads/{id}/diff`、`/working-diff`、`/commits/{commit}` | 运行、工作区与提交 Diff |
| `POST /api/v1/threads/{id}/files`、`/files/rename`、`DELETE /files` | 新建、重命名与删除文件 |
| `GET /api/v1/threads/{id}/graph` | 含父子关系与 refs 的提交图 |
| `POST /api/v1/threads/{id}/terminal` | 启动或复用 shell |
| `GET /api/v1/threads/{id}/pull-requests` | GitHub Pull Request |
| `GET /api/v1/events?after=<seq>`、`GET /ws` | 事件流 |

完整端点列表、事件类型与流式协议见 [docs/api.md](docs/api.md)。

## 代码结构

```
cmd/roam/              CLI：serve、pair、doctor、version
cmd/roam-app/          MyGo 客户端入口；视图在 internal/app
internal/app/          客户端数据层与 MyGo 视图（桌面/手机/Web 共用）
internal/proto/        客户端与服务端共享类型
internal/store/        SQLite schema 与查询
internal/events/       事件总线、重放与剪枝
internal/provider/     Claude、Codex、OpenCode CLI 适配
internal/git/          status、checkpoint、diff 与 worktree
internal/orchestrator/ 项目、线程与 run 生命周期
internal/server/       HTTP、SSE、WebSocket 与鉴权
internal/client/       Go 客户端（REST + SSE 重连）
internal/relay/        账号、环境登记、隧道与 HMAC 授权
internal/config/       数据目录、token 与监听地址
```

请求流与 run 生命周期见 [docs/architecture.md](docs/architecture.md)。

## 本地开发

```sh
go test ./...
go vet ./...
gofmt -l .
```

UI 测试使用 MyGo 的 `ui.NewTester`。一条命令启动完整本地栈：

```sh
./scripts/dev.sh
```

它会在 `127.0.0.1:4870` 启动环境、构建网页端并打开桌面端。数据目录为
`.dev/roam`，可用 `ROAM_DEV_HOME`、`ROAM_DEV_LISTEN`、`ROAM_DEV_WEB`、
`ROAM_DEV_APP` 调整。

打包桌面端或移动端：

```sh
./scripts/build-app.sh macos_arm64
./scripts/build-app.sh android_arm64
./scripts/build-app.sh ios_simulator
```

桌面端也接受 `ROAM_SERVER`、`ROAM_TOKEN` 直接连接，以及 `ROAM_CLIENT_DATA`
指定独立的客户端数据目录，便于脚本或 IDE 调试。

## 发布

1. 同步版本号，确保应用、包名、下载页、更新说明与发布标签一致：
   - `mygo.json`（`version`）
   - `internal/app/settingsview.go`（`appVersion`）
   - `web/index.html`（安装包链接与 tag）
   - `CHANGELOG.md`（`## X.Y.Z` 段落，也是应用内显示的更新说明）
2. 提交，打标签 `vX.Y.Z`，推送标签。需要重建或发布已有标签时，可在
   [Release Roam 工作流](.github/workflows/release-mygo.yml) 手动传入该标签。
   `./scripts/check-release.sh vX.Y.Z` 会在构建前检查所有版本号是否一致。
3. 工作流会运行测试、校验版本文件、用 `scripts/release-mygo.sh` 构建 Android、macOS 和
   Windows 安装包，并创建 GitHub Release，附带 `Roam-X.Y.Z-*` 产物、`SHA256SUMS`、
   签名更新包与 `update-<target>.json`。版本号带 `-pre` 后缀时发布为预发布版，
   不会覆盖最新正式版。

桌面端通过 MyGo 的签名更新自更新：工作流用 `MYGO_UPDATER_PRIVATE_KEY`
（Ed25519 私钥，存在仓库 Secret 中）签名各平台的更新包，并在发布前确认所有桌面端
更新清单都已上传。支持自更新的桌面安装版在启动时检查更新，之后每 6 小时检查一次。
发现新版后，点击主界面提醒中的“查看更新”，即可阅读更新说明并决定是否安装。
关闭提醒后，重启 Roam 前不会再次提示同一版本。你仍可在“设置 → 关于”检查和安装更新。
开发构建不带更新源，需要重新构建。私钥只存在于本机 `~/.config/roam/update-keys/` 与 GitHub Secret，
切勿提交。

MyGo 依赖锁定在 `go.mod`（当前 `v0.11.1`）。Dependabot 每周检查
`github.com/egoist/mygo` 新版本；本地更新命令：

```sh
go get github.com/egoist/mygo@latest
go mod tidy
go tool mygo version
go vet ./...
go test ./...
```

本地构建与打包：

```sh
./scripts/release-mygo.sh          # 产物在 release/
./scripts/release-mygo.sh upload   # 构建并上传到镜像站点
```

`scripts/upload-mygo.sh` 会把产物复制到 SSH 配置里的下载站点
（默认 `roam-server` 的 `/opt/roam/web`）。工作流只发布 GitHub Release；
部署到自建服务器仍由运维步骤完成。

## 已知限制

- 每个线程同时只允许一个 run（`409 thread is already running`）。
- 附件上限 25 MB、每条消息最多 10 个；agent 通过本地文件路径读取，不内联图片。
- 事件保留最近约 5000 条；断线太久后需要重新取快照。
- checkpoint 使用 `git stash create`，只覆盖 Git 项目；非 Git 项目没有 diff。
- 删除项目会删除其线程记录和 worktree 引用，不会删除用户目录本身。
- 语音听写仅在系统提供识别器时出现（macOS/iOS），其他平台没有麦克风按钮。
- 审批目前只覆盖 Claude Code；run 结束时未回答的审批会自动拒绝。
- 网页端由环境同源提供，地址和 token 保存在浏览器 `localStorage`。
- 单设备授权与撤销、平台安全凭证存储、局域网自动发现、多副本中继尚未实现。
- 排队消息在客户端重新打开后暂停，需要明确恢复；发送结果不明的消息保留原请求
  ID，可安全重试。

## 许可证

[MIT](LICENSE)
