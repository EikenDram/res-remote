import * as cp from 'child_process';
import * as vscode from 'vscode';
import { readLockfile } from '../config/config';
import { checkVersion, ensureBinary } from './downloader';

export async function isRunning(port: number): Promise<boolean> {
    try {
        const resp = await fetch(`http://127.0.0.1:${port}/servers`);
        return resp.ok;
    } catch {
        return false;
    }
}

export async function ensureAgent(ctx: vscode.ExtensionContext): Promise<number> {
    const lock = readLockfile();
    if (lock && await isRunning(lock.port)) {
        await checkVersion(lock.port, ctx);
        return lock.port;
    }

    const binaryPath = await ensureBinary(ctx);
    cp.spawn(binaryPath, [], { detached: true, stdio: 'ignore' }).unref();

    const port = await pollForAgent(5000);
    await checkVersion(port, ctx);
    return port;
}

async function pollForAgent(timeoutMs: number): Promise<number> {
    const deadline = Date.now() + timeoutMs;
    while (Date.now() < deadline) {
        await delay(100);
        const lock = readLockfile();
        if (lock && await isRunning(lock.port)) {
            return lock.port;
        }
    }
    throw new Error('res-remote agent failed to start within 5 seconds');
}

function delay(ms: number): Promise<void> {
    return new Promise(resolve => setTimeout(resolve, ms));
}
