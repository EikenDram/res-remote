<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { vscode, log } from './vscode'
import { agentFetch, handleAgentResponse } from './agentApi'
import SetupView from './views/SetupView.vue'
import ChatView from './views/ChatView.vue'

interface Server { name: string; addr: string }
interface Selection { text: string; file: string; line: number }

const agentPort = ref(0)
const servers = ref<Server[]>([])
const showSetup = ref(false)
const selection = ref<Selection | null>(null)

async function fetchServers() {
    try {
        const res = await agentFetch('/servers')
        if (!res.ok) log(`fetchServers ${res.status}`)
        servers.value = res.ok ? await res.json() as Server[] : []
    } catch (e) {
        log(`fetchServers failed: ${e instanceof Error ? e.message : String(e)}`)
        servers.value = []
    }
}

async function onMessage(e: MessageEvent) {
    const msg = e.data as { command: string; [key: string]: unknown }
    if (msg.command === 'init') {
        agentPort.value = msg.agentPort as number
        await fetchServers()
    } else if (msg.command === 'addServer') {
        showSetup.value = true
    } else if (msg.command === 'selectionChanged') {
        selection.value = (msg.selection as Selection) ?? null
    } else if (msg.command === 'agentResponse') {
        handleAgentResponse(msg.id as string, msg as unknown as { ok: boolean; status: number; data: unknown; error?: string })
    }
}

async function onServerAdded() {
    showSetup.value = false
    await fetchServers()
}

onMounted(() => {
    window.addEventListener('message', onMessage)
    vscode.postMessage({ command: 'ready' })
})
onUnmounted(() => window.removeEventListener('message', onMessage))
</script>

<template>
    <div class="app">
        <SetupView
            v-if="showSetup || (agentPort && servers.length === 0)"
            :agent-port="agentPort"
            @server-added="onServerAdded"
        />
        <ChatView
            v-else-if="agentPort"
            :agent-port="agentPort"
            :servers="servers"
            :selection="selection"
        />
        <div v-else class="loading">Connecting...</div>
    </div>
</template>

<style>
*, *::before, *::after { box-sizing: border-box; }

html, body, #app, .app {
    height: 100%;
    margin: 0;
    padding: 0;
}

body {
    font-family: var(--vscode-font-family);
    font-size: var(--vscode-font-size);
    color: var(--vscode-foreground);
    background: transparent;
}

.loading {
    padding: 20px;
    color: var(--vscode-descriptionForeground);
    font-size: 0.85em;
}

input, textarea, button, select {
    font-family: inherit;
    font-size: inherit;
}

input, textarea {
    background: var(--vscode-input-background);
    color: var(--vscode-input-foreground);
    border: 1px solid var(--vscode-input-border, transparent);
    outline: none;
    appearance: none;
    -webkit-appearance: none;
}

input:focus, textarea:focus { border-color: var(--vscode-focusBorder); }

button {
    cursor: pointer;
    background: var(--vscode-button-background);
    color: var(--vscode-button-foreground);
    border: none;
    padding: 4px 12px;
    height: 26px;
}

button:hover { background: var(--vscode-button-hoverBackground); }

button.secondary {
    background: var(--vscode-button-secondaryBackground);
    color: var(--vscode-button-secondaryForeground);
}

button.secondary:hover { background: var(--vscode-button-secondaryHoverBackground); }

button:disabled { opacity: 0.5; cursor: default; }
</style>
