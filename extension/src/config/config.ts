import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';

export interface ServerConfig {
    name: string;
    addr: string;
    cert_file?: string;
    key_file?: string;
    ca_file?: string;
    error?: string;
}

export interface AgentConfig {
    servers: ServerConfig[];
    port?: number;
}

export interface LockfileData {
    pid: number;
    port: number;
}

export function configPath(): string {
    return path.join(os.homedir(), '.res-remote', 'config.json');
}

export function lockfilePath(): string {
    return path.join(os.homedir(), '.res-remote', 'agent.lock');
}

export function readConfig(): AgentConfig {
    try {
        return JSON.parse(fs.readFileSync(configPath(), 'utf-8')) as AgentConfig;
    } catch {
        return { servers: [] };
    }
}

export function readLockfile(): LockfileData | null {
    try {
        return JSON.parse(fs.readFileSync(lockfilePath(), 'utf-8')) as LockfileData;
    } catch {
        return null;
    }
}
