import * as vscode from 'vscode';
import { SetupPanel } from '../ui/panels/SetupPanel';

export function registerAddServer(
    ctx: vscode.ExtensionContext,
    getPort: () => Promise<number>,
): vscode.Disposable {
    return vscode.commands.registerCommand('res-remote.addServer', async () => {
        const port = await getPort();
        SetupPanel.show(ctx, port);
    });
}
