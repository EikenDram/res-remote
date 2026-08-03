import * as vscode from 'vscode';
import { ChatView } from '../ui/views/ChatView';
import { registerAddServer } from './addServer';

export function registerAllCommands(
    _ctx: vscode.ExtensionContext,
    _getPort: () => Promise<number>,
    chatView: ChatView,
): vscode.Disposable[] {
    return [registerAddServer(chatView)];
}
