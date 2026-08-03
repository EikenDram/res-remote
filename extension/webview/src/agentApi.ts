import { vscode } from './vscode'

let nextId = 0
const pending = new Map<string, (msg: AgentResponse) => void>()

interface AgentResponse { ok: boolean; status: number; data: unknown; error?: string }

export interface AgentResult { ok: boolean; status: number; json(): Promise<unknown> }

export function handleAgentResponse(id: string, msg: AgentResponse): void {
    const cb = pending.get(id)
    if (!cb) return
    pending.delete(id)
    cb(msg)
}

export function agentFetch(path: string, options?: { method?: string; body?: unknown }): Promise<AgentResult> {
    return new Promise((resolve, reject) => {
        const id = String(nextId++)
        pending.set(id, (msg) => {
            if (msg.error) { reject(new Error(msg.error)); return }
            resolve({ ok: msg.ok, status: msg.status, json: () => Promise.resolve(msg.data) })
        })
        vscode.postMessage({ command: 'agentRequest', id, method: options?.method ?? 'GET', path, body: options?.body })
    })
}
