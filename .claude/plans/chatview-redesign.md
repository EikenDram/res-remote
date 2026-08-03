# ChatView Redesign — Claude Code-style UI

## Goal
Restyle the webview ChatView to match the Claude Code sidebar interface, with separate components for each UI element. Everything starts as dummy/static; existing WebSocket logic stays in ChatView.vue.

## Component Structure

```
extension/webview/src/
  views/
    ChatView.vue          ← thin orchestrator (keeps existing WS logic)
  components/
    ChatHeader.vue        ← server name + status dot + action icons
    MessageList.vue       ← scrollable feed, picks the right block per message type
    ChatInputArea.vue     ← textarea + bottom toolbar (+ / file-chip toggle send)
    messages/
      TextMessage.vue     ← plain user/assistant text (markdown-ish, bullet points)
      ToolBlock.vue       ← generic wrapper: colored status dot + label + collapsible body
      PowerShellBlock.vue ← IN / OUT code sections (used inside ToolBlock)
      EditBlock.vue       ← file path header + red/green diff lines (used inside ToolBlock)
```

## Message Type Shape

```ts
type Message =
  | { id: string; type: 'text';  role: 'user'|'assistant'; content: string }
  | { id: string; type: 'tool';  tool: 'powershell'|'edit'; status: 'running'|'done'|'error';
      label: string;
      input?: string; output?: string   // powershell
      file?: string;  diff?: string     // edit
    }
```

## Layout (matching screenshot)

- **ChatHeader** — title left, clock + avatar icons right
- **MessageList** — flex-col scrollable; text messages are plain prose; tool blocks have left-side colored status dot + label chip + IN/OUT or diff body
- **ChatInputArea** — full-width textarea on top; toolbar row below:
  `[+]  [/7]  [discord-bot.md]  [</> Edit automatically]  [↑]`

## What stays dummy

All components accept props and render static markup. No real event wiring except textarea → send (emits `send`). ChatView seeds a few hardcoded messages covering all block types so they render visibly during development.

## Implementation Steps

1. Create `messages/TextMessage.vue` — user vs assistant styling
2. Create `messages/PowerShellBlock.vue` — IN/OUT layout
3. Create `messages/EditBlock.vue` — file header + diff lines
4. Create `messages/ToolBlock.vue` — wraps the above two with dot + label
5. Create `MessageList.vue` — renders list, switches on `msg.type`
6. Create `ChatHeader.vue` — server name, dot, icon buttons
7. Create `ChatInputArea.vue` — textarea + toolbar row
8. Rewrite `ChatView.vue` — import all components, keep WS logic, seed dummy messages
