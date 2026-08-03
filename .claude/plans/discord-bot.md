# Discord Bot Integration for ResRemote Server

## Context

Add a Discord bot embedded in the core server process that acts as a bidirectional bridge to active Claude sessions:
- **Claude → Discord**: Tail active session JSONL files, format all output, post to a designated channel (same rendering as VS Code extension — assistant text, tool calls, results)
- **Discord → Claude**: Route channel text messages to the active Claude session via tmux (`MsgSubmit`); detect interactive prompts (allow/deny, numbered lists) and post Discord button components that send keystrokes (`MsgKey`)
- **Slash commands**: Session/workspace/git management without needing a separate client

Goal is reliability — routing happens server-side so Claude never needs to "remember" to call a plugin.

---

## New Files

```
core/pkg/discord/
├── bot.go        Bot struct, lifecycle (New/Start/Stop), Discord event handlers
├── renderer.go   JSONL line → Discord text formatting
├── tailer.go     Tail active JSONL file, coalesce lines, post to Discord
└── commands.go   Slash command registration and dispatch
```

---

## Files to Modify

### `core/pkg/server/app/interfaces.go`

Add `SessionSubscriber` interface (alongside existing `SessionWatcher`, `TmuxDriver`, etc.):

```go
type SessionSubscriber interface {
    OnSessionOpened(workspaceID, sessionID, contentPath string)
    OnSessionClosed(workspaceID, sessionID string)
}
```

### `core/pkg/server/app/app.go`

1. Add to `App` struct:
   ```go
   subscribers []SessionSubscriber
   subsMu      sync.RWMutex
   ```

2. Add `Subscribe` method:
   ```go
   func (a *App) Subscribe(s SessionSubscriber) {
       a.subsMu.Lock()
       a.subscribers = append(a.subscribers, s)
       a.subsMu.Unlock()
   }
   ```

3. In `handleSessionEvent`: replace `defer a.mu.Unlock()` with explicit unlock before subscriber dispatch. Capture sessionID within the lock, then notify:
   ```go
   func (a *App) handleSessionEvent(workspaceID string, ev SessionEvent) {
       a.mu.Lock()
       // ... existing switch logic (unchanged) ...

       // capture session ID for subscribers before releasing
       var sessionID string
       for i := range a.reg.Sessions {
           s := &a.reg.Sessions[i]
           if s.WorkspaceID == workspaceID && s.ContentPath == ev.ContentPath {
               sessionID = s.ID
               break
           }
       }
       a.mu.Unlock()  // explicit, not deferred

       // notify outside the lock — subscribers must not call back into App synchronously
       a.subsMu.RLock()
       subs := a.subscribers
       a.subsMu.RUnlock()
       for _, sub := range subs {
           switch ev.Kind {
           case SessionOpened:
               go sub.OnSessionOpened(workspaceID, sessionID, ev.ContentPath)
           case SessionClosed:
               go sub.OnSessionClosed(workspaceID, sessionID)
           }
       }
   }
   ```

### `core/pkg/server/cli/cli.go`

1. Add to `Config` struct:
   ```go
   Discord DiscordConfig `yaml:"discord"`
   ```
   ```go
   type DiscordConfig struct {
       Token     string `yaml:"token"`
       ChannelID string `yaml:"channel_id"`
   }
   ```

2. In `serve()`, after `a.StartWorkspaceBridges()` and before `transport.Listen(...)`:
   ```go
   if cfg.Discord.Token != "" && cfg.Discord.ChannelID != "" {
       bot, err := discord.New(discord.Config(cfg.Discord), a)
       if err != nil {
           return fmt.Errorf("discord bot: %w", err)
       }
       a.Subscribe(bot)
       if err := bot.Start(ctx); err != nil {
           return fmt.Errorf("discord bot start: %w", err)
       }
       defer bot.Stop()
   }
   ```

---

## bot.go — Core Struct and Handlers

```go
type Bot struct {
    cfg         Config
    app         *app.App
    dg          *discordgo.Session
    mu          sync.Mutex
    activeWsID  string
    activeSessID string
    cancelTail  context.CancelFunc
    cancelPoll  context.CancelFunc
    rootCtx     context.Context
}
```

**`OnSessionOpened`**: cancel previous tail + poll goroutines, update active workspace/session, start new tail goroutine (`go b.tailSession(ctx, contentPath)`) and prompt poller (`go b.pollPrompts(ctx)`).

**`OnSessionClosed`**: if the closed session matches active, cancel tail + poll goroutines; clear active state.

**Incoming Discord message handler** (channel text → Claude):
```go
func (b *Bot) onMessageCreate(s *discordgo.Session, m *discordgo.MessageCreate) {
    if m.Author.ID == s.State.User.ID || m.ChannelID != b.cfg.ChannelID { return }
    if strings.HasPrefix(m.Content, "/") { return }
    b.mu.Lock()
    wsID := b.activeWsID
    b.mu.Unlock()
    if wsID == "" { return }
    b.app.HandleMsg(context.Background(), protocol.ClientMsg{
        Type: protocol.MsgSubmit, WorkspaceID: wsID, Text: m.Content,
    })
}
```

**Button interaction handler**: dispatches Allow/Deny/option button clicks as `MsgKey` to active session.

---

## renderer.go — JSONL → Discord Text

Claude JSONL format per line: `{"type":"message","message":{"role":"...","content":[...]}}`

```
role=assistant + type=text        → plain text (truncate at 1500 chars)
role=assistant + type=tool_use    → `[tool: name]` + truncated JSON args
role=assistant + type=tool_result → > preview (truncate at 300 chars)
role=user                         → skip (don't echo Discord sender's input)
any other top-level type          → skip
```

Use `map[string]any` unmarshalling — no typed structs needed for this.

---

## tailer.go — JSONL File Tailing

Tail the JSONL file from offset 0 (capture full session from start). Read lines via `bufio.Reader`; on `io.EOF` sleep 200ms and retry. Coalesce output: accumulate formatted lines for 500ms or until buffer exceeds 1500 chars, then call `b.post(text)`.

`post()` chunks messages at 1900 chars (Discord limit is 2000), breaking at newlines where possible. Uses `dg.ChannelMessageSend` — discordgo handles HTTP 429 rate limits automatically.

---

## tailer.go — Prompt Poller

Runs alongside the tail goroutine. Polls `MsgCapture` every 2s to get raw tmux pane content. Pattern-matches:

| Pattern | Action |
|---|---|
| `(y/n)` or `(yes/no)` | Post message with Allow / Deny buttons |
| Lines matching `^\s*\d+\.` (numbered list) | Post message with up to 5 numbered buttons |

After posting, stop polling until button is clicked or 30s timeout. Button clicks:
- Allow → `MsgKey{Keys: ["y", "Enter"]}`
- Deny → `MsgKey{Keys: ["n", "Enter"]}`  
- Option N → `MsgKey{Keys: ["N", "Enter"]}`

Update button message to show selected option and disable components after click.

---

## commands.go — Slash Commands

Register on `Start()`. All handlers call `app.HandleMsg` and reply with `InteractionResponseChannelMessageWithSource`.

| Command | Protocol call |
|---|---|
| `/sessions [workspace-id]` | `MsgListSessions` |
| `/select <session-id>` | Update local `activeWsID`/`activeSessID` only |
| `/workspaces` | `MsgListWorkspaces` |
| `/git-commit <message>` | `MsgGitCommit` with active workspace |
| `/git-push` | `MsgGitPush` with active workspace |
| `/git-pull` | `MsgGitPull` with active workspace |
| `/git-rebase <branch>` | `MsgGitRebase` with active workspace |

Use specific guild ID from config for dev (instant registration); empty string for production (up to 1hr propagation). Add `GuildID string` to `DiscordConfig`.

---

## Dependency

```
go get github.com/bwmarrin/discordgo
```

Only new external dep. Its transitive deps (`gorilla/websocket`, `golang.org/x/crypto`) are already in go.mod.

---

## Verification

1. `go build ./...` in `core/` — no compile errors
2. Add token + channel_id to `config.yaml`, run server → bot appears online, slash commands registered
3. Open a Claude session → JSONL output appears formatted in Discord channel within ~500ms
4. Type in Discord channel → text arrives at Claude (visible in tmux pane)
5. Trigger a Claude bash permission prompt → Discord shows Allow/Deny buttons → click → Claude proceeds
6. `/git-push` slash command → push runs in active workspace
