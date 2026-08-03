import * as fs from 'fs';
import * as https from 'https';
import * as os from 'os';
import * as path from 'path';
import * as semver from 'semver';
import * as vscode from 'vscode';

export const AGENT_MIN_VERSION = '0.1.0';
const REPO = 'EikenDram/res-remote';

function platformSuffix(): string {
    const plat = process.platform === 'win32' ? 'windows'
        : process.platform === 'darwin' ? 'darwin'
        : 'linux';
    const arch = process.arch === 'arm64' ? 'arm64' : 'amd64';
    return `${plat}-${arch}`;
}

function binaryName(): string {
    return process.platform === 'win32' ? 'res-remote-agent.exe' : 'res-remote-agent';
}

export async function ensureBinary(ctx: vscode.ExtensionContext): Promise<string> {
    const setting = vscode.workspace.getConfiguration('res-remote').get<string>('agentPath');
    if (setting) {
        return setting;
    }

    const sideload = path.join(os.homedir(), '.res-remote', 'bin', binaryName());
    if (fs.existsSync(sideload)) {
        return sideload;
    }

    const cached = path.join(ctx.globalStorageUri.fsPath, 'bin', binaryName());
    if (fs.existsSync(cached)) {
        return cached;
    }

    return download(ctx, AGENT_MIN_VERSION);
}

export async function download(ctx: vscode.ExtensionContext, version: string): Promise<string> {
    const ext = process.platform === 'win32' ? '.exe' : '';
    const url = `https://github.com/${REPO}/releases/download/v${version}/res-remote-agent-${platformSuffix()}${ext}`;
    const outDir = path.join(ctx.globalStorageUri.fsPath, 'bin');
    const outPath = path.join(outDir, binaryName());
    const tmpPath = outPath + '.tmp';

    await fs.promises.mkdir(outDir, { recursive: true });

    await vscode.window.withProgress(
        { location: vscode.ProgressLocation.Notification, title: 'Downloading res-remote-agent...' },
        () => downloadFile(url, tmpPath),
    );

    await fs.promises.rename(tmpPath, outPath);
    await fs.promises.chmod(outPath, 0o755);
    return outPath;
}

function downloadFile(url: string, dest: string): Promise<void> {
    return new Promise((resolve, reject) => {
        const file = fs.createWriteStream(dest);
        https.get(url, (res) => {
            if (res.statusCode && res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
                file.close();
                downloadFile(res.headers.location, dest).then(resolve, reject);
                return;
            }
            res.pipe(file);
            file.on('finish', () => file.close(() => resolve()));
            file.on('error', reject);
        }).on('error', reject);
    });
}

export async function checkVersion(port: number, ctx: vscode.ExtensionContext): Promise<void> {
    let agentVersion: string;
    try {
        const resp = await fetch(`http://127.0.0.1:${port}/version`);
        if (!resp.ok) {
            return;
        }
        ({ version: agentVersion } = await resp.json() as { version: string });
    } catch {
        return;
    }

    const coerced = semver.coerce(agentVersion);
    if (!coerced || !semver.satisfies(coerced, `^${AGENT_MIN_VERSION}`)) {
        const choice = await vscode.window.showWarningMessage(
            `res-remote agent version ${agentVersion} is incompatible (need ^${AGENT_MIN_VERSION})`,
            'Download compatible version',
        );
        if (choice) {
            await download(ctx, AGENT_MIN_VERSION);
        }
    }
}
