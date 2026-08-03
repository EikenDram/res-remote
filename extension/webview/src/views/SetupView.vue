<script setup lang="ts">
import { ref, onMounted, onUnmounted } from 'vue'
import { vscode, log } from '../vscode'
import { agentFetch } from '../agentApi'

defineProps<{ agentPort: number }>()
const emit = defineEmits<{ serverAdded: [] }>()

const name = ref('')
const addr = ref('')
const bundleFile = ref('')
const error = ref('')

function browse() {
    vscode.postMessage({ command: 'browseFile', field: 'bundleFile' })
}

function onMessage(e: MessageEvent) {
    const msg = e.data as { command: string; path?: string }
    if (msg.command === 'filePicked') bundleFile.value = msg.path ?? ''
}

async function submit() {
    error.value = ''
    log(`addServer name=${name.value} addr=${addr.value}`)
    try {
        const res = await agentFetch('/servers', {
            method: 'POST',
            body: { name: name.value, addr: addr.value, bundle_file: bundleFile.value || undefined },
        })
        if (!res.ok) {
            const data = await res.json().catch(() => ({}))
            const msg = (data as { error?: string }).error ?? `Error ${res.status}`
            log(`addServer error: ${msg}`)
            error.value = msg
            return
        }
        emit('serverAdded')
    } catch (e) {
        const msg = e instanceof Error ? e.message : String(e)
        log(`addServer failed: ${msg}`)
        error.value = msg
    }
}

onMounted(() => window.addEventListener('message', onMessage))
onUnmounted(() => window.removeEventListener('message', onMessage))
</script>

<template>
    <div class="setup">
        <h2>Add Server</h2>
        <form @submit.prevent="submit">
            <div class="field">
                <label for="name">Display name</label>
                <input id="name" v-model="name" type="text" required>
            </div>
            <div class="field">
                <label for="addr">Server address (host:port)</label>
                <input id="addr" v-model="addr" type="text" placeholder="example.com:7777" required>
            </div>
            <div class="field">
                <label for="bundleFile">Bundle file (.bundle)</label>
                <div class="file-row">
                    <input id="bundleFile" v-model="bundleFile" type="text" placeholder="Optional">
                    <button type="button" class="secondary" @click="browse">Browse</button>
                </div>
            </div>
            <div class="actions">
                <button type="submit">Add Server</button>
            </div>
            <div v-if="error" class="error">{{ error }}</div>
        </form>
    </div>
</template>

<style scoped>
.setup { padding: 20px; }

h2 { margin: 0 0 20px; font-size: 1.1em; font-weight: 600; }

.field { margin-bottom: 12px; }

.field label {
    display: block;
    margin-bottom: 4px;
    font-size: 0.85em;
    color: var(--vscode-descriptionForeground);
}

.field input { width: 100%; padding: 4px 8px; height: 26px; }

.file-row { display: flex; gap: 4px; }
.file-row input { flex: 1; }

.actions { margin-top: 20px; }

.error { color: var(--vscode-errorForeground); margin-top: 10px; font-size: 0.85em; }
</style>
