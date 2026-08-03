import * as vscode from 'vscode';
import { listServers } from './agent/client';
import { ensureAgent } from './agent/manager';
import { registerAllCommands } from './commands/index';
import { SetupPanel } from './ui/panels/SetupPanel';

export async function activate(context: vscode.ExtensionContext): Promise<void> {
    let agentPort: number;
    try {
        agentPort = await ensureAgent(context);
    } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e);
        vscode.window.showErrorMessage(`res-remote: ${msg}`);
        return;
    }

    const getPort = async (): Promise<number> => agentPort;

    const servers = await listServers(agentPort).catch(() => []);
    if (servers.length === 0) {
        SetupPanel.show(context, agentPort);
    }

    for (const d of registerAllCommands(context, getPort)) {
        context.subscriptions.push(d);
    }
}

export function deactivate(): void {}
