import * as vscode from 'vscode';
import { addServer } from '../../agent/client';
import { getBaseWebviewOptions, getNonce } from '../webview';

export class SetupPanel {
    private static current: SetupPanel | undefined;

    private readonly panel: vscode.WebviewPanel;
    private readonly disposables: vscode.Disposable[] = [];

    private constructor(
        private readonly ctx: vscode.ExtensionContext,
        private readonly agentPort: number,
    ) {
        this.panel = vscode.window.createWebviewPanel(
            'res-remote-setup',
            'Res-Remote: Setup',
            vscode.ViewColumn.Beside,
            getBaseWebviewOptions(ctx),
        );
        this.panel.webview.html = this.getHtml();
        this.panel.onDidDispose(() => this.dispose(), null, this.disposables);
        this.panel.webview.onDidReceiveMessage(
            (msg: unknown) => this.handleMessage(msg),
            null,
            this.disposables,
        );
    }

    static show(ctx: vscode.ExtensionContext, agentPort: number): void {
        if (SetupPanel.current) {
            SetupPanel.current.panel.reveal();
            return;
        }
        SetupPanel.current = new SetupPanel(ctx, agentPort);
    }

    private async handleMessage(msg: unknown): Promise<void> {
        const m = msg as { command: string; field?: string; data?: Record<string, string> };
        if (m.command === 'browse') {
            const uris = await vscode.window.showOpenDialog({ canSelectMany: false });
            if (uris?.[0]) {
                this.panel.webview.postMessage({ command: 'filePicked', field: m.field, path: uris[0].fsPath });
            }
        } else if (m.command === 'addServer' && m.data) {
            try {
                await addServer(this.agentPort, {
                    name: m.data.name,
                    addr: m.data.addr,
                    cert_file: m.data.cert_file || undefined,
                    key_file: m.data.key_file || undefined,
                    ca_file: m.data.ca_file || undefined,
                });
                vscode.window.showInformationMessage('Server added!');
                this.panel.dispose();
            } catch (e: unknown) {
                const msg = e instanceof Error ? e.message : String(e);
                this.panel.webview.postMessage({ command: 'error', message: msg });
            }
        }
    }

    private dispose(): void {
        SetupPanel.current = undefined;
        this.panel.dispose();
        for (const d of this.disposables) { d.dispose(); }
    }

    private getHtml(): string {
        const nonce = getNonce();
        return `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'nonce-${nonce}';">
<style>
  body { font-family: var(--vscode-font-family); padding: 20px; color: var(--vscode-foreground); }
  h2 { margin-top: 0; }
  label { display: block; margin-top: 12px; font-size: 13px; }
  input { width: 100%; box-sizing: border-box; padding: 4px 6px; margin-top: 4px;
    background: var(--vscode-input-background); color: var(--vscode-input-foreground);
    border: 1px solid var(--vscode-input-border, #ccc); }
  .row { display: flex; gap: 6px; align-items: flex-end; }
  .row input { flex: 1; }
  button { padding: 4px 10px; cursor: pointer; background: var(--vscode-button-background);
    color: var(--vscode-button-foreground); border: none; }
  button:hover { background: var(--vscode-button-hoverBackground); }
  .submit { margin-top: 20px; }
  #error { color: var(--vscode-errorForeground); margin-top: 12px; min-height: 1em; }
</style>
</head>
<body>
<h2>Add Server</h2>
<form id="form">
  <label>Display name
    <input id="name" type="text" required>
  </label>
  <label>Server address (host:port)
    <input id="addr" type="text" required>
  </label>
  <label>Cert file
    <div class="row">
      <input id="certFile" type="text">
      <button type="button" data-field="certFile">Browse</button>
    </div>
  </label>
  <label>Key file
    <div class="row">
      <input id="keyFile" type="text">
      <button type="button" data-field="keyFile">Browse</button>
    </div>
  </label>
  <label>CA file
    <div class="row">
      <input id="caFile" type="text">
      <button type="button" data-field="caFile">Browse</button>
    </div>
  </label>
  <button class="submit" type="submit">Add Server</button>
  <div id="error"></div>
</form>
<script nonce="${nonce}">
  const vscode = acquireVsCodeApi();

  document.querySelectorAll('button[data-field]').forEach(btn => {
    btn.addEventListener('click', () => {
      vscode.postMessage({ command: 'browse', field: btn.dataset.field });
    });
  });

  document.getElementById('form').addEventListener('submit', e => {
    e.preventDefault();
    document.getElementById('error').textContent = '';
    vscode.postMessage({
      command: 'addServer',
      data: {
        name: document.getElementById('name').value,
        addr: document.getElementById('addr').value,
        cert_file: document.getElementById('certFile').value,
        key_file: document.getElementById('keyFile').value,
        ca_file: document.getElementById('caFile').value,
      },
    });
  });

  window.addEventListener('message', e => {
    const msg = e.data;
    if (msg.command === 'filePicked') {
      document.getElementById(msg.field === 'certFile' ? 'certFile'
        : msg.field === 'keyFile' ? 'keyFile' : 'caFile').value = msg.path;
    } else if (msg.command === 'error') {
      document.getElementById('error').textContent = msg.message;
    }
  });
</script>
</body>
</html>`;
    }
}
