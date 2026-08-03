import * as vscode from 'vscode';
import { ensureAgent } from './agent/manager';
import { registerAllCommands } from './commands/index';
import { ChatView } from './ui/views/ChatView';

export const out = vscode.window.createOutputChannel('Res-Remote');

export async function activate(context: vscode.ExtensionContext): Promise<void> {
    out.appendLine('Activating res-remote...');
    let agentPort: number;
    try {
        agentPort = await ensureAgent(context);
        out.appendLine(`Agent running on port ${agentPort}`);
    } catch (e: unknown) {
        const msg = e instanceof Error ? e.message : String(e);
        out.appendLine(`Error: ${msg}`);
        vscode.window.showErrorMessage(`res-remote: ${msg}`);
        return;
    }

    const getPort = async (): Promise<number> => agentPort;

    const chatView = new ChatView(context, agentPort);
    context.subscriptions.push(
        vscode.window.registerWebviewViewProvider(ChatView.viewId, chatView),
    );

    for (const d of registerAllCommands(context, getPort, chatView)) {
        context.subscriptions.push(d);
    }
}

export function deactivate(): void {}
