// The web view of the dies tutorials: the course, and a page a lesson, its
// README with an editor of each task in place of its list of tasks. Each
// editor shows its task's fragment of the lesson's real file, under the
// file's imports, saves to it as you type, completes and checks your Go
// through gopls, and runs its task's tests.
//
// It runs in a VS Code webview, and talks to tutor serve --stdio through the
// extension, with postMessage.

(function () {
	'use strict';

	const vscode = acquireVsCodeApi();
	const MONACO = 'https://cdn.jsdelivr.net/npm/monaco-editor@0.52.2/min';
	const app = document.getElementById('app');
	const banner = document.getElementById('banner');

	// ---- messages with tutor ----

	let nextId = 1;
	const pending = new Map();
	const handlers = {};

	function call(method, params) {
		const id = nextId++;
		return new Promise((resolve, reject) => {
			pending.set(id, { resolve, reject });
			vscode.postMessage({ id, method, params });
		});
	}

	window.addEventListener('message', (e) => {
		const msg = e.data;
		if (msg.id !== undefined && msg.method === undefined) {
			const p = pending.get(msg.id);
			if (p) {
				pending.delete(msg.id);
				if (msg.error) {
					p.reject(new Error(msg.error));
				} else {
					p.resolve(msg.result);
				}
			}
			return;
		}
		const h = handlers[msg.method];
		if (h) {
			h(msg.params);
		}
	});

	let lsp;
	let root = '';
	let page = null;

	handlers.lsp = (msg) => lsp && lsp.receive(msg);
	handlers.error = (msg) => {
		console.error('tutor:', msg);
		if (String(msg).startsWith('lsp:')) {
			showBanner(String(msg).replace(/^lsp: /, ''));
		}
	};
	handlers.disconnected = () => {
		showBanner('tutor stopped. ', el('button', { onclick: () => vscode.postMessage({ method: 'reload' }) }, 'Restart'));
	};
	handlers.fileChanged = (p) => page && page.fileChanged && page.fileChanged(p);
	handlers.generated = (p) => page && page.generated && page.generated(p);

	function openFile(path, line) {
		vscode.postMessage({ method: 'openFile', params: { path, line } });
	}

	// ---- DOM ----

	function el(tag, attrs, ...children) {
		const e = document.createElement(tag);
		for (const [k, v] of Object.entries(attrs || {})) {
			if (v === undefined || v === null || v === false) {
				continue;
			}
			if (k.startsWith('on')) {
				e.addEventListener(k.slice(2), v);
			} else if (k === 'html') {
				e.innerHTML = v;
			} else {
				e.setAttribute(k, v === true ? '' : v);
			}
		}
		for (const c of children.flat()) {
			if (c !== undefined && c !== null && c !== false) {
				e.append(c instanceof Node ? c : document.createTextNode(String(c)));
			}
		}
		return e;
	}

	function showBanner(...content) {
		banner.replaceChildren(...content);
		banner.hidden = false;
	}

	// inline is markdown of a line, such as a test's message or hint, with
	// its `code` formatted
	function inline(text) {
		return el('span', { html: marked.parseInline(text || '') });
	}

	// ---- Monaco ----

	window.MonacoEnvironment = {
		getWorkerUrl() {
			const src = `self.MonacoEnvironment = { baseUrl: '${MONACO}/' };\nimportScripts('${MONACO}/vs/base/worker/workerMain.js');`;
			return URL.createObjectURL(new Blob([src], { type: 'text/javascript' }));
		},
	};

	function defineTheme() {
		const cls = document.body.classList;
		const dark = cls.contains('vscode-dark') || cls.contains('vscode-high-contrast');
		const css = getComputedStyle(document.documentElement);
		const colors = {};
		const bg = css.getPropertyValue('--vscode-editor-background').trim();
		if (/^#[0-9a-f]{3,8}$/i.test(bg)) {
			colors['editor.background'] = bg;
		}
		monaco.editor.defineTheme('tutor', { base: dark ? 'vs-dark' : 'vs', inherit: true, rules: [], colors });
		monaco.editor.setTheme('tutor');
	}

	function editorFontSize() {
		const v = parseInt(getComputedStyle(document.documentElement).getPropertyValue('--vscode-editor-font-size'), 10);
		return v > 0 ? v : 13;
	}

	require.config({ paths: { vs: `${MONACO}/vs` } });
	require(['vs/editor/editor.main'], boot, (err) => {
		app.replaceChildren(el('p', { class: 'notice error' },
			`The editor couldn't load from ${MONACO}: ${err && err.message}. The tutorials need the internet for it.`));
	});

	// the editors' popups, such as completions, are fixed to the window:
	// close them as the page scrolls away from them
	window.addEventListener('scroll', () => {
		for (const ed of monaco.editor.getEditors()) {
			if (ed.hasTextFocus()) {
				ed.trigger('scroll', 'hideSuggestWidget');
				ed.trigger('scroll', 'closeParameterHints');
			}
		}
	}, { passive: true });

	async function boot() {
		defineTheme();
		new MutationObserver(defineTheme).observe(document.body, { attributes: true, attributeFilter: ['class'] });
		lsp = new LSPClient((msg) => vscode.postMessage({ method: 'lsp', params: msg }));
		lsp.register((path, line) => openFile(path, line));
		lsp.onDiagnostics((uri) => page && page.diagnosticsChanged && page.diagnosticsChanged(uri));
		let course;
		try {
			course = await call('course');
		} catch (err) {
			app.replaceChildren(el('p', { class: 'notice error' }, `tutor: ${err.message}`));
			return;
		}
		root = course.root;
		lsp.start(root);
		const state = vscode.getState();
		navigate(state && state.route ? state.route : { page: 'course' });
	}

	async function navigate(route) {
		if (page) {
			await page.leave();
		}
		vscode.setState({ route });
		window.scrollTo(0, 0);
		page = route.page === 'lesson' ? new LessonPage(route.dir) : new CoursePage();
	}

	// ---- links ----

	// resolve joins a path relative to a directory of the tutorials, both
	// slash-separated, as a path relative to the tutorials.
	function resolve(dir, rel) {
		const out = [];
		for (const part of (dir ? dir.split('/') : []).concat(rel.split('/'))) {
			if (part === '' || part === '.') {
				continue;
			}
			if (part === '..' && out.length > 0 && out[out.length - 1] !== '..') {
				out.pop();
			} else {
				out.push(part);
			}
		}
		return out.join('/');
	}

	// rewriteLinks makes a README's links work in the page: to a lesson, its
	// page; to a file, VS Code; to the web, the browser.
	function rewriteLinks(container, dir) {
		for (const a of container.querySelectorAll('a[href]')) {
			const href = a.getAttribute('href');
			a.removeAttribute('href');
			a.setAttribute('role', 'link');
			a.title = href;
			a.addEventListener('click', (e) => {
				e.preventDefault();
				if (/^https?:\/\//.test(href)) {
					vscode.postMessage({ method: 'openExternal', params: { url: href } });
					return;
				}
				if (href.startsWith('#')) {
					return;
				}
				const path = resolve(dir, href.split('#')[0]);
				const lesson = path.match(/^lessons\/(\d+-[a-z0-9-]+)(\/README\.md)?$/);
				if (lesson) {
					navigate({ page: 'lesson', dir: lesson[1] });
				} else {
					openFile(path);
				}
			});
		}
	}

	// forPage swaps a README's text for the terminal for its text for this
	// page. Both are HTML comments, which GitHub hides: what's between
	// <!-- cli --> and <!-- /cli --> is removed, and <!-- gui text --> is
	// replaced by its text, as markdown. Either may be blocks or inline.
	function forPage(container) {
		const walker = document.createTreeWalker(container, NodeFilter.SHOW_COMMENT);
		const comments = [];
		while (walker.nextNode()) {
			comments.push(walker.currentNode);
		}
		for (const c of comments) {
			const text = c.data.trim();
			if (text === 'cli') {
				let n = c.nextSibling;
				while (n && !(n.nodeType === Node.COMMENT_NODE && n.data.trim() === '/cli')) {
					const next = n.nextSibling;
					n.remove();
					n = next;
				}
				if (n) {
					n.remove();
				}
				c.remove();
			} else if (/^gui\s/.test(text)) {
				const md = text.replace(/^gui\s+/, '');
				const block = c.parentNode === container;
				const tmpl = document.createElement('template');
				tmpl.innerHTML = block ? marked.parse(md) : marked.parseInline(md);
				c.replaceWith(tmpl.content);
			}
		}
	}

	function colorize(container) {
		for (const code of container.querySelectorAll('pre > code.language-go')) {
			monaco.editor.colorize(code.textContent.replace(/\n+$/, ''), 'go', { tabSize: 4 }).then((html) => {
				code.innerHTML = html;
			});
		}
	}

	// ---- the course ----

	class CoursePage {
		constructor() {
			this.render();
		}

		async render() {
			const course = await call('course');
			const done = course.lessons.filter((l) => l.done).length;
			const nodes = [
				el('h1', {}, 'Learn dies'),
				el('p', {}, 'Hands-on lessons, from the first blank to jigs and observers. Each lesson explains a topic, then gives you code to finish, with tests that say what’s still wrong.'),
				progress(done, course.lessons.length, `${done} of ${course.lessons.length} lessons done`),
			];
			let part;
			let list;
			for (const l of course.lessons) {
				if (l.part !== part || !list) {
					part = l.part;
					nodes.push(el('h2', {}, part || 'Lessons'));
					list = el('ul', { class: 'lessons' });
					nodes.push(list);
				}
				const cls = l.done ? 'done' : l.dir === course.current ? 'current' : '';
				list.append(el('li', { class: cls, onclick: () => navigate({ page: 'lesson', dir: l.dir }) },
					el('span', { class: 'mark' }, l.done ? '✓' : l.dir === course.current ? '▶' : '·'),
					el('span', { class: 'num' }, `${l.number}.`),
					el('span', { class: 'title' }, l.title),
					el('span', { class: 'minutes' }, `${l.minutes} min`)));
			}
			app.replaceChildren(el('div', { class: 'course' }, nodes));
		}

		async leave() {}
	}

	function progress(done, total, label) {
		const pct = total ? Math.round((100 * done) / total) : 0;
		return el('div', { class: 'progress' },
			el('div', { class: 'bar' }, el('div', { style: `width: ${pct}%` })),
			el('span', { class: 'label' }, label));
	}

	// pinned keeps the page's scroll targets, such as a task scrolled to,
	// clear of a header that's pinned to the top: --head-height is its
	// height, which the stylesheet's scroll-padding-top uses.
	let headObserver;
	function pinned(head) {
		if (headObserver) {
			headObserver.disconnect();
		}
		headObserver = new ResizeObserver(() => {
			document.documentElement.style.setProperty('--head-height', `${head.offsetHeight}px`);
		});
		headObserver.observe(head);
	}

	// ---- a lesson ----

	class LessonPage {
		constructor(dir) {
			this.dir = dir;
			this.models = {}; // file → model
			this.cards = new Map(); // task → TaskCard
			this.saveTimers = {};
			this.dirty = new Set();
			this.remote = false;
			this.disposables = [];
			this.load().catch((err) => app.replaceChildren(el('p', { class: 'notice error' }, err.message)));
		}

		async load() {
			const data = await call('lesson', { dir: this.dir });
			if (page !== this) {
				return;
			}
			this.data = data;
			this.fragments = data.fragments || {};
			this.imports = data.imports || [];

			for (const [file, content] of Object.entries(data.files)) {
				const uri = monaco.Uri.file(`${root}/${data.path}/${file}`);
				const old = monaco.editor.getModel(uri);
				if (old) {
					old.dispose();
				}
				const model = monaco.editor.createModel(content, 'go', uri);
				model.updateOptions({ tabSize: 4, insertSpaces: false });
				this.models[file] = model;
				lsp.open(model);
				this.disposables.push(model.onDidChangeContent(() => {
					if (!this.remote) {
						this.scheduleSave(file);
					}
					this.refreshViews(file);
				}));
			}

			const article = el('article', { class: 'readme', html: marked.parse(data.readme) });
			forPage(article);
			rewriteLinks(article, data.path);
			colorize(article);

			const nav = el('div', { class: 'nav' },
				el('a', { onclick: () => navigate({ page: 'course' }) }, '← All lessons'),
				el('span', { class: 'spacer' }),
				data.prev ? el('a', { onclick: () => navigate({ page: 'lesson', dir: data.prev }) }, '‹ Previous') : null,
				data.next ? el('a', { onclick: () => navigate({ page: 'lesson', dir: data.next }) }, 'Next ›') : null);

			// the navigation, title and progress stay at the top as the page
			// scrolls, unless the window is too short for them to
			this.progressEl = el('div');
			const head = el('header', { class: 'lesson-head' }, nav, article.querySelector('h1'), this.progressEl);
			pinned(head);

			this.placeTasks(article);
			this.placeCheck(article);

			const nodes = [head];
			if (data.fragmentError) {
				nodes.push(el('p', { class: 'notice error' }, `The lesson's editors couldn't be cut: ${data.fragmentError}`));
			}
			nodes.push(article);
			app.replaceChildren(...nodes);

			for (const card of this.allCards()) {
				card.mount();
			}
			this.updateProgress();
			this.checkQuietly();
		}

		// placeTasks puts a card of each task in place of the README's list
		// of tasks.
		placeTasks(article) {
			// a lesson whose tasks follow the ideas they try: each a paragraph
			// that starts **Task N.**
			const marked = [...article.querySelectorAll('p')].filter((p) => p.firstChild
				&& p.firstChild === p.firstElementChild
				&& p.firstElementChild.tagName === 'STRONG'
				&& /^Task \d+\.$/.test(p.firstElementChild.textContent.trim()));
			let first = null;
			let last = null;
			if (marked.length > 0) {
				for (const p of marked) {
					const n = parseInt(p.firstElementChild.textContent.match(/\d+/)[0], 10);
					p.firstElementChild.remove();
					const card = this.newCard(n, `<p>${p.innerHTML.trim()}</p>`);
					if (/put it together/i.test(sectionOf(p))) {
						card.markFinal();
					}
					p.replaceWith(card.el);
					first = first || card.el;
					last = card.el;
				}
				// tasks the README doesn't place go after the last it does
				for (const t of this.data.tasks) {
					if (!this.cards.has(t.number)) {
						const card = this.newCard(t.number, '');
						last.after(card.el);
						last = card.el;
					}
				}
			} else {
				// a lesson that lists its tasks under "Your task"
				const heading = [...article.querySelectorAll('h2')].find((h) => /your task/i.test(h.textContent));
				const container = el('div', { class: 'tasks' });
				let list = null;
				if (heading) {
					for (let n = heading.nextElementSibling; n && n.tagName !== 'H2'; n = n.nextElementSibling) {
						if (n.tagName === 'OL') {
							list = n;
							break;
						}
					}
				}
				if (list) {
					const start = parseInt(list.getAttribute('start') || '1', 10);
					[...list.children].forEach((li, i) => {
						container.append(this.newCard(start + i, li.innerHTML).el);
					});
					list.replaceWith(container);
				} else if (heading) {
					let end = heading;
					while (end.nextElementSibling && end.nextElementSibling.tagName !== 'H2') {
						end = end.nextElementSibling;
					}
					end.after(container);
				} else {
					article.append(el('h2', {}, 'Your task'), container);
				}
				for (const t of this.data.tasks) {
					if (!this.cards.has(t.number)) {
						container.append(this.newCard(t.number, '').el);
					}
				}
				first = container.firstElementChild;
				last = container;
			}
			// the packages the tasks can use, before the first of them
			if (this.imports.length > 0 && first) {
				this.importsCard = new ImportsCard(this);
				first.before(this.importsCard.el);
			}
			this.tasksEl = last;
		}

		// allCards is the cards of the tasks, and of the imports.
		allCards() {
			return [this.importsCard, ...this.cards.values()].filter(Boolean);
		}

		newCard(n, html) {
			const card = new TaskCard(this, n, html);
			this.cards.set(n, card);
			return card;
		}

		// placeCheck puts a check of the whole lesson in place of the README's
		// section about tutor test.
		placeCheck(article) {
			const heading = [...article.querySelectorAll('h2')].find((h) => /^check it/i.test(h.textContent.trim()));
			this.summary = el('div', { class: 'summary' });
			this.checkButton = el('button', { onclick: () => this.check() }, 'Check the whole lesson');
			const panel = el('div', { class: 'check' },
				this.checkButton,
				el('span', { class: 'muted' }, ' runs every task’s tests, as tutor test does, and marks the lesson done when they pass.'),
				this.summary);
			if (heading) {
				while (heading.nextElementSibling && heading.nextElementSibling.tagName !== 'H2') {
					heading.nextElementSibling.remove();
				}
				heading.after(panel);
			} else {
				this.tasksEl.after(el('h2', {}, 'Check it'), panel);
			}
		}

		// updateProgress shows a segment of the bar for each task, in order:
		// green when it passes, red when it fails, and a gap while it's still
		// to do. A segment scrolls to its task.
		updateProgress() {
			if (!this.progressEl) {
				return;
			}
			const cards = [...this.cards.values()].sort((a, b) => a.n - b.n);
			const done = cards.filter((c) => c.state === 'pass').length;
			const failing = cards.filter((c) => c.state === 'fail').length;
			const states = { pass: 'passes', fail: 'fails', todo: 'to do' };
			const segments = cards.map((c) => {
				const t = this.data.tasks.find((t) => t.number === c.n);
				return el('button', {
					class: `segment ${c.state}`,
					title: `Task ${c.n}${t ? `: ${t.title}` : ''} (${states[c.state] || 'to do'})`,
					'aria-label': `Go to task ${c.n}, which ${c.state === 'todo' ? 'is to do' : states[c.state]}`,
					onclick: () => c.el.scrollIntoView({ behavior: 'smooth', block: 'start' }),
				});
			});
			const label = [`${done} of ${cards.length} tasks`];
			if (failing > 0) {
				label.push(`${failing} failing`);
			}
			label.push(`about ${this.data.minutes} min`);
			this.progressEl.replaceChildren(el('div', { class: 'progress' },
				el('div', { class: 'bar segmented' }, segments),
				el('span', { class: 'label' }, label.join(' · '))));
		}

		// ---- saving ----

		scheduleSave(file) {
			this.dirty.add(file);
			clearTimeout(this.saveTimers[file]);
			this.saveTimers[file] = setTimeout(() => this.save(file), 400);
			this.setSaveStatus('Unsaved…');
		}

		async save(file) {
			clearTimeout(this.saveTimers[file]);
			const model = this.models[file];
			if (!model || model.isDisposed()) {
				return;
			}
			const version = model.getVersionId();
			const content = model.getValue();
			try {
				const r = await call('save', { dir: this.dir, file, content });
				if (!model.isDisposed()) {
					lsp.saved(model);
				}
				if (!model.isDisposed() && model.getVersionId() === version) {
					this.dirty.delete(file);
					if (r.fragments) {
						this.applyFragments(r.fragments, r.imports);
					}
				}
				this.setSaveStatus(this.dirty.size ? 'Unsaved…' : `Saved to ${file}`);
				if (!this.dirty.size) {
					this.autoCheck();
				}
			} catch (err) {
				this.setSaveStatus(`Couldn't save: ${err.message}`);
			}
		}

		async flush() {
			await Promise.all([...this.dirty].map((f) => this.save(f)));
		}

		setSaveStatus(text) {
			for (const card of this.cards.values()) {
				card.statusEl.textContent = text;
			}
		}

		applyFragments(fragments, imports) {
			this.fragments = fragments;
			if (imports) {
				this.imports = imports;
			}
			for (const card of this.allCards()) {
				card.applySpans();
			}
		}

		refreshViews(file) {
			if (this.refreshQueued) {
				return;
			}
			this.refreshQueued = true;
			requestAnimationFrame(() => {
				this.refreshQueued = false;
				for (const card of this.allCards()) {
					card.refresh();
				}
			});
		}

		async fileChanged({ dir, file, content }) {
			const model = this.models[file];
			if (dir !== this.dir || !model || model.getValue() === content) {
				return;
			}
			if (this.dirty.has(file)) {
				// the page's edits are newer; they're saved over it
				return;
			}
			this.remote = true;
			try {
				model.pushEditOperations([], [{ range: model.getFullModelRange(), text: content }], () => null);
			} finally {
				this.remote = false;
			}
			const r = await call('fragments', { dir: this.dir });
			if (r) {
				this.applyFragments(r.fragments, r.imports);
			}
			this.autoCheck();
		}

		// generated shows what diegen made of a save. Dies generated show in
		// the editors' completions, with no message, which would move the page
		// and close the completions as the learner types. Code that doesn't
		// compile yet, mid-edit, is the editor's to show, so diegen's failure
		// on it is kept quiet, until a task is run, which reports it. Either
		// takes away a banner of an earlier failure.
		generated(p) {
			if (p.dir !== this.dir) {
				return;
			}
			if (p.ok || p.compileError) {
				if (this.diegenFailure && banner.contains(this.diegenFailure)) {
					banner.hidden = true;
				}
			} else {
				this.diegenFailure = el('strong', {}, 'diegen couldn’t generate your dies: ');
				showBanner(this.diegenFailure, el('pre', {}, (p.output || []).join('\n')));
			}
		}

		diagnosticsChanged(uri) {
			for (const card of this.cards.values()) {
				card.showElsewhere(uri);
			}
		}

		// reveal shows a line of a file, relative to the tutorials, in the
		// editor of a task that shows it, preferring one card, or else in VS
		// Code.
		reveal(path, line, prefer) {
			const prefix = `${this.data.path}/`;
			const file = path.startsWith(prefix) ? path.slice(prefix.length) : null;
			const cards = [prefer, ...this.allCards()].filter(Boolean);
			for (const card of cards) {
				if (file && card.showLine(file, line)) {
					return;
				}
			}
			openFile(path, line);
		}

		// ---- tests ----

		async run(n) {
			await this.flush();
			return call('test', { dir: this.dir, task: n });
		}

		async check() {
			this.checkButton.disabled = true;
			this.summary.replaceChildren(el('span', { class: 'spinner' }), ' Running every task’s tests…');
			try {
				const r = await this.run(0);
				this.applyReport(r, 0, false);
			} catch (err) {
				this.summary.replaceChildren(el('p', { class: 'notice error' }, err.message));
			} finally {
				this.checkButton.disabled = false;
			}
		}

		// checkQuietly runs every task's tests as the page opens, to show
		// what's done already, without reporting what isn't.
		checkQuietly() {
			this.autoCheck();
		}

		// autoCheck runs every task's tests quietly, as the page opens and
		// after each save: a task that passes turns green, and one that
		// doesn't reports nothing until it's run. A check asked for while one
		// runs runs once more after it, and a result of code that's changed
		// since it started is dropped, as the next check replaces it.
		async autoCheck() {
			this.autoPending = true;
			if (this.autoRunning) {
				return;
			}
			this.autoRunning = true;
			try {
				while (this.autoPending && page === this && !this.dirty.size) {
					this.autoPending = false;
					let r;
					try {
						r = await call('test', { dir: this.dir, task: 0 });
					} catch (err) {
						// shown when a task is run
						continue;
					}
					if (page === this && !this.autoPending && !this.dirty.size) {
						this.applyReport(r, 0, true);
					}
				}
			} finally {
				this.autoRunning = false;
			}
		}

		// applyReport shows a test run: of a task, n, or of the whole lesson,
		// 0. quiet shows what passed, without reporting what didn't.
		applyReport(r, n, quiet) {
			if (r.kind === 'tested') {
				for (const t of r.tasks || []) {
					const card = this.cards.get(t.task);
					if (card) {
						card.showTest(t, quiet && t.task !== n);
					}
				}
			} else {
				// the tests didn't run, so nothing can be said to pass
				for (const card of this.cards.values()) {
					if (card.n !== n) {
						card.unpass();
					}
				}
			}
			this.updateProgress();
			if (n > 0) {
				const card = this.cards.get(n);
				if (r.kind !== 'tested') {
					card.showProblem(r);
				} else if (!(r.tasks || []).some((t) => t.task === n)) {
					card.showMessage('fail', `The tests have no task ${n}.`);
				}
				return;
			}
			if (quiet) {
				if (r.done) {
					this.data.done = true;
					this.summary.replaceChildren(this.doneBanner(r));
				}
				return;
			}
			if (r.kind !== 'tested') {
				this.summary.replaceChildren(problem(r, this));
				return;
			}
			const tasks = r.tasks || [];
			const done = tasks.filter((t) => t.result === 'pass').length;
			if (r.done) {
				this.data.done = true;
				this.summary.replaceChildren(this.doneBanner(r));
				return;
			}
			const failing = tasks.filter((t) => t.result !== 'pass');
			this.summary.replaceChildren(
				el('p', {}, `${done} of ${tasks.length} tasks done. `,
					...failing.slice(0, 1).map((t) => el('a', { onclick: () => this.cards.get(t.task).el.scrollIntoView({ behavior: 'smooth', block: 'start' }) }, `Go to task ${t.task}`))));
		}

		doneBanner(r) {
			return el('div', { class: 'done-banner' },
				el('strong', {}, `✓ Lesson ${this.data.number} is done.`), ' ',
				r.next
					? el('a', { onclick: () => navigate({ page: 'lesson', dir: r.next }) }, 'On to the next lesson →')
					: 'That’s the whole course!');
		}

		async leave() {
			await this.flush().catch(() => {});
			for (const card of this.allCards()) {
				card.dispose();
			}
			for (const d of this.disposables) {
				d.dispose();
			}
			for (const model of Object.values(this.models)) {
				model.dispose();
			}
			banner.hidden = true;
		}
	}

	// sectionOf returns the title of the section an element is in: the
	// heading before it.
	function sectionOf(e) {
		for (let n = e.previousElementSibling; n; n = n.previousElementSibling) {
			if (/^H[12]$/.test(n.tagName)) {
				return n.textContent;
			}
		}
		return '';
	}

	// problem shows a test run that didn't get as far as the tests: a build
	// that failed, dies that couldn't be generated, or a failure outside the
	// tasks.
	function problem(r, lesson, card) {
		const nodes = [];
		switch (r.kind) {
			case 'build':
				nodes.push(el('div', { class: 'headline fail' }, '✗ Your code doesn’t compile yet'));
				nodes.push(el('ul', { class: 'build-errors' }, (r.buildErrors || []).map((e) => el('li', {},
					e.file
						? el('a', { onclick: () => lesson.reveal(e.file, e.line, card) }, `${e.file.split('/').pop()}:${e.line}${e.col ? `:${e.col}` : ''}`)
						: null,
					e.file ? ': ' : '', e.message))));
				break;
			case 'unmarked':
				nodes.push(el('div', { class: 'headline fail' }, '✗ No dies to generate yet'));
				break;
			case 'diegen':
				nodes.push(el('div', { class: 'headline fail' }, '✗ diegen couldn’t generate your dies'));
				nodes.push(el('pre', {}, (r.output || []).join('\n')));
				break;
			case 'outside':
				nodes.push(el('div', { class: 'headline fail' }, '✗ The tests failed outside of the tasks'));
				nodes.push(el('pre', {}, (r.output || []).join('\n')));
				break;
		}
		for (const h of r.hints || []) {
			nodes.push(el('div', { class: 'hint' }, inline(h)));
		}
		return el('div', {}, nodes);
	}

	function failureEl(f) {
		const details = f.details || [];
		let pre = null;
		if (details.length) {
			pre = el('pre');
			let inDiff = false;
			for (const line of details) {
				if (/^diff \(/.test(line)) {
					inDiff = true;
				}
				let cls;
				if (inDiff && /^\s*-/.test(line)) {
					cls = 'del';
				} else if (inDiff && /^\s*\+/.test(line)) {
					cls = 'add';
				}
				pre.append(el('span', { class: cls }, line), '\n');
			}
		}
		return el('div', { class: 'failure' },
			el('div', { class: 'message' }, f.message ? inline(f.message) : (f.panic ? 'Your code panicked.' : 'The test failed:')),
			pre,
			(f.hints || []).map((h) => el('div', { class: 'hint' }, inline(h))));
	}

	// ---- a task ----

	class TaskCard {
		constructor(lesson, n, html) {
			this.lesson = lesson;
			this.n = n;
			this.state = 'todo';
			this.editors = []; // { file, model, editor, container, decorations }
			this.build(html);
		}

		// build makes the card's elements: the task's text, its editors, and
		// its tests' results.
		build(html) {
			const { lesson, n } = this;
			const t = lesson.data.tasks.find((t) => t.number === n);
			this.iconEl = el('span', { class: 'icon' }, '○');
			this.editorsEl = el('div');
			this.elsewhereEl = el('div', { class: 'elsewhere' });
			this.runButton = el('button', { onclick: () => this.run(), title: 'Ctrl/Cmd+Enter in the editor' }, `▶ Run task ${n}`);
			this.compareButton = el('button', { class: 'secondary', onclick: () => this.compare() }, 'Compare with solution');
			this.hintButton = el('button', { class: 'secondary', onclick: () => this.hint() });
			this.hintsEl = el('div', { class: 'hints' });
			this.statusEl = el('span', { class: 'status' });
			this.resultEl = el('div', { class: 'result' });
			this.diffEl = el('div');
			const text = el('div', { class: 'text', html });
			rewriteLinks(text, lesson.data.path);
			this.el = el('section', { class: 'task', id: `task-${n}`, 'data-state': 'todo' },
				el('header', {}, this.iconEl, el('h3', {}, `Task ${n}`), t ? el('span', { class: 'subtitle' }, t.title) : null),
				text,
				this.editorsEl,
				this.elsewhereEl,
				el('div', { class: 'toolbar' }, this.runButton, this.hintButton, this.compareButton, this.statusEl),
				this.hintsEl,
				this.resultEl,
				this.diffEl);
			this.showHints((lesson.data.hints || {})[n] || [], (lesson.data.hintCounts || {})[n] || 0);
		}

		// showHints shows the hints of the task revealed so far, of the count
		// it has.
		showHints(hints, count) {
			const { lesson, n } = this;
			this.hintsEl.replaceChildren(...hints.map((h, i) => el('div', { class: 'hint', html: `<strong>Hint ${i + 1} of ${count}.</strong> ${marked.parse(h)}` })));
			for (const h of this.hintsEl.children) {
				rewriteLinks(h, lesson.data.path);
				colorize(h);
			}
			this.hintButton.hidden = count === 0;
			if (hints.length < count) {
				this.hintButton.textContent = hints.length ? 'Show the next hint' : 'Show a hint';
				this.hintButton.disabled = false;
			} else {
				this.hintButton.textContent = 'That’s every hint';
				this.hintButton.disabled = true;
			}
		}

		// hint reveals the task's next hint.
		async hint() {
			const r = await call('hint', { dir: this.lesson.dir, task: this.n });
			this.showHints(r.hints, r.hintCount);
			const last = this.hintsEl.lastElementChild;
			last && last.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
		}

		// markFinal marks the lesson's last task, which puts the others
		// together.
		markFinal() {
			this.el.classList.add('final');
			this.el.querySelector('header h3').after(el('span', { class: 'badge' }, 'Put it together'));
		}

		spans() {
			const f = this.lesson.fragments[this.n];
			return f ? f.spans : [];
		}

		// importSpans is the imports of the files the task's editors show,
		// which an editor shows above the task's code, so that a package the
		// task needs can be imported in place.
		importSpans() {
			return this.lesson.imports || [];
		}

		mount() {
			const files = [...new Set(this.spans().map((s) => s.file))];
			if (files.length === 0) {
				this.editorsEl.append(el('p', { class: 'notice' }, `There's no TODO(${this.n}) in the lesson's files to show here.`));
			}
			for (const file of files) {
				const model = this.lesson.models[file];
				if (!model) {
					continue;
				}
				const container = el('div', { class: 'editor' });
				this.editorsEl.append(el('div', { class: 'file' }, file), container);
				const editor = monaco.editor.create(container, {
					model,
					theme: 'tutor',
					automaticLayout: true,
					minimap: { enabled: false },
					scrollBeyondLastLine: false,
					scrollbar: { vertical: 'hidden', horizontal: 'auto', alwaysConsumeMouseWheel: false },
					overviewRulerLanes: 0,
					hideCursorInOverviewRuler: true,
					folding: false,
					glyphMargin: false,
					lineDecorationsWidth: 8,
					fixedOverflowWidgets: true,
					fontSize: editorFontSize(),
					padding: { top: 6, bottom: 6 },
					tabSize: 4,
					insertSpaces: false,
					renderLineHighlightOnlyWhenFocus: true,
					stickyScroll: { enabled: false },
				});
				const entry = { file, model, editor, container, decorations: [], importDecorations: [] };
				this.editors.push(entry);
				editor.onDidContentSizeChange(() => this.fit(entry));
				editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => this.lesson.save(file));
				editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => this.run());
				editor.addAction({
					id: 'tutor.definition',
					label: 'Go to Definition in VS Code',
					keybindings: [monaco.KeyCode.F12],
					contextMenuGroupId: 'navigation',
					run: (ed) => lsp.definition && lsp.definition(ed.getModel(), ed.getPosition()),
				});
				this.track(entry);
				this.refresh();
				const first = this.taskRanges(entry)[0];
				if (first) {
					editor.setPosition({ lineNumber: first.startLineNumber, column: 1 });
				}
			}
		}

		// track marks the spans of a file the editor shows with decorations,
		// which follow the code as it's edited.
		track(entry) {
			const spans = this.spans().filter((s) => s.file === entry.file);
			const lines = entry.model.getLineCount();
			entry.decorations = entry.model.deltaDecorations(entry.decorations, spans.map((s) => {
				const end = Math.min(s.end, lines);
				return {
					range: new monaco.Range(Math.min(s.start, end), 1, end, entry.model.getLineMaxColumn(end)),
					options: { description: `task-${this.n}`, stickiness: monaco.editor.TrackedRangeStickiness.AlwaysGrowsWhenTypingAtEdges },
				};
			}));
			const imports = this.importSpans().filter((s) => s.file === entry.file);
			entry.importDecorations = entry.model.deltaDecorations(entry.importDecorations, imports.map((s) => {
				const end = Math.min(s.end, lines);
				return {
					range: new monaco.Range(Math.min(s.start, end), 1, end, entry.model.getLineMaxColumn(end)),
					options: {
						description: `task-${this.n}-imports`,
						isWholeLine: true,
						className: 'imports-lines',
						stickiness: monaco.editor.TrackedRangeStickiness.AlwaysGrowsWhenTypingAtEdges,
					},
				};
			}));
		}

		applySpans() {
			for (const entry of this.editors) {
				this.track(entry);
			}
			this.refresh();
		}

		// visible is the ranges an editor shows: its task's code, and the
		// file's imports.
		visible(entry) {
			return this.ranges(entry, [...entry.decorations, ...entry.importDecorations]);
		}

		// taskRanges is the ranges of an editor's task's code alone.
		taskRanges(entry) {
			return this.ranges(entry, entry.decorations);
		}

		ranges(entry, ids) {
			return ids
				.map((id) => entry.model.getDecorationRange(id))
				.filter(Boolean)
				.sort((a, b) => a.startLineNumber - b.startLineNumber);
		}

		// refresh hides every line of each editor but its task's, with a
		// blank line's gap where it hides lines between two it shows, such
		// as between the imports and the task's code.
		refresh() {
			for (const entry of this.editors) {
				const lines = entry.model.getLineCount();
				const hidden = [];
				const gaps = [];
				let next = 1;
				for (const r of this.visible(entry)) {
					if (r.startLineNumber > next) {
						hidden.push(new monaco.Range(next, 1, r.startLineNumber - 1, 1));
						if (next > 1) {
							gaps.push(next - 1);
						}
					}
					next = Math.max(next, r.endLineNumber + 1);
				}
				if (next <= lines) {
					hidden.push(new monaco.Range(next, 1, lines, 1));
				}
				entry.editor.setHiddenAreas(hidden);
				entry.editor.changeViewZones((zones) => {
					for (const id of entry.gaps || []) {
						zones.removeZone(id);
					}
					entry.gaps = gaps.map((line) => zones.addZone({
						afterLineNumber: line,
						heightInLines: 1,
						// the line after it is hidden, which hides a zone
						// without this
						showInHiddenAreas: true,
						domNode: document.createElement('div'),
					}));
				});
				this.fit(entry);
			}
			for (const entry of this.editors) {
				this.showElsewhere(entry.model.uri.toString());
			}
		}

		fit(entry) {
			const h = Math.max(entry.editor.getContentHeight(), 40);
			if (entry.container.style.height !== `${h}px`) {
				entry.container.style.height = `${h}px`;
				entry.editor.layout();
			}
		}

		// showLine reveals a line of a file, if an editor of the task shows
		// it.
		showLine(file, line) {
			for (const entry of this.editors) {
				if (entry.file === file && this.visible(entry).some((r) => line >= r.startLineNumber && line <= r.endLineNumber)) {
					this.el.scrollIntoView({ behavior: 'smooth', block: 'center' });
					entry.editor.setPosition({ lineNumber: line, column: 1 });
					entry.editor.focus();
					return true;
				}
			}
			return false;
		}

		// showElsewhere lists the errors of a file outside the editor's
		// lines, which may keep its tests from building.
		showElsewhere(uri) {
			const entry = this.editors.find((e) => e.model.uri.toString() === uri);
			if (!entry) {
				return;
			}
			const ranges = this.visible(entry);
			const markers = monaco.editor.getModelMarkers({ resource: entry.model.uri, owner: 'gopls' })
				.filter((m) => m.severity === monaco.MarkerSeverity.Error)
				.filter((m) => !ranges.some((r) => m.startLineNumber >= r.startLineNumber && m.startLineNumber <= r.endLineNumber));
			if (markers.length === 0) {
				this.elsewhereEl.replaceChildren();
				return;
			}
			const list = el('ul', { hidden: true }, markers.map((m) => el('li', {},
				el('a', { onclick: () => this.lesson.reveal(`${this.lesson.data.path}/${entry.file}`, m.startLineNumber) }, `${entry.file}:${m.startLineNumber}`),
				`: ${m.message}`)));
			const n = markers.length;
			this.elsewhereEl.replaceChildren(
				el('a', { onclick: () => { list.hidden = !list.hidden; } }, `⚠ ${n} ${n === 1 ? 'problem' : 'problems'} elsewhere in ${entry.file}`),
				list);
		}

		setState(state) {
			this.state = state;
			this.el.dataset.state = state;
			this.iconEl.textContent = { pass: '✓', fail: '✗', todo: '○' }[state] || '○';
			if (this.lesson.cards.get(this.n) === this) {
				this.lesson.updateProgress();
			}
		}

		async run() {
			if (this.running) {
				return;
			}
			this.running = true;
			this.runButton.disabled = true;
			this.resultEl.replaceChildren(el('span', { class: 'spinner' }), ` Running task ${this.n}’s tests…`);
			try {
				const r = await this.lesson.run(this.n);
				this.lesson.applyReport(r, this.n, false);
			} catch (err) {
				this.showMessage('fail', err.message);
			} finally {
				this.running = false;
				this.runButton.disabled = false;
			}
		}

		showTest(t, quiet) {
			if (t.result === 'pass') {
				this.setState('pass');
				// quietly, only in place of a result already shown, such as
				// the errors of a run before the fix
				if (!quiet || this.resultEl.childElementCount > 0) {
					this.resultEl.replaceChildren(el('div', { class: 'headline pass' }, `✓ Task ${this.n} passes`));
				}
				return;
			}
			if (quiet) {
				// no errors until the task's run, but no longer a pass
				this.unpass();
				return;
			}
			this.setState('fail');
			this.resultEl.replaceChildren(
				el('div', { class: 'headline fail' }, '✗ Not yet'),
				...(t.failures || []).map(failureEl));
		}

		// unpass takes away a pass that no longer holds, and the result
		// that reported it. Errors of a run stay until the next run.
		unpass() {
			if (this.state === 'pass') {
				this.setState('todo');
				if (!this.running) {
					this.resultEl.replaceChildren();
				}
			}
		}

		showProblem(r) {
			this.setState('fail');
			this.resultEl.replaceChildren(problem(r, this.lesson, this));
		}

		showMessage(state, text) {
			this.setState(state);
			this.resultEl.replaceChildren(el('div', { class: `headline ${state}` }, text));
		}

		async compare() {
			if (this.diff) {
				this.closeDiff();
				return;
			}
			let r;
			try {
				await this.lesson.flush();
				r = await call('solution', { dir: this.lesson.dir, task: this.n });
				r.yours = this.editors.map((e) => this.taskRanges(e).map((v) => e.model.getValueInRange(
					new monaco.Range(v.startLineNumber, 1, v.endLineNumber, e.model.getLineMaxColumn(v.endLineNumber)))).join('\n\n')).join('\n\n');
			} catch (err) {
				this.diffEl.replaceChildren(el('p', { class: 'notice error' }, err.message));
				return;
			}
			const container = el('div', { class: 'diff' });
			this.diffEl.replaceChildren(
				el('div', { class: 'diff-label' }, el('span', {}, 'Yours'), el('span', {}, 'A finished version')),
				container);
			const lines = Math.max(r.yours.split('\n').length, r.solution.split('\n').length);
			container.style.height = `${Math.min(Math.max(lines * 19 + 24, 120), 520)}px`;
			this.diffModels = [monaco.editor.createModel(r.yours, 'go'), monaco.editor.createModel(r.solution, 'go')];
			this.diff = monaco.editor.createDiffEditor(container, {
				readOnly: true,
				originalEditable: false,
				automaticLayout: true,
				minimap: { enabled: false },
				scrollBeyondLastLine: false,
				renderSideBySide: true,
				fontSize: editorFontSize(),
				fixedOverflowWidgets: true,
			});
			this.diff.setModel({ original: this.diffModels[0], modified: this.diffModels[1] });
			this.compareButton.textContent = 'Hide the solution';
		}

		closeDiff() {
			if (this.diff) {
				this.diff.dispose();
				this.diff = null;
			}
			for (const m of this.diffModels || []) {
				m.dispose();
			}
			this.diffModels = null;
			this.diffEl.replaceChildren();
			this.compareButton.textContent = 'Compare with solution';
		}

		dispose() {
			this.closeDiff();
			for (const entry of this.editors) {
				entry.editor.dispose();
			}
		}
	}
	// ImportsCard explains, above the tasks, the imports each task's editor
	// starts with: the packages the learner's code can use, and where they
	// come from. It has no editor of its own.
	class ImportsCard extends TaskCard {
		constructor(lesson) {
			super(lesson, 'imports', '');
		}

		build() {
			this.editorsEl = el('div');
			this.elsewhereEl = el('div');
			this.statusEl = el('span');
			this.el = el('section', { class: 'imports' },
				el('header', {}, el('h3', {}, 'Imports')),
				el('div', { class: 'text' }, el('p', {},
					'Each task’s editor starts with its file’s imports: the packages your code can use, each by the name before its path, or else the last part of its path',
					...this.example(),
					'. Hover a name for its documentation. Add an import there as a task needs it, or complete a package that isn’t imported to add its import.')));
		}

		mount() {}

		// example explains a name of the first import that has one, such as
		// dieappsv1, which is reconciler.io/dies/apis/v2/apps/v1.
		example() {
			for (const sp of this.spans()) {
				const model = this.lesson.models[sp.file];
				if (!model) {
					continue;
				}
				const text = model.getLinesContent().slice(sp.start - 1, sp.end).join('\n');
				const m = text.match(/^\s*(?:import\s+)?([A-Za-z_]\w*)\s+"([^"]+)"/m);
				if (m) {
					return [': ', el('code', {}, `${m[1]}.Name`), ' is ', el('code', {}, 'Name'), ' of ', el('code', {}, m[2])];
				}
			}
			return [];
		}

		spans() {
			return this.lesson.imports || [];
		}

		importSpans() {
			return [];
		}

		// errors outside the imports are the tasks' to show
		showElsewhere() {}

		run() {}

		dispose() {
			for (const entry of this.editors) {
				entry.editor.dispose();
			}
		}
	}
})();
