# Changelog

## Unreleased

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
- Removed the client-side compatibility layer for pre-Roam storage. Environments, drafts and settings saved by the old T3Go client are no longer imported; pair each environment again. Server data directories and databases are still reused, and existing pairing links keep working.
- Removed the external orchestration RPC, discovery, OAuth exchange and legacy attachment endpoints. Use the [Roam API](docs/api.md) for workspace operations and event streams. The local session check now returns only `authenticated`.

## 0.1.0

- Initial Roam release for Android, macOS, Windows and the web.
- Connect to environments directly or through Relay, and share pairings with `roam://pair` links.
- Manage saved environments, credentials and routes from the client. Drafts and queued messages are stored by environment.
- Run coding agents in local projects and follow their replies across clients.
