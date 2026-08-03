import * as vscode from 'vscode';
import { ChatView } from '../ui/views/ChatView';

export function registerAddServer(
    chatView: ChatView,
): vscode.Disposable {
    return vscode.commands.registerCommand('res-remote.addServer', () => {
        chatView.postAddServer();
    });
}
