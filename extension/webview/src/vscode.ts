declare function acquireVsCodeApi(): {
    postMessage(msg: unknown): void;
    getState(): unknown;
    setState(state: unknown): void;
};

export const vscode = acquireVsCodeApi();

export function log(message: string): void {
    vscode.postMessage({ command: 'log', message });
}
