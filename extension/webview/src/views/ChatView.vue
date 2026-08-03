<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted, nextTick } from 'vue'

const props = defineProps<{
    agentPort: number
    servers: Array<{ name: string; addr: string }>
    selection: { text: string; file: string; line: number } | null
}>()

interface Message {
    id: string
    role: 'user' | 'assistant'
    content: string
    context?: string
}

const activeServer = ref(props.servers[0]?.name ?? '')
const messages = ref<Message[]>([])
const input = ref('')
const streaming = ref(false)
const messagesEl = ref<HTMLElement>()
const inputEl = ref<HTMLTextAreaElement>()

let ws: WebSocket | undefined
let pendingId = ''

function connect() {
    ws?.close()
    ws = undefined
    if (!activeServer.value) return

    ws = new WebSocket(`ws://127.0.0.1:${props.agentPort}/servers/${activeServer.value}/chat`)
    ws.onmessage = (e) => {
        const ev = JSON.parse(e.data) as { role: string; content: string; done: boolean; error?: string }
        if (ev.error) {
            streaming.value = false
            pendingId = ''
            messages.value.push({ id: crypto.randomUUID(), role: 'assistant', content: `Error: ${ev.error}` })
            return
        }
        if (!pendingId) {
            pendingId = crypto.randomUUID()
            messages.value.push({ id: pendingId, role: 'assistant', content: '' })
        }
        const msg = messages.value.find(m => m.id === pendingId)
        if (msg) msg.content += ev.content ?? ''
        if (ev.done) {
            streaming.value = false
            pendingId = ''
        }
        scrollToBottom()
    }
    ws.onclose = () => { streaming.value = false; pendingId = ''; ws = undefined }
}

function send() {
    const text = input.value.trim()
    if (!text || streaming.value || !ws || ws.readyState !== WebSocket.OPEN) return

    const context = props.selection?.text
    messages.value.push({ id: crypto.randomUUID(), role: 'user', content: text, context })
    input.value = ''
    streaming.value = true
    pendingId = ''

    ws.send(JSON.stringify({ text, context }))
    scrollToBottom()
    resizeInput()
}

function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey) {
        e.preventDefault()
        send()
    }
}

function resizeInput() {
    const el = inputEl.value
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, 160) + 'px'
}

function scrollToBottom() {
    nextTick(() => {
        if (messagesEl.value) messagesEl.value.scrollTop = messagesEl.value.scrollHeight
    })
}

function shortPath(file: string) {
    return file.split(/[\\/]/).slice(-2).join('/')
}

watch(activeServer, connect)
onMounted(connect)
onUnmounted(() => ws?.close())
</script>

<template>
    <div class="chat">
        <div class="toolbar">
            <select v-if="servers.length > 1" v-model="activeServer">
                <option v-for="s in servers" :key="s.name" :value="s.name">{{ s.name }}</option>
            </select>
            <span v-else class="server-name">{{ activeServer }}</span>
            <span class="dot" :class="{ connected: ws?.readyState === 1 }"></span>
        </div>

        <div class="messages" ref="messagesEl">
            <div v-if="messages.length === 0" class="empty">
                Send a message to get started.
            </div>
            <div
                v-for="msg in messages"
                :key="msg.id"
                class="message"
                :class="msg.role"
            >
                <div v-if="msg.context" class="context">
                    <span class="context-label">Context</span>
                    <pre>{{ msg.context }}</pre>
                </div>
                <div class="content">{{ msg.content }}</div>
            </div>
        </div>

        <div v-if="selection" class="selection-bar">
            <span class="selection-label">{{ shortPath(selection.file) }}:{{ selection.line }}</span>
            <span class="selection-preview">{{ selection.text.slice(0, 60) }}{{ selection.text.length > 60 ? '…' : '' }}</span>
        </div>

        <div class="input-area">
            <textarea
                ref="inputEl"
                v-model="input"
                placeholder="Message..."
                rows="1"
                :disabled="streaming"
                @keydown="onKeydown"
                @input="resizeInput"
            ></textarea>
            <button :disabled="streaming || !input.trim()" @click="send">Send</button>
        </div>
    </div>
</template>

<style scoped>
.chat {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
}

.toolbar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border-bottom: 1px solid var(--vscode-sideBarSectionHeader-border, var(--vscode-widget-border, transparent));
    flex-shrink: 0;
}

.server-name {
    font-size: 0.85em;
    color: var(--vscode-descriptionForeground);
    flex: 1;
}

select {
    flex: 1;
    height: 22px;
    padding: 0 4px;
    background: var(--vscode-dropdown-background);
    color: var(--vscode-dropdown-foreground);
    border: 1px solid var(--vscode-dropdown-border, transparent);
    outline: none;
}

.dot {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--vscode-errorForeground);
    flex-shrink: 0;
}

.dot.connected { background: var(--vscode-testing-iconPassed, #73c991); }

.messages {
    flex: 1;
    overflow-y: auto;
    padding: 8px 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
}

.empty {
    padding: 16px 10px;
    font-size: 0.85em;
    color: var(--vscode-descriptionForeground);
    text-align: center;
}

.message { padding: 6px 10px; line-height: 1.5; }

.message.user {
    background: var(--vscode-inputOption-activeBackground, rgba(255,255,255,0.05));
}

.context {
    margin-bottom: 4px;
    padding: 4px 6px;
    border-left: 2px solid var(--vscode-focusBorder);
    background: var(--vscode-editor-inactiveSelectionBackground, rgba(255,255,255,0.05));
}

.context-label {
    font-size: 0.75em;
    color: var(--vscode-descriptionForeground);
    display: block;
    margin-bottom: 2px;
}

.context pre {
    margin: 0;
    font-size: 0.8em;
    white-space: pre-wrap;
    word-break: break-all;
    font-family: var(--vscode-editor-font-family);
    color: var(--vscode-editor-foreground);
}

.content { white-space: pre-wrap; word-break: break-word; }

.selection-bar {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 4px 10px;
    border-top: 1px solid var(--vscode-widget-border, transparent);
    background: var(--vscode-editor-inactiveSelectionBackground, rgba(255,255,255,0.04));
    flex-shrink: 0;
}

.selection-label {
    font-size: 0.75em;
    color: var(--vscode-focusBorder);
    font-family: var(--vscode-editor-font-family);
}

.selection-preview {
    font-size: 0.8em;
    color: var(--vscode-descriptionForeground);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-family: var(--vscode-editor-font-family);
}

.input-area {
    display: flex;
    gap: 6px;
    padding: 8px 10px;
    border-top: 1px solid var(--vscode-widget-border, transparent);
    flex-shrink: 0;
    align-items: flex-end;
}

textarea {
    flex: 1;
    resize: none;
    padding: 4px 8px;
    line-height: 1.5;
    min-height: 26px;
    max-height: 160px;
    overflow-y: auto;
}

button { flex-shrink: 0; align-self: flex-end; }
</style>
