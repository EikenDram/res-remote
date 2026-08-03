# Plan: Extension structure + fresh-install setup form + agent lifecycle

## Context

The VS Code extension is a generated scaffold with a single "Hello World" command. We need to:
1. Give it a proper, scalable source layout (many panels/forms/commands will be added later).
2. On activation: ensure the agent binary exists (download if not), then spawn it if not already running.
3. Detect a fresh install (no servers configured) and show a setup webview form.

Key facts from the code:
- Agent config: `~/.res-remote/config.json` — JSON, `{ servers: ServerConfig[], port?: number }`
- Agent lockfile: `~/.res-remote/agent.lock` — JSON `{ pid: number, port: number }`, written by agent on start, deleted on stop
- Extension discovers the agent's port by reading the lockfile (port is dynamic / written at listen time)
- Agent starts fine with an empty/missing config — no chicken-and-egg issue
- `POST /servers` is already implemented in the agent
- GitHub repo: `EikenDram/res-remote` (source of binary releases)
- Admin token enrollment (CSR/PKI flow) is not yet implemented in the agent — setup form uses cert files only for now

---

## Source layout

```
extension/src/
  extension.ts                  # activate/deactivate entry point
  agent/
    manager.ts                  # readLockfile, spawn binary, isRunning
    downloader.ts               # download platform binary from GitHub Releases
    client.ts                   # typed HTTP helpers: listServers, addServer
  config/
    config.ts                   # readConfig, hasServers, configPath/lockfilePath
  ui/
    webview.ts                  # shared: getNonce(), getBaseWebviewOptions()
    panels/
      SetupPanel.ts             # WebviewPanel for the onboarding form
  commands/
    index.ts                    # registerAllCommands() → Disposable[]
    addServer.ts                # "res-remote.addServer" command
```

`sidebar/` is intentionally omitted from this iteration (separate task).

---

## Files to create / change

### `package.json`
- Change `activationEvents` to `["onStartupFinished"]`
- Add command `res-remote.addServer` ("Add Server")
- Remove the placeholder `res-remote.helloWorld` command

### `extension.ts`
Activation sequence:
1. `ensureAgent(context)` — download binary if absent, then spawn if not running (reads lockfile)
2. `GET /servers` via `client.listServers(port)` — if empty, open `SetupPanel`
3. Register commands via `registerAllCommands(context, agentPort)`

### `core/pkg/agent/model/model.go`
Add `Error string \`json:"error,omitempty"\`` to `ServerConfig` — populated at runtime (not persisted) when the server fails a version check. The `GET /servers` route already serializes `ServerConfig`, so it flows through automatically.

### `config/config.ts`
```ts
configPath(): string         // ~/.res-remote/config.json  (cross-platform)
lockfilePath(): string       // ~/.res-remote/agent.lock
readConfig(): AgentConfig    // parse JSON, return empty config if file missing
readLockfile(): { pid, port } | null  // returns null if missing/stale
```
`AgentConfig` mirrors the Go model: `{ servers: ServerConfig[], port?: number }`.

### `agent/manager.ts`
```ts
isRunning(port: number): Promise<boolean>   // GET /servers, true if 200
ensureAgent(ctx: ExtensionContext): Promise<number>  // returns live port
```
`ensureAgent` flow:
1. Read lockfile. If it exists and `isRunning(port)` → return port.
2. Otherwise: find binary in `context.globalStorageUri/bin/`, call `downloader.ensureBinary(ctx)` if missing.
3. Spawn binary with `child_process.spawn(..., { detached: true, stdio: 'ignore' })`, unref it.
4. Poll lockfile (100 ms interval, up to 5 s) until it appears and agent responds.
5. Return port.

### `agent/downloader.ts`
```ts
ensureBinary(ctx: ExtensionContext): Promise<string>  // returns binary path
```
Binary resolution order (first match wins):
1. VS Code setting `res-remote.agentPath` — user-specified path
2. `~/.res-remote/bin/res-remote-agent[.exe]` — sideload path (USB-drop target)
3. `context.globalStorageUri/bin/res-remote-agent[.exe]` — previous download
4. Download from GitHub, save to #3: `https://github.com/EikenDram/res-remote/releases/download/v<AGENT_MIN_VERSION>/res-remote-agent-<os>-<arch>[.exe]`

Platform map: `process.platform` + `process.arch` → `linux-amd64`, `darwin-arm64`, `windows-amd64`, etc.
Download writes to `.tmp` first, then renames (atomic replace).
Show `vscode.window.withProgress` during download only.

**Version check** (runs after agent is confirmed running):
- Extension constant: `AGENT_MIN_VERSION = "0.1.0"`
- Call `GET /version` → `{ "version": "x.y.z" }`
- Check `semver.satisfies(agentVersion, "^" + AGENT_MIN_VERSION)` using the `semver` npm package
- Mismatch → `vscode.window.showWarningMessage("Agent version mismatch...", "Download compatible version")` → re-runs downloader with pinned version, restarts agent
- All binary sources (setting, sideload, cached) go through the same check — no special-casing

Add deps: `semver` + `@types/semver`

Add to `package.json` contributes:
```jsonc
"configuration": {
  "properties": {
    "res-remote.agentPath": {
      "type": "string",
      "description": "Path to the res-remote-agent binary. Leave empty to use auto-discovery."
    }
  }
}
```

### `agent/client.ts`
```ts
listServers(port: number): Promise<ServerInfo[]>
addServer(port: number, s: ServerConfig): Promise<void>   // POST /servers → 201
```
Plain `fetch` calls to `http://127.0.0.1:<port>/...`.

### `ui/webview.ts`
```ts
getNonce(): string                          // crypto random, for CSP
getBaseWebviewOptions(ctx): WebviewOptions  // localResourceRoots
```

### `ui/panels/SetupPanel.ts`
Static method `SetupPanel.show(context, agentPort)`.
- Single `WebviewPanel`, column `Beside`.
- HTML form fields: **Display name**, **Server address** (host:port), **Cert file**, **Key file**, **CA file**.
- "Browse" buttons send `{ command: 'browse', field: 'certFile' }` to extension host → `vscode.window.showOpenDialog` → sends path back as `{ command: 'filePicked', field, path }`.
- Submit sends `{ command: 'addServer', data: {...} }` → extension host calls `client.addServer()` → on success: `vscode.window.showInformationMessage('Server added!')`, close panel.
- Error response: send `{ command: 'error', message }` back to webview, displayed inline.
- Panel is reused (singleton): second call to `show()` reveals existing panel if still open.

### `commands/index.ts`
```ts
registerAllCommands(ctx, getPort): Disposable[]
```
Registers `res-remote.addServer` → calls `SetupPanel.show(ctx, await getPort())`.

---

## `package.json` contribution changes

```jsonc
"activationEvents": ["onStartupFinished"],
"contributes": {
  "commands": [
    { "command": "res-remote.addServer", "title": "Res-Remote: Add Server" }
  ]
}
```

---

### Agent-side changes

**`GET /version` endpoint** — add to `core/pkg/agent/routes/routes.go`:
```go
var Version = "dev" // set via -ldflags "-X ...routes.Version=0.1.0" at build time

mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
    writeJSON(w, map[string]string{"version": Version})
})
```
Build command gains: `-ldflags "-X github.com/EikenDram/res-remote/core/pkg/agent/routes.Version=$(git describe --tags --abbrev=0)"`

**Agent↔Server version check** — on first connect to each server (natural home: `core/pkg/agent/serverconn/`):
- Agent constant: `ServerMinVersion = "v0.1.0"`
- Call `GET /version` on the server, check `golang.org/x/mod/semver` compatibility: same major, server minor ≥ min minor
- On mismatch: mark that server's `ServerConfig` with an error string; surface it in `GET /servers` response as `"error": "server version mismatch: got v0.2.0, need ^v0.1.0"`
- Extension shows the error per-server in the UI (warning message for now; sidebar indicator later)
- `golang.org/x/mod/semver` is already available via the Go toolchain — no new dependency

**Server-side `GET /version` endpoint** — add to `core/pkg/server/` (same ldflags pattern as agent):
```go
var Version = "dev"
mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
    writeJSON(w, map[string]string{"version": Version})
})
```

---

## What is NOT in scope here
- Sidebar `TreeView` (separate task)
- Admin token enrollment / CSR flow (agent-side not implemented)

---

## Verification

1. `pnpm run compile` — no TypeScript errors
2. Press F5 in VS Code → Extension Development Host opens
3. With no `~/.res-remote/config.json` (or empty servers): setup panel appears automatically
4. Fill form + submit → `GET /servers` returns the new entry
5. Reload window → no setup panel (agent already running, servers non-empty)
6. Run `Res-Remote: Add Server` command → panel opens again
