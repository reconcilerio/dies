/*
Copyright 2026 the original author or authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// The dies tutorials' VS Code extension. It shows the course in a webview,
// whose page tutor serves: the extension runs `tutor serve --stdio` in the
// tutorials module and relays messages between it and the webview, one JSON
// object a line. Nothing listens on a network port.

const vscode = require('vscode');
const cp = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const MODULE = 'module reconciler.io/dies/tutorials\n';

let output;
let panel;
let tutor;
let tutorRoot;
let pending = new Map();
let nextId = 1;

function findRoot() {
	for (const folder of vscode.workspace.workspaceFolders || []) {
		for (const dir of [folder.uri.fsPath, path.join(folder.uri.fsPath, 'tutorials')]) {
			try {
				if (fs.readFileSync(path.join(dir, 'go.mod'), 'utf8').startsWith(MODULE)) {
					return dir;
				}
			} catch {
				// not this one
			}
		}
	}
	return undefined;
}

function startTutor(root) {
	if (tutor) {
		return tutor;
	}
	output.appendLine(`Starting go run ./tutor serve --stdio in ${root}`);
	const proc = cp.spawn('go', ['run', './tutor', 'serve', '--stdio'], { cwd: root });
	tutor = proc;
	tutorRoot = root;
	let buffer = '';
	proc.stdout.setEncoding('utf8');
	proc.stdout.on('data', (chunk) => {
		buffer += chunk;
		let nl;
		while ((nl = buffer.indexOf('\n')) >= 0) {
			const line = buffer.slice(0, nl);
			buffer = buffer.slice(nl + 1);
			if (line.trim()) {
				receive(line);
			}
		}
	});
	proc.stderr.setEncoding('utf8');
	proc.stderr.on('data', (chunk) => output.append(chunk));
	proc.on('exit', (code) => {
		output.appendLine(`tutor exited: ${code}`);
		if (tutor === proc) {
			tutor = undefined;
			for (const { reject } of pending.values()) {
				reject(new Error('tutor exited'));
			}
			pending.clear();
			if (panel) {
				panel.webview.postMessage({ method: 'disconnected', params: { code } });
			}
		}
	});
	proc.on('error', (err) => output.appendLine(`tutor: ${err.message}`));
	return proc;
}

function receive(line) {
	let msg;
	try {
		msg = JSON.parse(line);
	} catch {
		output.appendLine(line);
		return;
	}
	// a response to the extension's own request
	if (typeof msg.id === 'string' && msg.id.startsWith('ext-') && pending.has(msg.id)) {
		const { resolve, reject } = pending.get(msg.id);
		pending.delete(msg.id);
		if (msg.error) {
			reject(new Error(msg.error));
		} else {
			resolve(msg.result);
		}
		return;
	}
	if (msg.method === 'error') {
		output.appendLine(`tutor: ${msg.params}`);
	}
	if (panel) {
		panel.webview.postMessage(msg);
	}
}

function send(msg) {
	if (!tutor) {
		throw new Error('tutor isn\'t running');
	}
	tutor.stdin.write(JSON.stringify(msg) + '\n');
}

function request(method, params) {
	const id = `ext-${nextId++}`;
	return new Promise((resolve, reject) => {
		pending.set(id, { resolve, reject });
		try {
			send({ id, method, params });
		} catch (err) {
			pending.delete(id);
			reject(err);
		}
	});
}

async function open(context) {
	const root = findRoot();
	if (!root) {
		vscode.window.showErrorMessage('Dies Tutorials: open the dies repository, or its tutorials directory, to start.');
		return;
	}
	if (panel) {
		panel.reveal();
		return;
	}
	panel = vscode.window.createWebviewPanel('diesTutorials', 'Dies Tutorials', vscode.ViewColumn.One, {
		enableScripts: true,
		retainContextWhenHidden: true,
	});
	panel.onDidDispose(() => {
		panel = undefined;
	}, null, context.subscriptions);
	panel.webview.onDidReceiveMessage((msg) => fromWebview(msg, root), null, context.subscriptions);
	await load(root);
}

async function load(root) {
	panel.webview.html = `<!DOCTYPE html><html><body style="font-family: var(--vscode-font-family); padding: 2em">
		<p>Starting the tutorials… The first start compiles tutor, which takes a moment.</p></body></html>`;
	try {
		startTutor(root);
		const nonce = crypto.randomBytes(24).toString('hex');
		const { html } = await request('page', { nonce });
		panel.webview.html = html;
	} catch (err) {
		output.show(true);
		panel.webview.html = `<!DOCTYPE html><html><body style="font-family: var(--vscode-font-family); padding: 2em">
			<p>The tutorials couldn't start: ${String(err.message).replace(/[<&]/g, (c) => (c === '<' ? '&lt;' : '&amp;'))}</p>
			<p>The Dies Tutorials output has more. <em>Dies Tutorials: Restart</em> tries again.</p></body></html>`;
	}
}

function fromWebview(msg, root) {
	switch (msg.method) {
		case 'openFile': {
			// a path of the tutorials, or an absolute one, such as a
			// definition gopls found in the module cache
			const file = path.resolve(root, String(msg.params.path));
			const opts = { viewColumn: vscode.ViewColumn.Beside, preview: true };
			if (msg.params.line) {
				const pos = new vscode.Position(msg.params.line - 1, 0);
				opts.selection = new vscode.Range(pos, pos);
			}
			const uri = vscode.Uri.file(file);
			if (file.endsWith('.md')) {
				vscode.commands.executeCommand('markdown.showPreview', uri);
			} else {
				vscode.window.showTextDocument(uri, opts);
			}
			return;
		}
		case 'openExternal':
			if (/^https:\/\//.test(msg.params.url)) {
				vscode.env.openExternal(vscode.Uri.parse(msg.params.url));
			}
			return;
		case 'reload':
			restart(root);
			return;
	}
	try {
		send(msg);
	} catch (err) {
		if (msg.id !== undefined && panel) {
			panel.webview.postMessage({ id: msg.id, result: null, error: err.message });
		}
	}
}

function restart(root) {
	if (tutor) {
		const old = tutor;
		tutor = undefined;
		old.kill();
	}
	if (panel) {
		load(root || tutorRoot);
	}
}

function activate(context) {
	output = vscode.window.createOutputChannel('Dies Tutorials');
	context.subscriptions.push(
		output,
		vscode.commands.registerCommand('diesTutorials.open', () => open(context)),
		vscode.commands.registerCommand('diesTutorials.restart', () => restart(findRoot())),
	);
	if (!findRoot()) {
		return;
	}
	const item = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 100);
	item.text = '$(mortar-board) Dies Tutorials';
	item.tooltip = 'Open the dies tutorials';
	item.command = 'diesTutorials.open';
	item.show();
	context.subscriptions.push(item);
	if (vscode.workspace.getConfiguration('diesTutorials').get('openOnStartup')) {
		open(context);
	}
}

function deactivate() {
	if (tutor) {
		tutor.kill();
	}
}

module.exports = { activate, deactivate };
