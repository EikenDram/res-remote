import * as vscode from 'vscode';
import { registerAddServer } from './addServer';

export function registerAllCommands(
    ctx: vscode.ExtensionContext,
    getPort: () => Promise<number>,
): vscode.Disposable[] {
    return [registerAddServer(ctx, getPort)];
}
