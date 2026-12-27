# Roam

[中文](README.zh-CN.md) · [Architecture](docs/architecture.md) · [API](docs/api.md) · [MIT License](LICENSE)

![Go](https://img.shields.io/badge/Go-1.27.3+-00ADD8?logo=go&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-green)

Roam is a workspace for running coding agents across devices. It includes a Go
environment server, native clients for Android, macOS and Windows built with
[MyGo](https://github.com/egoist/mygo), and a WebAssembly client for browsers.

An environment owns projects, threads and runs, and launches Claude Code,
Codex CLI or OpenCode as local agent processes. The client sends actions over
HTTP and receives streamed updates over SSE or WebSocket.

## Screenshots

Screenshots use a demo workspace with fictional projects and conversations.

![Roam desktop workspace with a thread and its working-tree diff](docs/screenshots/desktop-workspace.png)

| Files and code | Git graph |
| --- | --- |
| ![File panel with syntax-highlighted code](docs/screenshots/desktop-files.png) | ![Git graph with branches and commits](docs/screenshots/desktop-git-graph.png) |

| Mobile thread list | Mobile thread |
| --- | --- |
| <img src="docs/screenshots/mobile-chat-list.png" width="260" alt="Roam thread list on a phone"> | <img src="docs/screenshots/mobile-chat.png" width="260" alt="Roam thread view on a phone"> |

## Highlights

- **Environments** — saved connections, LAN direct connections first, Relay
  fallback for remote access, outbound tunnels, per-environment drafts and
  queued messages. Relay accounts discover owned environments and authorize
  requests without forwarding the environment token.
- **Threads** — streaming text, reasoning and tool cards, stop/retry/fork,
  context usage, interactive approvals, attachments, `@` file mentions and
  `/` skills and commands. One run per thread, with checkpointed diffs.
- **Client** — MyGo native UI on desktop, phones and the web; responsive
  composer and new-thread layouts; model search; a config popover when space is
  tight; command palette; light, dark and accent themes; English and Chinese.
- **Code surfaces** — file tree with create, rename, delete and context
  actions; file tabs with selection, find and soft wrap; working-tree, run and
  commit diffs as panel tabs with unified/split layouts; terminals; a Git graph
  with search, lanes and commit diffs; pull requests, previews and simulators.
- **Server** — SQLite persistence, event replay, Bearer auth, SSE/WebSocket,
  provider CLI adapters, checkpoints and worktrees, PR creation through `gh`,
  and Relay tunnels.

## Requirements

- **Go 1.27.3 or newer** (the version in `go.mod`)
- At least one agent CLI on `PATH`:
  - `claude` (Claude Code)
  - `codex` (Codex CLI)
  - `opencode` (OpenCode)
- `git` for checkpoints, diffs, worktrees and commits (optional but recommended)
- `gh` for creating and managing pull requests (optional)
- For mobile packages: JDK 17, the Android SDK and NDK, and Xcode for iOS

## Quick start

```sh
go build -o bin/roam ./cmd/roam
go build -o bin/roam-app ./cmd/roam-app

./bin/roam doctor      # check the data directory, token and agent CLIs
./bin/roam serve       # 127.0.0.1:4870, data in ~/.roam
```

`serve` prints a token file and a pairing link:

```
roam://pair?url=http://127.0.0.1:4870&token=...
```

Start the client and paste the link on the connection screen:

```sh
./bin/roam-app
```

Add a project directory, create a thread, choose provider, model and permission,
and start the conversation.

To serve the landing page and the web client from the same environment:

```sh
./scripts/build-web.sh
./bin/roam serve --web web
# landing page: http://127.0.0.1:4870/
# web client:   http://127.0.0.1:4870/app/
```

Shortcuts (use `Ctrl` outside Apple platforms):

| Shortcut | Action |
| --- | --- |
| `⌘K` | Search threads, messages, commands and prompts |
| `⌘⇧J` | Search your prompts in this thread and jump to a turn |
| `⌘N` | New thread |
| `⌘⇧N` | New project |
| `⌘,` | Settings |
| `⌘B` | Show or hide the sidebar |
| `⌘⇧B` | Show or hide the right panel |
| `⌘⇧L` | Focus on the conversation or restore the previous layout |
| `⌘L` | Focus the message composer |
| `⌘F` / `⌘⇧F` | Find in the conversation / search threads |
| `⌘P` | Open a file by name or location, such as `main.go:42` |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Switch to the next / previous palette category or right panel tab |

Use the sidebar filter to combine a project with a status such as Unread or Drafts. With a project selected, `⌘N` opens a new thread in that project and environment. The Drafts filter also searches unsent text and attachment names.

## Migrating an older installation

Roam reads `ROAM_*` settings and opens `roam.sqlite` in the configured data
directory. If your server still uses older names, stop it and back up the entire
directory before upgrading. Set `ROAM_HOME` to the directory you want to keep
and rename the database and any matching `-wal` and `-shm` files together.
Never overwrite an existing Roam database. Reconnect clients using a fresh
`roam://pair` link or your Relay account. Both ends of a Relay connection must
support `X-Roam-Relay-*` headers.

## Remote access

The server listens on loopback by default. To connect a phone or another
machine, listen on the network:

```sh
./bin/roam serve --listen 0.0.0.0:4870
```

Authentication stays on. `--no-auth` is only for a loopback address.

- **Same machine** — the desktop client connects to its bundled local
  environment without an account.
- **Same Wi-Fi** — scan the pairing link and connect with the environment
  token; no account required.
- **Across networks** — register the computer with Relay, then sign in to the
  same account on a phone or the web client to discover it. Relay issues short
  HMAC request signatures and never forwards the environment token.

See [docs/environments-and-relay.md](docs/environments-and-relay.md) for the
trust boundaries between accounts, environments, Relay and computers.

## CLI

| Command | Description |
| --- | --- |
| `roam serve [--home DIR] [--listen HOST:PORT] [--no-auth] [--web DIR] [--relay] [--relay-only] [--connect-relay] [--no-agent] [--quiet]` | Start an environment; `--web` also serves the web client; `--relay-only` serves only the relay, accounts and site |
| `roam pair [--home DIR] [--listen HOST:PORT] [--json]` | Print the pairing link |
| `roam doctor [--home DIR]` | Check the database, token, provider CLIs and Git |
| `roam version` | Print the version and platform |

The data directory is `~/.roam` unless `ROAM_HOME` or `--home` overrides it:

```
~/.roam/
  token          # 32-byte random token
  roam.sqlite    # state and events
  worktrees/     # per-thread worktrees
  uploads/       # attachments sent with messages
  logs/roam.log  # server log
  relay.json     # optional Relay address, environment ID and tunnel credentials
```

## Permissions

| Roam | Claude Code | Codex |
| --- | --- | --- |
| `supervised` | `manual`; tool calls come back through a local MCP helper for approval | `workspace-write` sandbox |
| `accept-edits` | `acceptEdits` | `workspace-write` + `--approve-for-me` |
| `auto` | `auto` | `workspace-write` + `--approve-for-me` |
| `full-access` | `bypassPermissions` | `--dangerously-bypass-approvals-and-sandbox` |

Claude Code's `supervised` mode runs a local MCP helper (`roam mcp`) that asks
the client before a tool runs. Without an approval channel the action is
denied. Codex and OpenCode have no equivalent non-interactive approval entry
and follow their sandbox/automatic policies above.

## API

Actions use REST; updates stream over SSE or WebSocket. Every authenticated
request accepts `Authorization: Bearer <token>` or `?token=<token>`.

Key endpoints:

| Endpoint | Purpose |
| --- | --- |
| `GET /api/v1/state` | Snapshot of projects, threads, providers, models and settings |
| `GET/POST /api/v1/projects`, `/threads` | Projects and threads |
| `POST /api/v1/threads/{id}/messages` | Send a message and start a run |
| `GET /api/v1/threads/{id}/files`, `/file`, `/raw` | Browse and read the checkout |
| `GET /api/v1/threads/{id}/diff`, `/working-diff`, `/commits/{commit}` | Run, working-tree and commit diffs |
| `POST /api/v1/threads/{id}/files`, `/files/rename`, `DELETE /files` | Create, rename and delete files |
| `GET /api/v1/threads/{id}/graph` | Commit graph with parents and refs |
| `POST /api/v1/threads/{id}/terminal` | Start or reuse a shell |
| `GET /api/v1/threads/{id}/pull-requests` | GitHub pull requests |
| `GET /api/v1/events?after=<seq>`, `GET /ws` | Event streams |

The complete endpoint list, event types and streaming details are in
[docs/api.md](docs/api.md).

## Project layout

```
cmd/roam/              CLI: serve, pair, doctor, version
cmd/roam-app/          MyGo client entry; views live in internal/app
internal/app/          Client state and MyGo views for every platform
internal/proto/        Types shared by client and server
internal/store/        SQLite schema and queries
internal/events/       Event bus, replay and pruning
internal/provider/     Claude, Codex and OpenCode CLI adapters
internal/git/          Status, checkpoints, diffs and worktrees
internal/orchestrator/ Project, thread and run lifecycle
internal/server/       HTTP, SSE, WebSocket and authentication
internal/client/       Go client (REST + SSE reconnection)
internal/relay/        Accounts, environment registration, tunnels and HMAC auth
internal/config/       Data directory, token and listen address
```

The request flow and run lifecycle are described in
[docs/architecture.md](docs/architecture.md).

## Development

```sh
go test ./...
go vet ./...
gofmt -l .
```

UI tests use MyGo's `ui.NewTester`. Run the whole local stack with:

```sh
./scripts/dev.sh
```

It starts the environment on `127.0.0.1:4870`, builds the web client and opens
the desktop app against it. The data directory is `.dev/roam`; `ROAM_DEV_HOME`,
`ROAM_DEV_LISTEN`, `ROAM_DEV_WEB` and `ROAM_DEV_APP` adjust it.

Package the desktop client or a mobile build:

```sh
./scripts/build-app.sh macos_arm64
./scripts/build-app.sh android_arm64
./scripts/build-app.sh ios_simulator
```

The desktop client also accepts `ROAM_SERVER` and `ROAM_TOKEN` to connect from a
script or IDE, and `ROAM_CLIENT_DATA` for an isolated client data directory.

## Release

1. Set the version where it is written, so that the app, package names, the
   download page, the update notes and the release tag agree:
   - `mygo.json` (`version`)
   - `internal/app/settingsview.go` (`appVersion`)
   - `web/index.html` (the artifact links and tag)
   - `CHANGELOG.md` (its `## X.Y.Z` section, which the app also shows)
2. Commit, tag `vX.Y.Z`, and push the tag. To rebuild or publish an existing
   tag, run the [Release Roam workflow](.github/workflows/release-mygo.yml)
   manually with that tag. `./scripts/check-release.sh vX.Y.Z` checks the
   version files before anything is built.
3. The workflow tests the release, validates every version source, builds
   Android, macOS and Windows with `scripts/release-mygo.sh`, and publishes a
   GitHub Release with the `Roam-X.Y.Z-*` artifacts, `SHA256SUMS`, signed update
   archives and `update-<target>.json`. A version with a `-pre` suffix is
   published as a prerelease rather than the latest release.

The desktop apps update themselves through MyGo's signed updates: the workflow
signs each platform's update archive with `MYGO_UPDATER_PRIVATE_KEY` (an Ed25519
key kept in the repository secrets) and verifies that all desktop update
manifests are present before publishing. Desktop installations that support
self-updates check at launch and every six hours. Select **View update** in the
workspace banner to review the release notes and choose whether to install.
Dismissing the banner hides that version until you restart Roam. You can still
check and install updates under **Settings → About**. Development builds carry
no update feed and update by rebuilding. The private key lives only in `~/.config/roam/update-keys/`
on the machine that made it and in the GitHub secret; never commit it.

MyGo itself is pinned in `go.mod` (currently `v0.11.1`). Dependabot checks
weekly for new `github.com/egoist/mygo` releases; to update locally:

```sh
go get github.com/egoist/mygo@latest
go mod tidy
go tool mygo version
go vet ./...
go test ./...
```

Build and package locally with:

```sh
./scripts/release-mygo.sh          # release/ artifacts
./scripts/release-mygo.sh upload   # build and upload to a mirror
```

`scripts/upload-mygo.sh` copies the artifacts to the download site configured
in your SSH config (`roam-server` by default, `/opt/roam/web`). The workflow
publishes GitHub Releases only; deploying to a self-hosted server remains an
operator step.

## Known limitations

- One run per thread (`409 thread is already running`).
- Uploads are capped at 25 MB and ten attachments per message; agents read them
  from local paths rather than inline images.
- Events keep roughly the last 5000 entries; reconnect after a long gap reloads
  a snapshot.
- Checkpoints use `git stash create` and cover Git projects only; non-Git
  projects have no diffs.
- Deleting a project removes its thread records and worktree references, not the
  user's directory.
- MyGo is pinned in `go.mod` (currently `v0.11.1`); update it with the commands above.
- Speech dictation appears only where the system provides a recognizer
  (macOS/iOS); other platforms have no microphone button.
- Approvals currently cover Claude Code only; unanswered approvals are denied
  when a run ends.
- The web client is served from the environment's origin and stores addresses
  and tokens in browser `localStorage`.
- Device authorization/revocation, platform secure credential storage, LAN
  auto-discovery and multi-replica Relay are not implemented yet.
- Queued messages pause when a client reopens and must be resumed; a send with an
  unknown result keeps its request ID for a safe retry.

## License

[MIT](LICENSE)
