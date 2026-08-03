import * as vscode from 'vscode';
import { out } from '../../extension';
import { getBaseWebviewOptions } from '../webview';

export class ChatView implements vscode.WebviewViewProvider {
    static readonly viewId = 'res-remote.chat';

    private view?: vscode.WebviewView;

    constructor(
        private readonly ctx: vscode.ExtensionContext,
        private readonly agentPort: number,
    ) {}

    resolveWebviewView(webviewView: vscode.WebviewView): void {
        this.view = webviewView;
        webviewView.webview.options = getBaseWebviewOptions(this.ctx);
        webviewView.webview.html = this.getHtml(webviewView.webview);

        const selectionListener = vscode.window.onDidChangeTextEditorSelection(e => {
            const sel = e.textEditor.selection;
            const text = e.textEditor.document.getText(sel);
            if (text.trim()) {
                webviewView.webview.postMessage({
                    command: 'selectionChanged',
                    selection: {
                        text,
                        file: e.textEditor.document.uri.fsPath,
                        line: sel.start.line + 1,
                    },
                });
            } else {
                webviewView.webview.postMessage({ command: 'selectionChanged', selection: null });
            }
        });

        webviewView.onDidDispose(() => selectionListener.dispose());

        webviewView.webview.onDidReceiveMessage((msg: unknown) => this.handleMessage(msg));
    }

    postAddServer(): void {
        this.view?.webview.postMessage({ command: 'addServer' });
    }

    private async handleMessage(msg: unknown): Promise<void> {
        const m = msg as { command: string };
        if (m.command === 'ready') {
            this.view?.webview.postMessage({ command: 'init', agentPort: this.agentPort });
        } else if (m.command === 'agentRequest') {
            const { id, method, path, body } = m as { command: string; id: string; method: string; path: string; body?: unknown };
            try {
                const resp = await fetch(`http://127.0.0.1:${this.agentPort}${path}`, {
                    method,
                    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
                    body: body !== undefined ? JSON.stringify(body) : undefined,
                });
                let data: unknown = null;
                if (resp.headers.get('content-type')?.includes('application/json')) {
                    data = await resp.json().catch(() => null);
                }
                this.view?.webview.postMessage({ command: 'agentResponse', id, ok: resp.ok, status: resp.status, data });
            } catch (e) {
                this.view?.webview.postMessage({ command: 'agentResponse', id, ok: false, status: 0, error: String(e) });
            }
        } else if (m.command === 'openFile') {
            const { path, line } = m as { command: string; path: string; line?: number };
            const uri = vscode.Uri.file(path);
            const doc = await vscode.workspace.openTextDocument(uri);
            const editor = await vscode.window.showTextDocument(doc, { preview: true });
            if (line) {
                const pos = new vscode.Position(line - 1, 0);
                editor.selection = new vscode.Selection(pos, pos);
                editor.revealRange(new vscode.Range(pos, pos));
            }
        } else if (m.command === 'log') {
            const { message } = m as { command: string; message: string };
            out.appendLine(`[webview] ${message}`);
        } else if (m.command === 'browseFile') {
            const { field } = m as { command: string; field: string };
            const uris = await vscode.window.showOpenDialog({ canSelectMany: false });
            if (uris?.[0]) {
                this.view?.webview.postMessage({ command: 'filePicked', field, path: uris[0].fsPath });
            }
        }
    }

    private getHtml(webview: vscode.Webview): string {
        const distUri = vscode.Uri.joinPath(this.ctx.extensionUri, 'dist', 'webview');
        const scriptUri = webview.asWebviewUri(vscode.Uri.joinPath(distUri, 'webview.js'));
        const styleUri = webview.asWebviewUri(vscode.Uri.joinPath(distUri, 'webview.css'));
        const csp = webview.cspSource;
        return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src ${csp}; script-src ${csp}; connect-src http://127.0.0.1:* ws://127.0.0.1:*;">
<link rel="stylesheet" href="${styleUri}">
</head>
<body>
<div id="app"></div>
<script type="module" src="${scriptUri}"></script>
</body>
</html>`;
    }
}
