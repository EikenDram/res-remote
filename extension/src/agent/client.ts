export interface ServerInfo {
    name: string;
    addr: string;
    error?: string;
}

export interface AddServerRequest {
    name: string;
    addr: string;
    cert_file?: string;
    key_file?: string;
    ca_file?: string;
}

export async function listServers(port: number): Promise<ServerInfo[]> {
    const resp = await fetch(`http://127.0.0.1:${port}/servers`);
    if (!resp.ok) {
        throw new Error(`listServers: ${resp.status}`);
    }
    return resp.json() as Promise<ServerInfo[]>;
}

export async function addServer(port: number, s: AddServerRequest): Promise<void> {
    const resp = await fetch(`http://127.0.0.1:${port}/servers`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(s),
    });
    if (!resp.ok) {
        const body = await resp.json().catch(() => ({})) as { error?: string };
        throw new Error(body.error ?? `addServer: ${resp.status}`);
    }
}
