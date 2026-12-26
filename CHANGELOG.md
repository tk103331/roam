# Changelog

## Unreleased

- Removed support for pre-Roam environment variables, data paths, pairing schemes, server names, Relay headers and checkpoint references. Back up older server data and migrate it to `roam.sqlite` before upgrading. Existing Roam installations keep their current paths.

## 0.2.1

- Desktop installations that support signed updates check at launch and every six hours. Open the workspace reminder to review and install an update, or dismiss it for the rest of the session.
- Hover over a desktop thread to see its summary, project, environment, branch, worktree, model, provider and running terminal count.
- Each desktop terminal now has a tab in the tools panel. Closing a tab disconnects the terminal and leaves its shell running. Use the tab menu to end the shell.
- Color-coded project initials, provider icons and hostname-based environment names make it easier to distinguish threads across machines. Clear a custom environment name to restore the hostname.
- The folder picker can show hidden directories. The jump-to-latest button now stays centered above the composer as panels open and close.

## 0.2.0

- Open multiple files in desktop tabs, jump from messages and diffs to a line or column, and use `Cmd+P` on macOS or `Ctrl+P` elsewhere to open a file by name or location. Each tab keeps its reading position.
- Search earlier messages and navigate between matches in long conversations. Mobile search, back navigation and the new-thread screen now work better on small displays.
- Desktop puts pinned and running threads first. Combine project and status filters in the sidebar, search drafts by text or attachment name, and start a new thread in the filtered project. The command palette now has search categories and a clearer selection. `Cmd+Shift+J` on macOS or `Ctrl+Shift+J` elsewhere jumps to a previous prompt in the current thread.
- Desktop focus mode (`Cmd+Shift+L` on macOS, `Ctrl+Shift+L` elsewhere) temporarily hides the sidebar, tools and workspace details. The welcome screen offers recent threads, new threads start with an editable prompt, and narrow windows keep the message controls on one row.
- Upgraded MyGo to `v0.11.1` (including the `mygo` CLI tool), fixed focus handling when a command palette restores focus before opening a file at a line, and gave each Markdown message its own options so its link state and cache stay in sync with the new MyGo API. Dependabot now checks weekly for new MyGo releases.
- Release workflow: version files are validated with `scripts/check-release.sh`, packaged checksums are merged with the checksums uploaded for signed update archives, desktop update manifests are verified before publishing, and prerelease versions publish as GitHub prereleases.
- The touch terminal no longer shows a separate "Type into the terminal…" box: an invisible keyboard sink covers the terminal screen, so tapping the screen opens the soft keyboard directly, typed output goes straight to the shell, the key bar stays without losing focus, and the terminal uses the reclaimed row for more output.
- Android interface polish: thread, surface, new-thread and settings detail headers share one compact title scale; settings detail pages hide the tab bar, drop duplicated section headings and single-environment pickers, group account/about details into cards, show icon tiles and dividers on the settings index, and give save footers and dialog controls 44 dp touch targets. The pull-request empty state is centered, phone diffs always use wrapped single-column layout, and tapping a file in Files opens it in place with a back button and a compact actions menu. The Usage Limits tab now explains that environments do not report quotas instead of showing cost data under that heading.
- Terminals now work in the web client and on Android and iOS: a client-side VT screen connects to the environment's shell over the terminal WebSocket, reports its size, answers device queries and draws colors, with a key bar and an input line for the phone keyboard. Desktop keeps the native terminal. The WebSocket handshake timeout no longer closes an established terminal after 15 seconds.
- Fixed switching the theme or accent on the Appearance settings page not repainting the window: the choice is now applied to the shared manager appearance and every open session, and saved to the shared store.
- Mobile interface: phone back returns one level from subpages (new thread, thread, thread surface, settings detail and tab pages) and closes an open menu first. Connection notices dock at the bottom instead of above the content. The new-thread page centers its greeting above a bottom-anchored composer whose project, checkout, branch, agent and model choices stay on compact rows, with the permission gathered into the same Config popover the conversation composer uses; the connect screen leads with pairing QR scanning and connects as soon as a link is read, and thread rows name their project. The Usage page gives Cost, Tokens and Limits equal full-width segmented tabs, separate from the smaller tinted range chips.
- macOS apps use the full-canvas icon so the Dock shows it at the same size as other apps.
- Android scans pairing QR codes with a live ZXing scanner (`zxing-android-embedded` `CaptureActivity`) through the MyGo native plugin bridge ("Scan pairing QR"); the scanner handles the CAMERA permission request, keeps camera frames on the phone and returns only the result text. iOS and computers keep photo/image decoding with Go. The conversation message stream shows a floating jump-to-latest button at its bottom corner when the reader has scrolled up; one tap returns to the end and resumes following new output.
- Fixed Access offering "Connect Relay" again after the account removed this computer from Relay, instead of showing a route that retries forever. The environment now accepts an explicit re-registration from that button.
- Renamed published installers from `Roam-mygo-<version>-<target>` to `Roam-<version>-<target>`, and publish the checksum file as `SHA256SUMS`.
- Added `--relay-only` for hosts that only relay. It implies `--no-agent` and refuses environment routes with 403 `relay-only`, keeping relay accounts, discovery, tunnels, health and the `--web` site.
- Removed the client-side compatibility layer for pre-Roam storage. Users had to pair each environment again because the client no longer imported saved environments, drafts or settings. This release still reused server data directories, databases and pairing links.
- Removed the external orchestration RPC, discovery, OAuth exchange and legacy attachment endpoints. Use the [Roam API](docs/api.md) for workspace operations and event streams. The local session check now returns only `authenticated`.

## 0.1.0

- Initial Roam release for Android, macOS, Windows and the web.
- Connect to environments directly or through Relay, and share pairings with `roam://pair` links.
- Manage saved environments, credentials and routes from the client. Drafts and queued messages are stored by environment.
- Run coding agents in local projects and follow their replies across clients.
