# Claude Code transcript JSONL — real shape

Surveyed 53 local `~/.claude/projects/**/*.jsonl` files to see what actually
comes across the wire once we point the real chat pipeline at Claude's own
session transcripts (see `claude_sessions.go`, which already tails these
files). This is reference for shaping render logic directly in the webview —
no normalized wire protocol, we render off this shape as-is.

## Top-level line `type` values

Each line is a standalone JSON object with a `type` field. Only two types are
actual chat turns — everything else is bookkeeping the renderer should skip:

| type | render? | what it is |
|---|---|---|
| `user` | yes | human message OR a tool result (see below) |
| `assistant` | yes | Claude's reply: text/thinking/tool_use blocks |
| `system` | no | hook summaries etc. (`subtype: "stop_hook_summary"`) |
| `queue-operation` | no | message queueing metadata |
| `attachment` | no | e.g. deferred-tools-delta bookkeeping |
| `ai-title` | no | auto-generated session title |
| `last-prompt` | no | resume/continuation bookkeeping |
| `mode` | no | permission-mode changes |
| `file-history-snapshot` / `file-history-delta` | no | Claude's internal undo tracking |
| `frame-link` | no | artifact/frame metadata |

So step one of rendering is just `.filter(l => l.type === 'user' || l.type === 'assistant')`.

## `user` lines: two different things share this type

```jsonc
// human-typed message
{ "type": "user", "message": { "role": "user", "content": "plain string" }, ... }

// tool result (content is an array, not a string)
{
  "type": "user",
  "message": { "role": "user", "content": [
    { "type": "tool_result", "tool_use_id": "toolu_01Am...", "content": "...", "is_error": false }
  ]},
  "toolUseResult": { "stdout": "...", "stderr": "", "interrupted": false, "isImage": false },
  ...
}
```

Distinguish by `Array.isArray(message.content)`. Tool results carry **two**
copies of the output: the flattened `content` block (string or array) inside
`message.content`, and a richer sibling field `toolUseResult` at the top
level of the line — shaped per tool (see below). Prefer `toolUseResult` for
rendering; it's structured instead of pre-flattened text.

## `assistant` lines: `message.content` is a block array

Block types seen: `text`, `thinking`, `tool_use`, `image`. (`tool_result`
only appears on `user` lines.)

```jsonc
{ "type": "text", "text": "..." }
{ "type": "thinking", "thinking": "...", "signature": "..." }
{ "type": "tool_use", "id": "toolu_...", "name": "Edit", "input": { ...tool-specific... } }
{ "type": "image", "source": { "type": "base64", "media_type": "image/png", "data": "..." } }
```

`thinking` has real content on `claude-desktop`/CLI sessions but can be an
empty string depending on model/setting — treat as optional/collapsible, not
guaranteed.

## `tool_use.name` catalog (real, from live sessions)

Far more than "powershell" + "edit". Grouping is a rendering decision, not
given by the data — proposed mapping:

| render as | tool names seen |
|---|---|
| shell block (in/out) | `Bash`, `PowerShell` |
| edit/diff block | `Edit`, `Write` |
| file read | `Read` |
| search | `Grep`, `Glob` |
| generic collapsible (name + JSON input/output) | `ToolSearch`, `Skill`, `WebSearch`, `WebFetch`, `Artifact`, `AskUserQuestion`, `TodoWrite`, `EnterPlanMode`, `ExitPlanMode`, `Agent`, `ScheduleWakeup`, `ReportFindings`, `TaskOutput` |

The generic bucket will keep growing (new tools ship over time) — render
unknown `tool_use.name` as the generic block by default rather than an
allowlist that needs updating per tool.

## `toolUseResult` shapes (paired via `tool_use_id`)

This is the field worth building the diff/output UI from — sampled real
shapes per tool:

**Bash/PowerShell:**
```jsonc
{ "stdout": "...", "stderr": "", "interrupted": false, "isImage": false }
```

**Edit** (already-computed unified-diff hunks, ready to render red/green lines):
```jsonc
{
  "filePath": "...",
  "oldString": "...", "newString": "...",
  "structuredPatch": [
    { "oldStart": 1, "oldLines": 2, "newStart": 1, "newLines": 3,
      "lines": [
        " unchanged context line",
        "+added line (leading '+')",
        "-removed line (leading '-')"
      ] }
  ],
  "userModified": false
}
```
`structuredPatch` is exactly diff hunk format — `lines[]` entries are
prefixed ` `/`+`/`-` same as unified diff. `EditBlock` can consume this
directly without writing our own diff algorithm.

**Write:** same shape as Edit but `oldString`/`structuredPatch` are empty
(whole-file create).

**Read:**
```jsonc
{ "type": "text", "file": { "filePath": "...", "content": "..." } }
```

**Grep/Glob:**
```jsonc
{ "filenames": [...], "mode": "files_with_matches", "numFiles": N, "totalFiles": N }
// or with content_mode: content, numLines, totalLines, appliedLimit
```

**TodoWrite:**
```jsonc
{ "oldTodos": [...], "newTodos": [...] }
```

**AskUserQuestion:** `{ "questions": [...], "answers": {...} }`

Everything else not enumerated above should fall back to rendering the raw
`toolUseResult` (or `tool_result.content` if `toolUseResult` is absent) as
formatted JSON in the generic block — don't special-case every tool up
front.

## Pairing tool_use → tool_result

The result for a `tool_use` in one `assistant` line arrives in a **later**
`user` line, matched by `tool_use_id === tool_use.id`. This is the one part
that can't be pure per-line rendering — needs a `Map` kept across lines as
they stream in (buffer the `tool_use` block when seen, fill in output when
its matching `tool_result` line arrives). Everything else (text/thinking
blocks, filtering noise line types) is stateless and can be inline in the
render path.

## Open questions for the redesign plan

- `chatview-redesign.md`'s `Message` type (`type: 'tool', tool: 'powershell'|'edit'`)
  is too narrow — real sessions use 15+ distinct tools. Replace the closed
  union with "known renderer for `PowerShell`/`Bash`/`Edit`/`Write`/`Read`,
  generic fallback for everything else."
- `image` content blocks (screenshots, e.g. from `Read` on a PNG or
  `AskUserQuestion` previews) aren't in the plan's component list at all —
  worth deciding now whether v1 renders them or shows a placeholder.
