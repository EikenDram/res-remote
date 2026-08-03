import * as crypto from 'crypto';
import * as vscode from 'vscode';

export function getNonce(): string {
    return crypto.randomBytes(16).toString('hex');
}

export function getBaseWebviewOptions(ctx: vscode.ExtensionContext): vscode.WebviewOptions {
    return {
        enableScripts: true,
        localResourceRoots: [ctx.extensionUri],
    };
}
