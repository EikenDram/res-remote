# Transcript Parser — Plan

## Goal

A shared Go package that turns raw Claude Code JSONL transcript lines into a
normalized, versioned render schema — one shape all clients (webui,
extension webview, future mobile) render against, regardless of which
process (local agent or VPS server) produced it and, eventually, which model
produced it. This is what `chatview-redesign.md`'s components
(`TextMessage`/`ToolBlock`/`PowerShellBlock`/`EditBlock`) will actually
consume once wired to real data. Reference for the raw input shape:
`.claude/architecture/transcript-schema.md`.

## Non-goals (deferred, not building now)

- GitHub-hosted live-updating config — see "GitHub live-update" section below
  for how it slots in later; not part of this pass.
- A second model adapter — only Claude exists today. Config is shaped so
  adding one later doesn't require restructuring, but no second adapter is
  being built now.
- A scripting/expression engine for per-tool extraction — rejected in favor
  of fixed Go code per block kind + a small declarative name→kind table (see
  below).

## Package location

`core/pkg/transcript` — new top-level shared package, alongside
`protocol`/`compress`/`transport`. Both `core/pkg/agent` and
`core/pkg/server` import it directly (not via each other), consistent with
how the two binaries currently avoid depending on each other's internals.

## Output: render schema

```go
type BlockKind string
const (
    BlockText     BlockKind = "text"
    BlockThinking BlockKind = "thinking"
    BlockShell    BlockKind = "shell"   // Bash, PowerShell
    BlockEdit     BlockKind = "edit"    // Edit, Write
    BlockRead     BlockKind = "read"
    BlockSearch   BlockKind = "search"  // Grep, Glob
    BlockImage    BlockKind = "image"
    BlockTool     BlockKind = "tool"    // generic fallback, any unlisted tool_use.name
)

type Status string
const (
    StatusRunning Status = "running"
    StatusDone    Status = "done"
    StatusError   Status = "error"
)

type Message struct {
    ID     string  `json:"id"`    // transcript line uuid
    Role   string  `json:"role"`  // "user" | "assistant"
    Blocks []Block `json:"blocks"`
}

type Block struct {
    Kind  BlockKind   `json:"kind"`
    Text  string      `json:"text,omitempty"`  // text/thinking
    Tool  *ToolBlock  `json:"tool,omitempty"`  // shell/edit/read/search/tool
    Image *ImageBlock `json:"image,omitempty"`
}

type ToolBlock struct {
    ID       string          `json:"id"`               // tool_use id — matches later BlockUpdate
    Name     string          `json:"name"`              // raw tool name, e.g. "Edit"
    Label    string          `json:"label"`             // from render config, defaults to Name
    Status   Status          `json:"status"`
    Input    json.RawMessage `json:"input,omitempty"`   // raw tool_use.input — generic-block fallback
    Command  string          `json:"command,omitempty"` // shell
    Stdout   string          `json:"stdout,omitempty"`
    Stderr   string          `json:"stderr,omitempty"`
    FilePath string          `json:"filePath,omitempty"`// edit/read
    Diff     []DiffHunk      `json:"diff,omitempty"`    // edit — straight from structuredPatch
    Content  string          `json:"content,omitempty"` // read
    Error    string          `json:"error,omitempty"`
}

type DiffHunk struct {
    OldStart int      `json:"oldStart"`
    OldLines int      `json:"oldLines"`
    NewStart int      `json:"newStart"`
    NewLines int      `json:"newLines"`
    Lines    []string `json:"lines"` // " "/"+"/"-" prefixed, same as structuredPatch
}

type ImageBlock struct {
    MediaType string `json:"mediaType"`
    Data      string `json:"data"` // base64, passed through
}
```

Diff comes straight from Claude's own `structuredPatch` (confirmed real
shape in `transcript-schema.md`) — no diff algorithm to write.

### The update problem

A `tool_use` block renders immediately (status `running`, no output). Its
result (`tool_result`/`toolUseResult`) arrives on a **later** line. So the
parser doesn't just emit new messages — it emits events:

```go
type EventKind string
const (
    EventMessage     EventKind = "message"      // new Message to append
    EventBlockUpdate EventKind = "block_update"  // patch an existing ToolBlock by ID
)

type Event struct {
    Kind    EventKind
    Message *Message
    Update  *BlockUpdate
}

type BlockUpdate struct {
    MessageID string    `json:"messageId"`
    ToolID    string    `json:"toolId"` // ToolBlock.ID being patched
    Tool      ToolBlock `json:"tool"`   // replacement tool fields (status/stdout/diff/error/...)
}
```

Clients append on `message`, find-and-patch on `block_update` — matches the
plan's "status dot flips to done/error" behavior directly.

## Parser

Stateful per session (holds the pending `tool_use_id → (messageID, toolID)`
map across lines):

```go
type Parser struct { /* renderCfg RenderConfig; pending map[string]pendingRef */ }
func NewParser(cfg RenderConfig) *Parser
func (p *Parser) ParseLine(raw []byte) (*Event, error) // nil, nil if the line is non-chat noise
```

Fixed Go logic, not model-specific, not configurable:
- Drop noise line types (`system`, `queue-operation`, `attachment`,
  `ai-title`, `last-prompt`, `mode`, `file-history-snapshot`,
  `file-history-delta`, `frame-link`) — anything but `user`/`assistant`.
- Distinguish human `user` lines (`message.content` is a string) from tool
  results (`message.content` is an array with `tool_result` blocks).
- Walk `assistant` content blocks (`text`, `thinking`, `tool_use`, `image`).
- Pair `tool_use.id` ↔ `tool_result.tool_use_id` across lines and emit
  `block_update`, preferring `toolUseResult` (structured) over the flattened
  `tool_result.content` string when present.
- Per-`BlockKind` field extraction (shell → stdout/stderr, edit →
  structuredPatch, read → file.content, search → filenames) is fixed Go, one
  switch — these shapes are stable per kind regardless of which tool
  produced them.

## Config: tool name → block kind

The only genuinely data-driven part — extends the existing
`adapters/*.json` pattern (`claude-code.json`) rather than introducing a new
config format or a scripting engine:

```json
{
  "name": "claude",
  "launch_command": ["claude"],
  "patterns": [],
  "render": {
    "Bash":      { "kind": "shell", "label": "Bash" },
    "PowerShell":{ "kind": "shell", "label": "PowerShell" },
    "Edit":      { "kind": "edit",  "label": "Edit" },
    "Write":     { "kind": "edit",  "label": "Write" },
    "Read":      { "kind": "read",  "label": "Read" },
    "Grep":      { "kind": "search","label": "Search" },
    "Glob":      { "kind": "search","label": "Find files" }
  }
}
```

Unlisted tool names fall back to `BlockTool` with `Label = Name` — no need
for the table to be exhaustive; new tools (there will keep being new ones,
per the 20-tool catalog already seen) degrade gracefully instead of breaking.

## Open question: where config loading lives

`adapters.LoadDir` today lives under `core/pkg/server/infra/adapters` —
server-only. The agent binary (`core/pkg/agent`) has **no adapters concept
at all** right now (confirmed: zero references). But the agent needs the
same render table to shape locally-tailed transcripts for the VS Code
extension's chat.

Two ways to resolve, need a decision before implementation:
1. **Promote adapter loading to a shared top-level package** (e.g.
   `core/pkg/adapters`), used by both binaries. Bigger surgical footprint
   (touches server's existing adapter wiring) but avoids duplication.
2. **Keep `transcript.RenderConfig` as a plain value**, decoupled from file
   loading. Server loads it from `adapters/*.json` via existing mechanism;
   agent gets a hardcoded default `RenderConfig` for now (matches "only
   Claude exists today," and the agent doesn't currently do any per-server
   adapter selection either — it always launches `claude` directly per
   `tmuxbridge.Start`). Smaller footprint, but the agent's copy silently
   drifts from the server's `claude-code.json` if someone edits one and not
   the other.

Leaning toward (2) for this pass — smaller, and the agent's tmux bridge is
already hardcoded to `claude` with no adapter selection, so a hardcoded
render table isn't a regression — but flagging since it's a real fork, not
picking silently.

## Wiring points (separate follow-up passes, not this one)

- `core/pkg/agent/routes/chat.go` — replace the dummy echo handler with a
  real local `ClaudeWatcher`-equivalent (tail the local project's `.jsonl`)
  feeding lines through `transcript.Parser`, emitting `Event`s over the
  existing WS instead of `{role, content, done}`.
- `core/pkg/server` catchup path (`protocol.go`'s `ServerMsg.Line []byte`,
  `agent/exchange/catchup`) — currently forwards raw JSONL bytes verbatim.
  Needs to run through `transcript.Parser` before sending, which changes the
  wire contract (`Line []byte` → structured `Event`) — touches
  `protocol.ClientMsg`/`ServerMsg` and both ends of the QUIC exchange.
- `extension/webview` — new `Message`/`Block` TS types matching the Go
  schema (source of truth is Go; TS types are a hand-kept mirror unless/until
  there's a codegen step, which is its own decision to make later).

## GitHub live-update (where it fits, not building now)

Only the small `render: map[toolName]{kind,label}` table is a candidate for
this — the parser logic itself (pairing, per-kind extraction, noise
filtering) is fixed Go and ships with binary releases like any other code
change, not something to hot-swap at runtime.

If/when it's worth building: server periodically re-fetches updated
`adapters/*.json` files from a GitHub repo (versioned/tagged), hot-reloads
its `Registry` (the load path already exists via `LoadDir`, just needs a
periodic-refetch wrapper instead of one-shot startup load). Clients don't
need to fetch this themselves at all under design (1)/(2) above **except**
if a client wants presentation metadata it can't get from the shaped
`ToolBlock` alone (e.g. a per-tool icon) — that would be a small
`GET /render-config` on the server, cached client-side, separate from the
chat stream itself. Deferred until there's an actual second adapter or a
concrete icon/label need driving it — right now it'd be config-driven
flexibility for a config that only has one value (Claude).

## Step plan

1. Add `core/pkg/transcript` package: schema types + `Parser` +
   `ParseLine` + noise filtering + tool_use/tool_result pairing, tested
   against real sample lines pulled from local transcripts (already have
   concrete fixtures from this session's survey) → verify: unit tests
   feeding recorded JSONL lines produce expected `Event` sequences,
   including out-of-order tool_use/tool_result pairing.
2. Add `render` field to `adapters/claude-code.json` + `RenderConfig` type
   + default-fallback lookup → verify: unknown tool name still produces a
   valid `BlockTool` event, not an error.
3. Resolve the config-loading-location question (open question above)
   before touching agent/server wiring.
4. (Separate pass) Wire `chat.go` off the parser instead of the dummy echo.
5. (Separate pass) Wire server catchup path + `protocol.go` wire types.
6. (Separate pass) Extension webview `Message`/`Block` TS types + component
   mapping in `MessageList.vue`.

Steps 4-6 aren't scoped in detail yet — deliberately, since they depend on
the open question in step 3 and shouldn't be designed until that's settled.
