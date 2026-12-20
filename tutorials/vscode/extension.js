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

// The dies tutorials' VS Code extension. Its view in the activity bar lists
// the course's lessons and gauges, and each opens in a webview panel of its
// own, whose page mentor serves: the extension runs `mentor serve --stdio` in
// the tutorials module and relays messages between it and the panels, one
// JSON object a line. Nothing listens on a network port.
//
// The panels share one mentor, and one gopls through it. The extension
// routes each response to the panel that asked, and shares gopls among the
// panels' language clients: the first initializes it, and the others are
// given its answer; their requests' ids are made unique; and the requests
// gopls makes of a client are answered here, once.

const vscode = require('vscode');
const cp = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const path = require('path');

const MODULE = 'module reconciler.io/dies/tutorials\n';
const VIEW_TYPE = 'diesTutorials';

let output;
let mentor;
let mentorRoot;
let tree;
// gaugeTree is the view of the gauges, beside the course's
let gaugeTree;

// requests of the extension's own
const pending = new Map();
let nextId = 1;

// the open panels, by their route's key
const panels = new Map();
let nextPanel = 1;
// requests of the panels to mentor, by the id they're sent with
const routes = new Map();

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

function startMentor(root) {
	if (mentor) {
		return mentor;
	}
	output.appendLine(`Starting go run ./mentor serve --stdio in ${root}`);
	const proc = cp.spawn('go', ['run', './mentor', 'serve', '--stdio'], { cwd: root });
	mentor = proc;
	mentorRoot = root;
	lspReset();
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
		output.appendLine(`mentor exited: ${code}`);
		if (mentor === proc) {
			mentor = undefined;
			for (const { reject } of pending.values()) {
				reject(new Error('mentor exited'));
			}
			pending.clear();
			routes.clear();
			broadcast({ method: 'disconnected', params: { code } });
		}
	});
	proc.on('error', (err) => output.appendLine(`mentor: ${err.message}`));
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
	if (msg.method === undefined && msg.id !== undefined) {
		// a response to the extension's own request
		if (pending.has(msg.id)) {
			const { resolve, reject } = pending.get(msg.id);
			pending.delete(msg.id);
			if (msg.error) {
				reject(new Error(msg.error));
			} else {
				resolve(msg.result);
			}
			return;
		}
		// or to a panel's
		const r = routes.get(msg.id);
		if (r) {
			routes.delete(msg.id);
			r.panel.post({ ...msg, id: r.id });
			if (r.method === 'test') {
				// a lesson's done once its tests pass
				tree.refresh();
			}
		}
		return;
	}
	if (msg.method === 'lsp') {
		lspFromServer(msg.params);
		return;
	}
	if (msg.method === 'error') {
		output.appendLine(`mentor: ${msg.params}`);
	}
	broadcast(msg);
}

function broadcast(msg) {
	for (const p of panels.values()) {
		p.post(msg);
	}
}

function send(msg) {
	if (!mentor) {
		throw new Error('mentor isn\'t running');
	}
	mentor.stdin.write(JSON.stringify(msg) + '\n');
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

// ---- gopls, shared by the panels ----

let lsp;

function lspReset() {
	lsp = {
		nextId: 1,
		routes: new Map(), // the id a request is sent to gopls with → { panel, id }
		init: null, // gopls's answer to initialize
		initId: null, // the id of initialize, while gopls answers it
		waiting: [], // the panels that asked to initialize meanwhile
		initialized: false,
	};
}

function lspSend(msg) {
	send({ method: 'lsp', params: msg });
}

function lspFromPanel(panel, msg) {
	if (msg.method === undefined) {
		// a client's answer to a request of gopls's, which the extension
		// answered already
		return;
	}
	if (msg.id === undefined) {
		switch (msg.method) {
			case 'initialized':
				if (lsp.initialized) {
					return;
				}
				lsp.initialized = true;
				break;
			case 'exit':
				return;
			case 'textDocument/didOpen':
				panel.docs.add(msg.params.textDocument.uri);
				break;
			case 'textDocument/didClose':
				panel.docs.delete(msg.params.textDocument.uri);
				break;
		}
		lspSend(msg);
		return;
	}
	const reply = (result) => panel.post({ method: 'lsp', params: { jsonrpc: '2.0', id: msg.id, result } });
	if (msg.method === 'initialize') {
		if (lsp.init) {
			reply(lsp.init);
			return;
		}
		lsp.waiting.push(reply);
		if (lsp.initId !== null) {
			return;
		}
		lsp.initId = `x${lsp.nextId++}`;
		lspSend({ ...msg, id: lsp.initId });
		return;
	}
	if (msg.method === 'shutdown') {
		reply(null);
		return;
	}
	const id = `x${lsp.nextId++}`;
	lsp.routes.set(id, { panel, id: msg.id });
	lspSend({ ...msg, id });
}

function lspFromServer(msg) {
	if (msg.id !== undefined && msg.method === undefined) {
		if (msg.id === lsp.initId) {
			lsp.init = msg.result;
			lsp.initId = null;
			for (const reply of lsp.waiting.splice(0)) {
				reply(lsp.init);
			}
			return;
		}
		const r = lsp.routes.get(msg.id);
		if (r) {
			lsp.routes.delete(msg.id);
			r.panel.post({ method: 'lsp', params: { ...msg, id: r.id } });
		}
		return;
	}
	if (msg.id !== undefined) {
		// a request of gopls's own: answer what a client would, and
		// nothing else
		let result = null;
		if (msg.method === 'workspace/configuration') {
			result = ((msg.params && msg.params.items) || []).map(() => null);
		}
		lspSend({ jsonrpc: '2.0', id: msg.id, result });
		return;
	}
	broadcast({ method: 'lsp', params: msg });
}

// ---- the panels ----

function routeKey(route) {
	return route.page === 'gauge' ? `gauge:${route.name}` : `lesson:${route.dir}`;
}

// Panel is a lesson's or a gauge's webview panel.
class Panel {
	constructor(context, webviewPanel, route) {
		this.id = nextPanel++;
		this.panel = webviewPanel;
		this.docs = new Set(); // the documents its client opened with gopls
		this.context = context;
		this.show(route);
		this.panel.onDidDispose(() => this.dispose(), null, context.subscriptions);
		this.panel.onDidChangeViewState(() => {
			if (this.panel.active) {
				tree.reveal(this.route);
			}
		}, null, context.subscriptions);
		this.panel.webview.onDidReceiveMessage((msg) => this.fromWebview(msg), null, context.subscriptions);
	}

	// show makes the panel the route's: its title, icon and key.
	show(route) {
		this.route = route;
		this.key = routeKey(route);
		this.panel.title = tree.title(route);
		this.panel.iconPath = vscode.Uri.file(path.join(this.context.extensionPath, 'media', route.page === 'gauge' ? 'gauge.svg' : 'lesson.svg'));
		panels.set(this.key, this);
	}

	// replace shows another lesson or gauge in the panel, in place of its
	// own, which the page saved first. A route another panel shows already
	// is that panel's: it shows, and this one closes.
	replace(route) {
		const key = routeKey(route);
		if (key === this.key) {
			return;
		}
		const existing = panels.get(key);
		if (existing) {
			existing.panel.reveal();
			this.panel.dispose();
			return;
		}
		if (panels.get(this.key) === this) {
			panels.delete(this.key);
		}
		this.closeDocs();
		// what the page before asked is no longer the page's to answer
		for (const [id, r] of routes) {
			if (r.panel === this) {
				routes.delete(id);
			}
		}
		for (const [id, r] of lsp.routes) {
			if (r.panel === this) {
				lsp.routes.delete(id);
			}
		}
		this.show(route);
		this.load();
		tree.reveal(route);
	}

	post(msg) {
		this.panel.webview.postMessage(msg);
	}

	async load() {
		const webview = this.panel.webview;
		webview.options = { enableScripts: true };
		webview.html = `<!DOCTYPE html><html><body style="font-family: var(--vscode-font-family); padding: 2em">
			<p>Starting the tutorials… The first start compiles mentor, which takes a moment.</p></body></html>`;
		try {
			startMentor(findRoot() || mentorRoot);
			const nonce = crypto.randomBytes(24).toString('hex');
			const { html } = await request('page', { nonce });
			// the page shows the panel's route
			const route = JSON.stringify(this.route).replace(/[&"<>]/g, (c) => `&#${c.charCodeAt(0)};`);
			webview.html = html.replace('<main id="app"', `<main id="app" data-route="${route}"`);
		} catch (err) {
			output.show(true);
			webview.html = `<!DOCTYPE html><html><body style="font-family: var(--vscode-font-family); padding: 2em">
				<p>The tutorials couldn't start: ${String(err.message).replace(/[<&]/g, (c) => (c === '<' ? '&lt;' : '&amp;'))}</p>
				<p>The Dies Tutorials output has more. <em>Dies Tutorials: Restart</em> tries again.</p></body></html>`;
		}
	}

	fromWebview(msg) {
		switch (msg.method) {
			case 'openFile': {
				// a path of the tutorials, or an absolute one, such as a
				// definition gopls found in the module cache
				const file = path.resolve(mentorRoot || findRoot(), String(msg.params.path));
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
			case 'open':
				// another lesson or gauge, in its own panel, or with
				// replace, in this one
				if (msg.params.route.page === 'course') {
					vscode.commands.executeCommand('diesTutorials.course.focus');
				} else if (msg.params.replace) {
					this.replace(msg.params.route);
				} else {
					openRoute(this.context, msg.params.route);
				}
				return;
			case 'reload':
				restart();
				return;
			case 'lsp':
				try {
					lspFromPanel(this, msg.params);
				} catch (err) {
					output.appendLine(`lsp: ${err.message}`);
				}
				return;
		}
		try {
			if (msg.id !== undefined) {
				const id = `p${this.id}-${msg.id}`;
				routes.set(id, { panel: this, id: msg.id, method: msg.method });
				send({ ...msg, id });
			} else {
				send(msg);
			}
		} catch (err) {
			if (msg.id !== undefined) {
				routes.delete(`p${this.id}-${msg.id}`);
				this.post({ id: msg.id, result: null, error: err.message });
			}
		}
	}

	dispose() {
		if (panels.get(this.key) === this) {
			panels.delete(this.key);
		}
		this.closeDocs();
	}

	// closeDocs closes the documents the panel's client left open with
	// gopls.
	closeDocs() {
		if (mentor) {
			for (const uri of this.docs) {
				try {
					lspSend({ jsonrpc: '2.0', method: 'textDocument/didClose', params: { textDocument: { uri } } });
				} catch {
					// mentor stopped
				}
			}
		}
		this.docs.clear();
	}
}

let extensionContext;

function openRoute(context, route) {
	context = context || extensionContext;
	if (!findRoot()) {
		vscode.window.showErrorMessage('Dies Tutorials: open the dies repository, or its tutorials directory, to start.');
		return;
	}
	const existing = panels.get(routeKey(route));
	if (existing) {
		existing.panel.reveal();
		return;
	}
	const webviewPanel = vscode.window.createWebviewPanel(VIEW_TYPE, tree.title(route), vscode.ViewColumn.Active, {
		enableScripts: true,
		retainContextWhenHidden: true,
	});
	const p = new Panel(context, webviewPanel, route);
	p.load();
	tree.load().catch(() => {});
}

function restart() {
	if (mentor) {
		const old = mentor;
		mentor = undefined;
		old.kill();
	}
	for (const p of panels.values()) {
		p.docs.clear();
		p.load();
	}
	tree.refresh();
}

// ---- the view of the course ----

// CourseTree lists the course's lessons, by part, and its gauges.
class CourseTree {
	constructor() {
		this.emitter = new vscode.EventEmitter();
		this.onDidChangeTreeData = this.emitter.event;
		this.data = null;
		this.view = null;
		this.items = new Map(); // a route's key → its item
	}

	refresh() {
		this.data = null;
		this.emitter.fire();
	}

	// load loads the course, and its lessons and gauges as the view's
	// items, by part.
	async load() {
		if (!this.data) {
			this.data = (async () => {
				startMentor(findRoot());
				const [course, gauges] = await Promise.all([
					request('course'),
					request('gauges').then((r) => r.gauges || [], () => []),
				]);
				this.items.clear();
				const groups = [];
				let group;
				for (const l of course.lessons) {
					const part = l.part || 'Lessons';
					if (!group || group.label !== part) {
						group = { kind: 'group', label: part, children: [] };
						groups.push(group);
					}
					const route = { page: 'lesson', dir: l.dir };
					const item = { kind: 'lesson', route, lesson: l, current: l.dir === course.current, parent: group, title: `${l.number}. ${l.title}` };
					this.items.set(routeKey(route), item);
					group.children.push(item);
				}
				// the gauges, in a view of their own: see GaugeTree
				const gaugeItems = gauges.map((p) => {
					const route = { page: 'gauge', name: p.name };
					const item = { kind: 'gauge', route, gauge: p, title: p.title };
					this.items.set(routeKey(route), item);
					return item;
				});
				for (const g of groups) {
					g.expanded = g.children.some((c) => c.current);
				}
				// panels opened before the course loaded take its titles
				for (const p of panels.values()) {
					p.panel.title = this.title(p.route);
				}
				const done = course.lessons.filter((l) => l.done).length;
				return { course, groups, done, gauges: gaugeItems };
			})();
			this.data.catch((err) => {
				output.appendLine(`course: ${err.message}`);
				this.data = null;
			});
		}
		return this.data;
	}

	title(route) {
		const item = this.items.get(routeKey(route));
		if (item) {
			return item.title;
		}
		return route.page === 'gauge' ? route.name : route.dir;
	}

	async getChildren(parent) {
		if (parent) {
			return parent.children || [];
		}
		try {
			const { course, groups, done } = await this.load();
			if (this.view) {
				this.view.description = `${done} of ${course.lessons.length} done`;
			}
			return groups;
		} catch (err) {
			return [{ kind: 'error', label: `The tutorials couldn't start: ${err.message}` }];
		}
	}

	getParent(el) {
		return el.parent;
	}

	getTreeItem(el) {
		switch (el.kind) {
			case 'group': {
				const item = new vscode.TreeItem(el.label, el.expanded ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed);
				item.id = `group:${el.label}`;
				return item;
			}
			case 'lesson': {
				const l = el.lesson;
				const item = new vscode.TreeItem(el.title);
				item.id = routeKey(el.route);
				item.description = `${l.minutes} min`;
				item.tooltip = `${el.title}${l.done ? ' — done' : el.current ? ' — up next' : ''}`;
				item.iconPath = l.done
					? new vscode.ThemeIcon('pass-filled', new vscode.ThemeColor('testing.iconPassed'))
					: el.current ? new vscode.ThemeIcon('play-circle') : new vscode.ThemeIcon('circle-large-outline');
				item.command = { command: 'diesTutorials.openRoute', title: 'Open', arguments: [el.route] };
				return item;
			}
			case 'gauge': {
				const item = new vscode.TreeItem(el.title);
				item.id = routeKey(el.route);
				item.tooltip = `A gauge: step through what ${el.route.name}'s code does to its dies`;
				item.iconPath = new vscode.ThemeIcon('debug-step-over');
				item.command = { command: 'diesTutorials.openRoute', title: 'Open', arguments: [el.route] };
				return item;
			}
			default:
				return new vscode.TreeItem(el.label);
		}
	}

	// reveal selects a route's item, in its view, as its panel becomes
	// active.
	reveal(route) {
		const item = this.items.get(routeKey(route));
		const view = item && item.kind === 'gauge' ? gaugeTree && gaugeTree.view : this.view;
		if (view && view.visible && item) {
			view.reveal(item, { select: true, focus: false }).then(undefined, () => {});
		}
	}

	async current() {
		const { course } = await this.load();
		return { page: 'lesson', dir: course.current };
	}
}

// GaugeTree lists the course's gauges, in a view of their own beside the
// course's, as the course loads them.
class GaugeTree {
	constructor(course) {
		this.course = course;
		this.emitter = new vscode.EventEmitter();
		this.onDidChangeTreeData = this.emitter.event;
		this.view = null;
		course.onDidChangeTreeData(() => this.emitter.fire());
	}

	async getChildren(parent) {
		if (parent) {
			return [];
		}
		try {
			const { gauges } = await this.course.load();
			if (this.view) {
				this.view.description = gauges.length ? `${gauges.length}` : undefined;
			}
			return gauges;
		} catch {
			// the course's view says why
			return [];
		}
	}

	getParent() {
		return undefined;
	}

	getTreeItem(el) {
		return this.course.getTreeItem(el);
	}
}

// open shows the view of the course, and opens the lesson up next.
async function open(context) {
	if (!findRoot()) {
		vscode.window.showErrorMessage('Dies Tutorials: open the dies repository, or its tutorials directory, to start.');
		return;
	}
	vscode.commands.executeCommand('diesTutorials.course.focus');
	try {
		openRoute(context, await tree.current());
	} catch (err) {
		output.appendLine(`open: ${err.message}`);
		output.show(true);
	}
}

function activate(context) {
	extensionContext = context;
	output = vscode.window.createOutputChannel('Dies Tutorials');
	tree = new CourseTree();
	lspReset();
	const root = findRoot();
	vscode.commands.executeCommand('setContext', 'diesTutorials.available', !!root);
	const view = vscode.window.createTreeView('diesTutorials.course', { treeDataProvider: tree, showCollapseAll: true });
	tree.view = view;
	gaugeTree = new GaugeTree(tree);
	const gaugeView = vscode.window.createTreeView('diesTutorials.gauges', { treeDataProvider: gaugeTree });
	gaugeTree.view = gaugeView;
	context.subscriptions.push(
		output,
		view,
		gaugeView,
		vscode.commands.registerCommand('diesTutorials.open', () => open(context)),
		vscode.commands.registerCommand('diesTutorials.openRoute', (route) => openRoute(context, route)),
		vscode.commands.registerCommand('diesTutorials.refresh', () => tree.refresh()),
		vscode.commands.registerCommand('diesTutorials.restart', () => restart()),
		// panels open when the window closed open again, as they were
		vscode.window.registerWebviewPanelSerializer(VIEW_TYPE, {
			async deserializeWebviewPanel(webviewPanel, state) {
				const route = state && state.route;
				if (!route || route.page === 'course' || !findRoot()) {
					webviewPanel.dispose();
					return;
				}
				const p = new Panel(context, webviewPanel, route);
				p.context = context;
				tree.load().catch(() => {});
				await p.load();
			},
		}),
	);
	if (!root) {
		return;
	}
	const item = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 100);
	item.text = '$(mortar-board) Dies Tutorials';
	item.tooltip = 'Open the dies tutorials';
	item.command = 'diesTutorials.open';
	item.show();
	context.subscriptions.push(item);
	if (vscode.workspace.getConfiguration('diesTutorials').get('openOnStartup') && panels.size === 0) {
		// after restored panels have had their chance
		setTimeout(() => {
			if (panels.size === 0) {
				open(context);
			}
		}, 1000);
	}
}

function deactivate() {
	if (mentor) {
		mentor.kill();
	}
}

module.exports = { activate, deactivate };
