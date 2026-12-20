// The web view of the dies tutorials: a panel's lesson or gauge. A lesson is
// its README with an editor of each task in place of its list of tasks. Each
// editor shows its task's fragment of the lesson's real file, under the
// file's imports, saves to it as you type, completes and checks your Go
// through gopls, and runs its task's tests. A gauge lays out its code, its
// input, its steps and what each did in panes that fill the panel.
//
// It runs in a VS Code webview, a panel a lesson or gauge, and talks to mentor serve --stdio through the
// extension, with postMessage.

(function () {
	'use strict';

	const vscode = acquireVsCodeApi();
	const MONACO = 'https://cdn.jsdelivr.net/npm/monaco-editor@0.52.2/min';
	const app = document.getElementById('app');
	const banner = document.getElementById('banner');

	// ---- messages with mentor ----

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
		console.error('mentor:', msg);
		if (String(msg).startsWith('lsp:')) {
			showBanner(String(msg).replace(/^lsp: /, ''));
		}
	};
	handlers.disconnected = () => {
		showBanner('mentor stopped. ', el('button', { onclick: () => vscode.postMessage({ method: 'reload' }) }, 'Restart'));
	};
	handlers.fileChanged = (p) => page && page.fileChanged && page.fileChanged(p);
	handlers.generated = (p) => page && page.generated && page.generated(p);
	handlers.tested = (p) => page && page.tested && page.tested(p);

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

	// clip shortens text to at most n characters, with an ellipsis.
	function clip(text, n) {
		return text.length > n ? text.slice(0, n - 1) + '…' : text;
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
		monaco.editor.defineTheme('mentor', { base: dark ? 'vs-dark' : 'vs', inherit: true, rules: [], colors });
		monaco.editor.setTheme('mentor');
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
			app.replaceChildren(el('p', { class: 'notice error' }, `mentor: ${err.message}`));
			return;
		}
		root = course.root;
		lsp.start(root);
		// the panel's own lesson or gauge, which the extension gives the
		// page, or else the state of the panel restored
		let route = null;
		try {
			route = JSON.parse(app.dataset.route || 'null');
		} catch {
			// none
		}
		route = route || (vscode.getState() || {}).route || { page: 'lesson', dir: course.current };
		vscode.setState({ ...(vscode.getState() || {}), route });
		page = route.page === 'gauge' ? new GaugePage(route.name) : new LessonPage(route.dir);
	}

	// a panel hidden or closed saves what's still to save
	const flush = () => page && page.flush && page.flush().catch(() => {});
	document.addEventListener('visibilitychange', () => document.hidden && flush());
	window.addEventListener('pagehide', flush);

	// navigate opens another lesson or gauge, in its own panel, or shows the
	// list of them, for the course. With replace, the lesson or gauge shows
	// in this panel instead, once this page has saved.
	async function navigate(route, replace) {
		if (replace) {
			await (page && page.flush ? page.flush() : Promise.resolve()).catch(() => {});
		}
		vscode.postMessage({ method: 'open', params: { route, replace: !!replace } });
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
				const gauge = path.match(/^gauges\/([a-z0-9][a-z0-9-]*)(\/(README\.md)?)?$/);
				if (lesson) {
					navigate({ page: 'lesson', dir: lesson[1] });
				} else if (gauge) {
					navigate({ page: 'gauge', name: gauge[1] });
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

	// ---- panes ----

	// pane is a panel of a layout: a header, of its title and controls, and
	// its body, which fills the rest.
	function pane(title, controls, body, cls) {
		return el('section', { class: `pane ${cls || ''}` },
			el('header', { class: 'pane-head' }, el('span', { class: 'pane-title' }, title), el('span', { class: 'spacer' }), controls),
			el('div', { class: 'pane-body' }, body));
	}

	// split lays panes out in a row or a column, with a gutter between each
	// two that drags to resize them. Their sizes are fractions, kept in the
	// panel's state by key.
	function split(direction, key, panes, sizes) {
		const state = vscode.getState() || {};
		const saved = (state.layout || {})[key];
		if (Array.isArray(saved) && saved.length === panes.length) {
			sizes = saved;
		}
		const container = el('div', { class: `split split-${direction}` });
		const set = (i, size) => {
			sizes[i] = size;
			panes[i].style.flex = `${size} 1 0`;
		};
		panes.forEach((p, i) => {
			if (i > 0) {
				const gutter = el('div', { class: 'gutter', role: 'separator', 'aria-orientation': direction === 'row' ? 'vertical' : 'horizontal' });
				gutter.addEventListener('pointerdown', (e) => {
					e.preventDefault();
					gutter.setPointerCapture(e.pointerId);
					const a = panes[i - 1];
					const b = panes[i];
					const horizontal = direction === 'row';
					const start = horizontal ? e.clientX : e.clientY;
					const pa = horizontal ? a.offsetWidth : a.offsetHeight;
					const pb = horizontal ? b.offsetWidth : b.offsetHeight;
					const total = sizes[i - 1] + sizes[i];
					document.body.classList.add(horizontal ? 'resizing-col' : 'resizing-row');
					const move = (e) => {
						const d = (horizontal ? e.clientX : e.clientY) - start;
						const na = Math.max(60, Math.min(pa + pb - 60, pa + d));
						set(i - 1, (total * na) / (pa + pb));
						set(i, total - sizes[i - 1]);
					};
					const up = () => {
						gutter.removeEventListener('pointermove', move);
						gutter.removeEventListener('pointerup', up);
						document.body.classList.remove('resizing-col', 'resizing-row');
						const st = vscode.getState() || {};
						vscode.setState({ ...st, layout: { ...(st.layout || {}), [key]: sizes.slice() } });
					};
					gutter.addEventListener('pointermove', move);
					gutter.addEventListener('pointerup', up);
				});
				container.append(gutter);
			}
			set(i, sizes[i]);
			container.append(p);
		});
		return container;
	}

	// ---- a gauge ----

	// the forms a gauge shows a die in, as tabs: each the name of its form
	// in a step, and its language
	const GAUGE_FORMS = [
		{ key: 'value', label: 'Value', lang: 'yaml', title: 'The die’s current value, released as YAML: its base with its intent applied' },
		{ key: 'base', label: 'Base', lang: 'yaml', title: 'The value the die’s intent is over: as it was fed, tared or rebased' },
		{ key: 'intent', label: 'Intent', lang: 'plaintext', title: 'die.Intent: each change the die records, one a line' },
		{ key: 'merge', label: 'Merge patch', kind: 'Merge', lang: 'json', scoped: true, patch: true, title: 'die.ReleaseMergePatch: the intent as an RFC 7386 merge patch, against the base' },
		{ key: 'strategic', label: 'Strategic merge patch', kind: 'Strategic merge', lang: 'json', scoped: true, patch: true, title: 'die.ReleaseStrategicMergePatch: by the type’s patch strategies, as the API server merges a built-in kind' },
		{ key: 'apply', label: 'Apply patch', kind: 'Server-side apply', lang: 'json', scoped: true, patch: true, title: 'die.ReleaseApplyPatch: the intent as a server-side apply request' },
	];
	// the patches are one tab, of the kind chosen
	const GAUGE_PATCHES = GAUGE_FORMS.filter((f) => f.patch);
	const GAUGE_TABS = [
		...GAUGE_FORMS.filter((f) => !f.patch),
		{ key: 'patch', label: 'Patch', title: 'The intent as a patch, of the kind chosen: what a client sends the API server' },
	];
	const GAUGE_SCOPES = [
		{ key: '', label: 'Everything', title: 'No scope' },
		{ key: '@main', label: 'Main resource', title: 'die.MainResource(): without any subresource' },
		{ key: '@status', label: 'Status', title: 'die.Subresource("status")' },
	];
	const GAUGE_COMPARE = [
		{ key: 'prev', label: 'the step before' },
		{ key: 'start', label: 'where it’s first shown' },
		{ key: 'base', label: 'its base', only: 'value' },
		{ key: 'none', label: 'nothing' },
	];

	// SIDE_BY_SIDE_WIDTH is the narrowest Inspect pane, in pixels, a diff is
	// side by side in until the learner chooses: Monaco's own breakpoint.
	const SIDE_BY_SIDE_WIDTH = 900;

	// langOf is the language of a gauge's file, by its extension.
	function langOf(file) {
		if (file.endsWith('.go')) {
			return 'go';
		}
		return file.endsWith('.json') ? 'json' : 'yaml';
	}

	// Stepper steps through a run of code recorded step by step: a gauge's
	// run, or a trace of a lesson's task, as its tests called the learner's
	// functions. It shows a timeline of the steps, and the die a step shows,
	// in each form it releases as, in an Inspect pane; its host shows the
	// code, and marks the statement of the step in it. The host is
	//
	//	{
	//		remember(),       // the learner's choices changed: keep them
	//		markStep(step),   // mark a step's statement, or with null, none
	//		idleText(),       // what shows without a run
	//		staleText,        // what shows when the code changed since the run
	//		onRender(),       // optional: the step shown changed
	//		notices(step),    // optional: notices of the step, as elements
	//		absentText(name), // optional: why a die isn't shown at a step, or null
	//	}
	//
	// A step's die may be a value that isn't a die, such as a nil die,
	// marked plain, with a value but no other form, and a note that says
	// what it is.
	//
	// prefs are the learner's choices, as prefs() returned them.
	class Stepper {
		constructor(host, prefs) {
			this.host = host;
			this.run = null; // the run's result
			this.exprs = []; // the expressions whose values the steps record
			this.step = 0;
			this.preview = null; // the step hovered in the timeline, shown until the pointer leaves
			this.die = null;
			this.form = 'value';
			this.patch = 'merge'; // the kind of patch the Patch tab shows
			this.scope = '';
			this.compare = 'prev';
			// the learner's choice of a side-by-side diff, or null to go by
			// the Inspect pane's width: see sideBySideNow
			this.sideBySide = null;
			this.showKey = false;
			this.showOptions = false; // the diff's options, hidden until asked for
			this.stale = false;
			const was = prefs || {};
			for (const k of ['form', 'patch', 'scope', 'compare', 'showKey', 'showOptions']) {
				if (was[k] !== undefined) {
					this[k] = was[k];
				}
			}
			// the choice is kept apart from an older sideBySide, which was
			// false until chosen
			this.sideBySide = typeof was.sideBySideChoice === 'boolean' ? was.sideBySideChoice : null;
			if (!GAUGE_PATCHES.some((f) => f.key === this.patch)) {
				this.patch = 'merge';
			}
			if (GAUGE_PATCHES.some((f) => f.key === this.form)) {
				this.patch = this.form;
			}
			this.stepperEl = el('div', { class: 'gauge-stepper' });
			this.outputEl = el('div', { class: 'gauge-output' });
			this.outputTitle = el('span', { class: 'gauge-die' });
		}

		// prefs are the learner's choices, to keep.
		prefs() {
			return { form: this.form, patch: this.patch, showKey: !!this.showKey, showOptions: !!this.showOptions, scope: this.scope, compare: this.compare, sideBySideChoice: this.sideBySide };
		}

		remember() {
			this.host.remember();
		}

		// load shows a run: at its last step, or, with keep, the step shown
		// before, if the run has as many. The die shown stays, if the run
		// shows it; else it's the first of prefer the run shows, or its
		// first.
		load(run, exprs, keep, prefer) {
			const last = run.steps.length - 1;
			this.step = keep && this.run ? Math.min(this.step, last) : last;
			this.run = run;
			this.exprs = exprs || [];
			this.preview = null;
			this.stale = false;
			const names = this.dieNames();
			if (!names.includes(this.die)) {
				this.die = (prefer || []).find((n) => names.includes(n)) || names[0] || null;
			}
		}

		// clear shows no run.
		clear() {
			this.run = null;
			this.preview = null;
			this.stale = false;
		}

		// stepDecorations are the decorations that mark a step's statement in
		// a model of its code: its lines, and pills after it that say what it
		// did.
		stepDecorations(model, step) {
			const end = Math.min(step.endLine, model.getLineCount());
			const pills = this.stepPills();
			const at = model.getLineMaxColumn(end);
			const hover = [`Step ${this.cur} of ${this.run.steps.length - 1}`, ...pills.map((p) => p.title ? `${p.text}: ${p.title}` : p.text)].join('  \n');
			return [{
				range: new monaco.Range(step.line, 1, end, 1),
				options: { isWholeLine: true, className: 'gauge-step-line', linesDecorationsClassName: 'gauge-step-gutter', hoverMessage: { value: hover } },
			}, {
				// edges above its first line and below its last, not each
				range: new monaco.Range(step.line, 1, step.line, 1),
				options: { isWholeLine: true, className: 'gauge-step-first' },
			}, {
				range: new monaco.Range(end, 1, end, 1),
				options: { isWholeLine: true, className: 'gauge-step-last' },
			}, ...pills.map((p) => ({
				range: new monaco.Range(end, at, end, at),
				options: {
					showIfCollapsed: true,
					after: { content: p.short, inlineClassName: `gauge-pill ${p.kind}`, cursorStops: monaco.editor.InjectedTextCursorStops.None },
				},
			}))];
		}

		// stepToLine steps to the next step of a statement on a line, after
		// the step shown, or else the first.
		stepToLine(line) {
			if (!this.run) {
				return;
			}
			const steps = this.run.steps;
			const at = (s) => s.line > 0 && line >= s.line && line <= s.endLine;
			let i = steps.findIndex((s, i) => i > this.step && at(s));
			if (i < 0) {
				i = steps.findIndex(at);
			}
			if (i >= 0) {
				this.setStep(i);
			}
		}

		// returned reports whether a step is of a statement that was shown
		// as calling: the last step of its statement, before it, was.
		returned(i) {
			const steps = this.run.steps;
			const s = steps[i];
			for (let k = i - 1; k >= 0; k--) {
				if (steps[k].line === s.line && steps[k].endLine === s.endLine) {
					return !!steps[k].calling;
				}
			}
			return false;
		}

		// buildTimeline builds the timeline of the run's steps: a pill each,
		// colored by what it changed, which shows its step while hovered and
		// keeps it when clicked. The pills are one slider, to the keyboard:
		// arrows step, Page Up and Down step by 10, Home and End go to the
		// first and last.
		buildTimeline() {
			const steps = this.run.steps;
			const n = steps.length;
			const pills = steps.map((s, i) => {
				const kinds = ['value', 'intent', 'base'].filter((f) => this.changed(i, f));
				const obs = this.observersAt(i);
				const called = obs.filter((o) => o.called).length;
				const within = obs.some((o) => o.running);
				const notes = kinds.length ? [kinds.join(', ') + ' changed'] : [];
				if (called) {
					notes.push(`called ${called === 1 ? 'an observer' : called + ' observers'}`);
				}
				if (within) {
					notes.push('within an observer');
				}
				const returned = !s.calling && this.returned(i);
				if (s.panic) {
					notes.push(`panicked: ${s.panic}`);
				}
				if (s.calling) {
					notes.push('calling: what it calls steps next');
				} else if (returned) {
					notes.push('returned from its calls');
				}
				// a step the die isn't in scope at: before it's assigned, or
				// after its function returned
				const absent = this.die && !this.shown(i);
				if (absent) {
					notes.push(`${this.die} isn’t in scope`);
				}
				return el('span', {
					class: `tick ${kinds.length ? 'changed-' + kinds[0] : ''} ${within ? 'in-observer' : ''} ${s.calling ? 'calling' : ''} ${returned ? 'returned' : ''} ${s.panic ? 'panicked' : ''} ${absent ? 'absent' : ''}`,
					title: `${i}: ${s.source}${notes.length ? ' (' + notes.join('; ') + ')' : ''}`,
					'data-step': i,
				});
			});
			const ticks = el('div', {
				class: 'gauge-ticks',
				role: 'slider',
				tabindex: 0,
				'aria-label': 'Step',
				'aria-valuemin': 0,
				'aria-valuemax': n - 1,
			}, pills);
			const stepOf = (e) => {
				const pill = e.target.closest && e.target.closest('.tick');
				return pill ? parseInt(pill.dataset.step, 10) : null;
			};
			ticks.addEventListener('pointerover', (e) => {
				const i = stepOf(e);
				if (i !== null) {
					this.showPreview(i);
				}
			});
			ticks.addEventListener('pointerleave', () => this.showPreview(null));
			ticks.addEventListener('click', (e) => {
				const i = stepOf(e);
				if (i !== null) {
					this.setStep(i);
				}
			});
			ticks.addEventListener('keydown', (e) => {
				const last = n - 1;
				const to = {
					ArrowLeft: this.step - 1,
					ArrowDown: this.step - 1,
					ArrowRight: this.step + 1,
					ArrowUp: this.step + 1,
					PageUp: this.step - 10,
					PageDown: this.step + 10,
					Home: 0,
					End: last,
				}[e.key];
				if (to === undefined || e.altKey || e.ctrlKey || e.metaKey) {
					return;
				}
				e.preventDefault();
				this.setStep(to);
			});
			const button = (label, title, to) => el('button', { class: 'secondary', title, 'aria-label': title, onclick: () => this.setStep(to()) }, label);
			const buttons = {
				first: button('⏮', 'The first step', () => 0),
				prev: button('‹', 'The step before', () => this.step - 1),
				next: button('›', 'The next step', () => this.step + 1),
				last: button('⏭', 'The last step', () => n - 1),
			};
			// the key to the ticks' marks, shown or hidden as last chosen
			const key = this.timelineKey();
			const toggle = el('button', {
				class: 'secondary gauge-key-toggle',
				title: 'What the timeline’s colors and marks mean',
				'aria-label': 'Key to the timeline',
				'aria-expanded': String(!!this.showKey),
				onclick: () => {
					this.showKey = !this.showKey;
					key.hidden = !this.showKey;
					toggle.setAttribute('aria-expanded', String(this.showKey));
					this.remember();
				},
			}, '?');
			key.hidden = !this.showKey;
			const row = el('div', { class: 'gauge-timeline' }, buttons.first, buttons.prev, ticks, buttons.next, buttons.last, toggle);
			const root = el('div', {}, row, key);
			return { run: this.run, die: this.die, scope: this.scope, root, ticks, pills, buttons };
		}

		// timelineKey is the key to the timeline: a sample tick of each of
		// its colors and marks, and what it means.
		timelineKey() {
			const sample = (cls, text) => el('span', { class: 'gauge-key-item' },
				el('span', { class: 'gauge-ticks gauge-key-sample', 'aria-hidden': 'true' }, el('span', { class: `tick ${cls}` })),
				text);
			return el('div', { class: 'gauge-key', role: 'note', 'aria-label': 'Key to the timeline' },
				el('span', { class: 'gauge-key-group' },
					sample('', 'no change to the die'),
					sample('changed-value', 'value changed'),
					sample('changed-intent', 'intent changed'),
					sample('changed-base', 'base changed'),
					sample('absent', 'the die isn’t in scope')),
				el('span', { class: 'gauge-key-group' },
					sample('in-observer', 'within an observer: lowered and faded'),
					sample('calling', 'calling: what it calls steps next, as its observers'),
					sample('returned', 'returned from its calls'),
					sample('panicked', 'panicked')),
				el('span', { class: 'gauge-key-group' },
					sample('current', 'the step chosen'),
					sample('previewing', 'the step hovered, shown until the pointer leaves')));
		}

		// updateTimeline marks the step chosen and the step shown in the
		// timeline.
		updateTimeline() {
			const t = this.timeline;
			const steps = this.run.steps;
			const last = steps.length - 1;
			if (t.marked) {
				t.marked.forEach((p) => p.classList.remove('current', 'previewing'));
			}
			const chosen = t.pills[this.step];
			const shown = t.pills[this.cur];
			chosen.classList.add('current');
			if (shown !== chosen) {
				shown.classList.add('previewing');
			}
			t.marked = [chosen, shown];
			t.ticks.setAttribute('aria-valuenow', this.step);
			t.ticks.setAttribute('aria-valuetext', `Step ${this.step} of ${last}: ${steps[this.step].source}`);
			t.buttons.first.disabled = t.buttons.prev.disabled = this.step === 0;
			t.buttons.next.disabled = t.buttons.last.disabled = this.step === last;
			// a button disabled while focused would drop the focus to the page
			if (Object.values(t.buttons).some((b) => b.disabled && b === document.activeElement)) {
				t.ticks.focus();
			}
		}

		// showPreview shows a step hovered in the timeline, or, with null,
		// the step chosen again.
		showPreview(i) {
			if (i === this.preview || !this.run) {
				return;
			}
			this.preview = i;
			this.revealStep = true;
			this.revealDiff = true;
			this.render();
		}

		// cur is the step shown: the one hovered in the timeline, or else the
		// step chosen.
		get cur() {
			return this.preview !== null ? this.preview : this.step;
		}

		setStep(i) {
			this.preview = null;
			this.step = Math.max(0, Math.min(i, this.run.steps.length - 1));
			// show the step's statement, and the first change it made
			this.revealStep = true;
			this.revealDiff = true;
			this.render();
		}

		// nearestShown is the die selected as the nearest step before i that
		// shows it left it, or else the first after.
		nearestShown(i) {
			for (let j = i - 1; j >= 0; j--) {
				const d = this.shown(j);
				if (d) {
					return d;
				}
			}
			for (let j = i + 1; j < this.run.steps.length; j++) {
				const d = this.shown(j);
				if (d) {
					return d;
				}
			}
			return null;
		}

		// typeOf is the type of a die by its name, as the first step that
		// shows it has it, or null if no step does.
		typeOf(name) {
			for (const s of (this.run && this.run.steps) || []) {
				const d = s.dies.find((x) => x.name === name);
				if (d && d.type) {
					return d.type;
				}
			}
			return null;
		}

		// shown is the die selected, at a step: see resolve.
		shown(i) {
			return this.resolve(i, this.die);
		}

		// resolve is the die of a name at a step, or, at a step before
		// it's first shown, the die it was made from, the nearest the step
		// shows, as it is then, its via the name it's shown by: of
		//
		//	x := d.DieStamp(func(m *DeploymentDieMut) { … })
		//
		// x, before the stamp returns, is m as the stamp's fn runs, and d
		// before.
		resolve(i, name) {
			const s = this.run && this.run.steps[i];
			if (!s) {
				return null;
			}
			const own = s.dies.find((d) => d.name === name);
			if (own) {
				return own;
			}
			const { first, chain } = this.lineage(name);
			if (first < 0 || i >= first) {
				return null;
			}
			for (const a of chain) {
				const d = s.dies.find((x) => x.id === a.id && (x.at || '') === a.at);
				if (d) {
					return { ...d, via: d.name };
				}
			}
			return null;
		}

		// lineage is, of a die by its name, the first step that shows it,
		// and the dies it was made from, nearest first, itself first: each
		// a root's identity, and where within it, as the gauge records
		// them, followed back through each root's source.
		lineage(name) {
			const cache = this.lineages || (this.lineages = { run: null, of: new Map() });
			if (cache.run !== this.run) {
				cache.run = this.run;
				cache.of.clear();
			}
			if (cache.of.has(name)) {
				return cache.of.get(name);
			}
			const steps = this.run.steps;
			const sources = new Map();
			let first = -1;
			let own = null;
			steps.forEach((s, i) => {
				for (const d of s.dies) {
					if (d.id && !sources.has(d.id)) {
						sources.set(d.id, { id: d.source || 0, at: d.sourceAt || '' });
					}
					if (first < 0 && d.name === name) {
						first = i;
						own = d;
					}
				}
			});
			const chain = [];
			const seen = new Set();
			// a die within a root is followed no further than its root: the
			// root's source is of the root, not of where the die is in it
			for (let a = own && own.id ? { id: own.id, at: own.at || '' } : null; a && a.id && !seen.has(a.id); a = a.at ? null : sources.get(a.id)) {
				seen.add(a.id);
				chain.push(a);
			}
			const out = { first, chain };
			cache.of.set(name, out);
			return out;
		}

		formKey(form) {
			const f = GAUGE_FORMS.find((f) => f.key === form);
			return f && f.scoped ? form + this.scope : form;
		}

		text(d, key) {
			const f = d && d.forms[key];
			return f ? (f.error ? '' : f.text) : '';
		}

		// dieNames are the names of the dies the run shows, in the order
		// they're first shown.
		dieNames() {
			const names = [];
			for (const s of this.run.steps) {
				for (const d of s.dies) {
					if (!names.includes(d.name)) {
						names.push(d.name);
					}
				}
			}
			return names;
		}

		// firstShown is the first step that shows the die selected.
		firstShown() {
			return this.run.steps.findIndex((s, i) => this.shown(i));
		}

		// observersAt are the observers of the die selected, at a step.
		observersAt(i) {
			const d = this.shown(i);
			return (d && d.observers) || [];
		}

		// observed reports whether the die selected has observers at any
		// step of the run.
		observed() {
			return this.run.steps.some((s, i) => this.observersAt(i).length);
		}

		// observerLabel names an observer: by its target, and its place
		// among the die's observers, if another has the same target.
		observerLabel(obs, i) {
			const o = obs[i];
			const same = obs.filter((p) => p.target === o.target).length > 1;
			return `the observer of ${o.target}${same ? ' #' + (i + 1) : ''}`;
		}

		// observerSteps are the steps that called an observer, by its index
		// and target.
		observerSteps(index, target) {
			const out = [];
			this.run.steps.forEach((s, i) => {
				const o = this.observersAt(i)[index];
				if (o && o.target === target && o.called) {
					out.push(i);
				}
			});
			return out;
		}

		// changed reports whether a form of the die differs at a step from
		// the step before it.
		changed(i, form) {
			if (i === 0) {
				return false;
			}
			const key = this.formKey(form);
			const a = this.shown(i - 1);
			const b = this.shown(i);
			if (!a || !b) {
				return !!b;
			}
			return this.text(a, key) !== this.text(b, key);
		}

		// render shows the step: the timeline, and the die in the Inspect
		// pane, and has the host mark its statement.
		render() {
			if (this.host.onRender) {
				this.host.onRender();
			}
			if (!this.run) {
				this.timeline = null;
				this.stepperEl.replaceChildren(el('p', { class: 'muted' }, this.host.idleText()));
				this.outputEl.replaceChildren();
				this.host.markStep(null);
				return;
			}
			const steps = this.run.steps;
			const step = steps[this.cur];
			const n = steps.length;

			// the timeline, kept while it shows the same steps, so that what's
			// hovered or focused isn't replaced as it changes the step shown
			const t = this.timeline;
			if (!t || t.run !== this.run || t.die !== this.die || t.scope !== this.scope) {
				const focused = t && t.root.contains(document.activeElement);
				this.timeline = this.buildTimeline();
				this.didEl = el('div', { class: 'visually-hidden', 'aria-live': 'polite' });
				this.stepperEl.replaceChildren(this.timeline.root, this.didEl);
				if (focused) {
					this.timeline.ticks.focus();
				}
			}
			this.updateTimeline();

			// what the step did, for a screen reader: to the eye, it shows
			// beside the step's statement in gauge.go
			this.didEl.textContent = [`Step ${this.cur} of ${n - 1}`, step.source, ...this.stepPills().map((p) => p.text)].filter(Boolean).join('; ');

			// the forms
			const tabs = el('div', { class: 'gauge-tabs', role: 'tablist' }, GAUGE_TABS.map((t) => {
				const key = t.key === 'patch' ? this.patch : t.key;
				const active = key === this.form;
				const choose = () => { this.form = key; this.remember(); this.render(); };
				const cls = `${active ? 'active' : ''} ${this.changed(this.cur, key) ? 'changed' : ''}`;
				if (t.key !== 'patch') {
					return el('button', { role: 'tab', class: cls, 'aria-selected': active ? 'true' : 'false', title: t.title, onclick: choose }, t.label);
				}
				// the Patch tab holds the choice of its kind: a select can't
				// be within a button, so the tab is a focusable span
				const kind = el('select', { 'aria-label': 'Kind of patch', title: GAUGE_PATCHES.find((f) => f.key === this.patch).title },
					GAUGE_PATCHES.map((f) => el('option', { value: f.key, title: f.title, selected: f.key === this.patch }, f.kind)));
				kind.addEventListener('change', () => { this.form = this.patch = kind.value; this.remember(); this.render(); });
				return el('span', {
					role: 'tab',
					tabindex: '0',
					class: `tab-patch ${cls}`,
					'aria-selected': active ? 'true' : 'false',
					title: t.title,
					onclick: (e) => { if (e.target !== kind && !active) { choose(); } },
					onkeydown: (e) => { if (e.target !== kind && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); choose(); } },
				}, t.label, kind);
			}));
			const form = GAUGE_FORMS.find((f) => f.key === this.form);
			const select = (options, value, onchange, label) => {
				const s = el('select', { 'aria-label': label }, options.map((o) => el('option', { value: o.key, title: o.title, selected: o.key === value }, o.label)));
				s.addEventListener('change', () => onchange(s.value));
				return s;
			};
			const compares = GAUGE_COMPARE.filter((c) => !c.only || c.only === this.form);
			if (!compares.some((c) => c.key === this.compare)) {
				this.compare = 'prev';
			}
			const side = el('input', { type: 'checkbox', checked: this.sideBySideNow() });
			side.addEventListener('change', () => { this.sideBySide = side.checked; this.remember(); this.render(); });
			this.sideEl = side;
			const controls = el('div', { class: 'gauge-controls' },
				form.scoped ? el('label', {}, 'Scope ', select(GAUGE_SCOPES, this.scope, (v) => { this.scope = v; this.remember(); this.render(); }, 'Scope')) : null,
				el('label', {}, 'Compare with ', select(compares, this.compare, (v) => { this.compare = v; this.remember(); this.render(); }, 'Compare with')),
				el('label', { title: 'Until you choose, side by side when the pane is wide enough' }, side, ' Side by side'));
			// the options, hidden until the learner shows them, as last chosen
			controls.hidden = !this.showOptions;
			const optionsToggle = el('button', {
				class: 'secondary gauge-options-toggle',
				title: 'What to compare the step with, and how',
				'aria-expanded': String(!!this.showOptions),
				onclick: () => {
					this.showOptions = !this.showOptions;
					controls.hidden = !this.showOptions;
					optionsToggle.setAttribute('aria-expanded', String(this.showOptions));
					this.remember();
				},
			}, 'Options');
			const tabsRow = el('div', { class: 'gauge-tabs-row' }, tabs, optionsToggle);

			const d = this.shown(this.cur);
			const key = this.formKey(this.form);
			const now = d && d.forms[key];
			let was = null;
			let wasLabel = '';
			if (this.compare === 'prev' && this.cur > 0) {
				was = this.shown(this.cur - 1);
				wasLabel = `step ${this.cur - 1}`;
			} else if (this.compare === 'start') {
				const first = this.firstShown();
				was = first >= 0 ? this.shown(first) : null;
				wasLabel = `step ${first}, where it’s first shown`;
			} else if (this.compare === 'base') {
				was = d;
				wasLabel = 'its base';
			}
			let wasText = this.compare === 'base' ? this.text(d, 'base') : was ? this.text(was, key) : this.text(d, key);
			let nowText = this.text(d, key);
			// a die out of scope shows as it was last, or will be first,
			// faded, without a diff: no longer, or not yet, its value, rather
			// than emptied
			const near = d ? null : this.nearestShown(this.cur);
			if (near) {
				wasText = nowText = this.text(near, key);
			}

			const notices = [];
			if (!this.die) {
				// a run, such as of code that only reads a blank, may make no
				// die, and be passed or return none
				notices.push(el('p', { class: 'notice' }, 'This run shows no dies: the code makes none, and isn’t passed any or returns any.'));
			} else if (!d) {
				// a function's die is shown until its function returns
				const before = steps.slice(0, this.cur).some((s) => s.dies.some((x) => x.name === this.die));
				// and those the step shows, to choose instead
				const others = step.dies.map((x) => x.name);
				const why = this.host.absentText && this.host.absentText(this.die);
				notices.push(el('p', { class: 'notice' }, why || (before
					? `${this.die} isn’t shown at this step: its function returned.`
					: `${this.die} isn’t shown yet at this step: it’s shown from the statement that assigns it.`),
				...(others.length ? [' This step shows ', ...others.flatMap((name, i) => [
					i ? ', ' : '',
					el('a', { class: 'die-link', onclick: () => { this.die = name; this.render(); } }, el('code', {}, name)),
				]), '.'] : [])));
			} else if (d.via) {
				notices.push(el('p', { class: 'notice' },
					el('code', {}, this.die), ' isn’t assigned yet at this step: it’s made from ',
					el('a', { class: 'die-link', onclick: () => { this.die = d.via; this.render(); } }, el('code', {}, d.via)),
					', shown as it is now.'));
			} else if (d.plain && !now) {
				notices.push(el('p', { class: 'notice' }, d.note || `${this.die} isn’t a die: it has only a value, on the Value tab.`));
			} else if (now && now.error) {
				notices.push(el('p', { class: 'notice error' }, now.error));
			}
			// unchanged, said faintly in the diff's corner, not as a notice
			const same = d && !d.via && now && !now.error && nowText === wasText && (was || this.compare === 'base');
			if (this.stale) {
				notices.push(el('p', { class: 'notice' }, this.host.staleText));
			}
			if (this.host.notices) {
				notices.push(...this.host.notices(step));
			}

			this.diffHost = this.diffHost || el('div', { class: 'gauge-diff' });
			this.diffHost.classList.toggle('unavailable', !d);
			if (same) {
				this.diffHost.dataset.same = `the same as ${wasLabel}`;
			} else {
				delete this.diffHost.dataset.same;
			}
			// the die shown, in the pane's head: a choice of those the run
			// shows, when it shows more than one
			const names = this.dieNames();
			const focused = this.outputTitle.contains(document.activeElement);
			const pick = names.length > 1 ? el('select', {
				'aria-label': 'Die',
				title: 'The die to inspect',
				onchange: (e) => { this.die = e.target.value; this.render(); },
			}, names.map((name) => {
				// each by its name and type, as Go declares it: x DeploymentDie
				const r = this.resolve(this.cur, name);
				const type = this.typeOf(name);
				const label = type ? `${name} ${type}` : name;
				return el('option', { value: name, selected: name === this.die },
					r && r.via ? `${label} (as ${r.via})` : label);
			})) : el('code', {}, this.die);
			const type = names.length > 1 ? null : (d && d.type) || this.typeOf(this.die);
			this.outputTitle.replaceChildren(...[pick, type ? el('span', { class: 'muted' }, type) : null].filter(Boolean));
			if (focused && pick.tagName === 'SELECT') {
				pick.focus();
			}
			this.outputEl.replaceChildren(...[tabsRow, controls, ...notices, this.diffHost, this.observersPanel()].filter(Boolean));
			this.showDiff(wasText, nowText, form.lang);
			this.markObserved();
			this.host.markStep(step);
		}

		// stepPills say what the step did: what of the die it changed, and
		// what it did to the die's observers: those it registered, those its
		// statement called, and those it is within. Each has a short form,
		// to fit beside the statement, and its text in full, for its hover
		// and a screen reader.
		stepPills() {
			const out = [];
			const step = this.run.steps[this.cur];
			if (step.panic) {
				out.push({ kind: 'panicked', short: 'panicked', text: `panicked: ${step.panic}` });
			}
			if (step.calling) {
				out.push({ kind: 'calling', short: 'calling ↓', text: 'calling: the steps that follow are of what it calls, until it returns' });
			} else if (this.returned(this.cur)) {
				out.push({ kind: 'returned', short: 'returned', text: 'returned from what it called, the steps since it was calling' });
			}
			if (this.cur > 0) {
				const kinds = ['value', 'intent', 'base'].filter((f) => this.changed(this.cur, f));
				if (kinds.length) {
					kinds.forEach((k) => out.push({ kind: `changed-${k}`, short: `Δ ${k}`, text: `${k} changed` }));
				} else {
					out.push({ kind: 'unchanged', short: 'no change', text: 'no change to the die' });
				}
			}
			const obs = this.observersAt(this.cur);
			obs.forEach((o, i) => {
				const label = this.observerLabel(obs, i);
				const same = obs.filter((p) => p.target === o.target).length > 1;
				const target = clip(o.target, 24) + (same ? ' #' + (i + 1) : '');
				if (o.running) {
					out.push({ kind: 'observer-running', short: `in ${target}`, text: `within ${label}, call ${o.calls}`, title: 'This statement is of the observer, or of what it called' });
				}
				if (o.new && this.cur > 0) {
					out.push({ kind: 'observer-new', short: `+ ${target}`, text: `registered ${label}` });
				}
				if (o.called) {
					out.push({ kind: 'observer-called', short: `→ ${target}${o.called > 1 ? ' ×' + o.called : ''}`, text: `called ${label}${o.called > 1 ? ' ×' + o.called : ''}`, title: 'Calls of observers it called are theirs' });
				}
			});
			return out;
		}

		// observersPanel lists the die's observers at the step: what each
		// observes, how many times it has been called, and the steps that
		// called it. It shows only for a die observed in the run.
		observersPanel() {
			if (!this.observed()) {
				return null;
			}
			const obs = this.observersAt(this.cur);
			const head = el('div', { class: 'head' }, el('strong', {}, 'Observers'),
				el('span', { class: 'muted' }, this.form === 'value' || this.form === 'base'
					? ' what each observes is marked beside the YAML'
					: ' see the Value or Base tab for where each observes'));
			if (!obs.length) {
				return el('div', { class: 'gauge-observers' }, head, el('p', { class: 'muted' }, `${this.die} has no observers yet at this step.`));
			}
			const rows = obs.map((o, i) => {
				const calls = this.observerSteps(i, o.target);
				const prev = calls.filter((c) => c < this.cur).pop();
				const next = calls.find((c) => c > this.cur);
				const lines = o.lines && o.lines[this.form === 'base' ? 'base' : 'value'];
				const registered = this.run.steps.findIndex((s, j) => { const p = this.observersAt(j)[i]; return p && p.target === o.target; });
				return el('tr', { class: `${o.called ? 'called' : ''} ${o.running ? 'running' : ''} ${o.new && this.cur > 0 ? 'new' : ''}` },
					el('td', {}, el('code', {
						class: lines ? 'link' : '',
						title: lines ? `Lines ${lines[0]}–${lines[1]} of the YAML` : `${o.target} is absent`,
						onclick: () => lines && this.diff && this.diff.getModifiedEditor().revealLinesInCenter(lines[0], lines[1]),
					}, o.target)),
					el('td', { class: 'muted' }, o.at === o.target ? '' : `registered on ${o.at}`),
					el('td', {}, `${o.calls} ${o.calls === 1 ? 'call' : 'calls'}`),
					el('td', { class: 'nav' },
						el('button', { class: 'secondary', disabled: prev === undefined, title: prev === undefined ? 'No step before this called it' : `Step ${prev}: the step before that called it`, onclick: () => this.setStep(prev) }, '‹'),
						el('button', { class: 'secondary', disabled: next === undefined, title: next === undefined ? 'No step after this calls it' : `Step ${next}: the next step that calls it`, onclick: () => this.setStep(next) }, '›')),
					el('td', { class: 'muted' }, registered > 0 ? el('a', { onclick: () => this.setStep(registered), title: 'The step that registered it' }, `since step ${registered}`) : ''));
			});
			return el('div', { class: 'gauge-observers' }, head, el('table', {}, el('tbody', {}, rows)));
		}

		// markObserved marks, beside the YAML of the value or the base, where
		// each of the die's observers observes, and what the step called.
		markObserved() {
			if (!this.diff) {
				return;
			}
			const editor = this.diff.getModifiedEditor();
			const form = this.form === 'value' || this.form === 'base' ? this.form : null;
			const obs = form ? this.observersAt(this.cur) : [];
			const decorations = [];
			obs.forEach((o, i) => {
				const lines = o.lines && o.lines[form];
				if (!lines) {
					return;
				}
				const label = this.observerLabel(obs, i);
				const active = o.called || o.running;
				decorations.push({
					range: new monaco.Range(lines[0], 1, lines[1], 1),
					options: {
						isWholeLine: true,
						className: active ? 'gauge-observed-line' : undefined,
						linesDecorationsClassName: active ? 'gauge-observed-gutter active' : 'gauge-observed-gutter',
						hoverMessage: { value: `Observed by ${label}${o.called ? ', which this step called' + (o.called > 1 ? ' ' + o.called + ' times' : '') : o.running ? ', which this step is within' : ''}` },
					},
				});
			});
			this.observedDecorations = editor.deltaDecorations(this.observedDecorations || [], decorations);
		}

		// sideBySideNow is whether the diff is side by side: as the learner
		// chose, or else whether the Inspect pane is wide enough.
		sideBySideNow() {
			if (this.sideBySide !== null) {
				return this.sideBySide;
			}
			return !this.outputEl || this.outputEl.clientWidth === 0 || this.outputEl.clientWidth >= SIDE_BY_SIDE_WIDTH;
		}

		// followWidth keeps an unchosen side by side as wide as the output
		// pane allows, as it's resized.
		followWidth() {
			let last = this.sideBySideNow();
			this.resizeObserver = new ResizeObserver(() => {
				const now = this.sideBySideNow();
				if (now === last) {
					return;
				}
				last = now;
				if (this.sideEl) {
					this.sideEl.checked = now;
				}
				if (this.diff) {
					this.diff.updateOptions({ renderSideBySide: now });
				}
			});
			this.resizeObserver.observe(this.outputEl);
		}

		showDiff(was, now, lang) {
			if (!this.diff) {
				this.diff = monaco.editor.createDiffEditor(this.diffHost, {
					theme: 'mentor',
					readOnly: true,
					originalEditable: false,
					automaticLayout: true,
					minimap: { enabled: false },
					scrollBeyondLastLine: false,
					renderOverviewRuler: false,
					fontSize: editorFontSize(),
					renderIndicators: true,
					ignoreTrimWhitespace: false,
					diffAlgorithm: 'advanced',
					hideUnchangedRegions: { enabled: false },
				});
				this.original = monaco.editor.createModel('', lang);
				this.modified = monaco.editor.createModel('', lang);
				this.diff.setModel({ original: this.original, modified: this.modified });
				// a host that fits the diff to its content: as tall as its
				// lines, up to the diff's max-height
				if (this.host.fitDiff) {
					const fit = () => this.fitDiff();
					this.diff.getOriginalEditor().onDidContentSizeChange(fit);
					this.diff.getModifiedEditor().onDidContentSizeChange(fit);
					this.diff.onDidUpdateDiff(fit);
				}
				this.diff.onDidUpdateDiff(() => {
					if (!this.revealDiff) {
						return;
					}
					this.revealDiff = false;
					const change = (this.diff.getLineChanges() || [])[0];
					if (change) {
						const line = Math.max(change.modifiedStartLineNumber, 1);
						this.diff.getModifiedEditor().revealLinesInCenterIfOutsideViewport(line, Math.max(change.modifiedEndLineNumber, line));
					}
				});
			}
			// side by side is as the checkbox shows: Monaco's own fallback to
			// inline, when narrow, would undo a learner's choice
			this.diff.updateOptions({ renderSideBySide: this.sideBySideNow(), useInlineViewWhenSpaceIsLimited: false });
			for (const m of [this.original, this.modified]) {
				monaco.editor.setModelLanguage(m, lang);
			}
			if (this.original.getValue() !== was) {
				this.original.setValue(was);
			}
			if (this.modified.getValue() !== now) {
				this.modified.setValue(now);
			}
		}

		// fitDiff sizes the diff to its content, up to its max-height: the
		// taller of its sides, as aligned, and room for a horizontal
		// scrollbar, and its border.
		fitDiff() {
			const eds = [this.diff.getModifiedEditor()];
			if (this.sideBySideNow()) {
				eds.push(this.diff.getOriginalEditor());
			}
			const content = Math.max(...eds.map((e) => e.getContentHeight()));
			const max = parseFloat(getComputedStyle(this.diffHost).maxHeight) || Infinity;
			const height = Math.min(Math.ceil(content) + 14 + 2, max);
			if (this.diffHost.style.height !== `${height}px`) {
				this.diffHost.style.height = `${height}px`;
			}
		}

		// valueHover is the value of the expression of the code stepped at a
		// position, as the step shown, or else the last before it, left it:
		// the innermost call that returns a value, or variable, there.
		valueHover(position) {
			if (!this.run || this.stale || !this.exprs) {
				return null;
			}
			let best = null;
			for (const x of this.exprs) {
				for (const r of x.ranges) {
					const range = new monaco.Range(r[0], r[1], r[2], r[3]);
					if (range.containsPosition(position) && (!best || best.range.containsRange(range))) {
						best = { x, range };
					}
				}
			}
			if (!best) {
				return null;
			}
			const { x, range } = best;
			const head = `\`${x.source.replace(/`/g, '\'')}\` · \`${x.type}\``;
			for (let i = this.cur; i >= 0; i--) {
				const v = (this.run.steps[i].values || []).find((v) => v.id === x.id);
				if (!v) {
					continue;
				}
				const text = v.text.replace(/```/g, '`\u200b``');
				const notes = [];
				if (v.type && v.type !== x.type && v.text !== 'nil') {
					notes.push(`a \`${v.type}\``);
				}
				notes.push(x.kind === 'var'
					? (i === this.cur ? 'as this step assigned it' : `as step ${i} assigned it`)
					: (i === this.cur ? 'as this step evaluated it' : `as step ${i} evaluated it, the last before this one`));
				if (v.count > 1) {
					notes.push(`the last of ${v.count} times`);
				}
				return {
					range,
					contents: [
						{ value: head },
						{ value: '```' + (text.includes('\n') ? 'yaml' : '') + '\n' + text + '\n```' },
						{ value: `_${notes.join(', ')}_` },
					],
				};
			}
			return { range, contents: [{ value: head }, { value: `_not ${x.kind === 'var' ? 'assigned' : 'evaluated'} by step ${this.cur}_` }] };
		}

		dispose() {
			if (this.resizeObserver) {
				this.resizeObserver.disconnect();
			}
			if (this.diff) {
				this.diff.dispose();
				this.original.dispose();
				this.modified.dispose();
				this.diff = null;
			}
		}
	}

	// GaugePage is a gauge: a Gauge function that makes dies, from blanks,
	// of the resources it reads, and changes them, and the die as each statement left it, in each form it
	// releases as, stepped through with a slider.
	class GaugePage {
		constructor(name) {
			this.name = name;
			this.models = {};
			this.editors = [];
			this.disposables = [];
			this.saveTimers = {};
			this.fileEditors = {}; // file → editor
			this.stepDecorations = [];
			const saved = (vscode.getState() || {}).gauge || {};
			const was = saved[name] || {};
			this.file = was.file || null; // the file shown beside gauge.go
			this.stepper = new Stepper({
				remember: () => this.remember(),
				markStep: (step) => this.markStep(step),
				idleText: () => (this.running ? 'Running the gauge…' : 'Run the gauge to see its steps.'),
				staleText: 'The gauge’s files changed since this run: run it again to see their steps.',
				onRender: () => this.showConsole(),
			}, was);
			this.load().catch((err) => app.replaceChildren(el('p', { class: 'notice error' }, err.message)));
		}

		remember() {
			const state = vscode.getState() || {};
			state.gauge = state.gauge || {};
			state.gauge[this.name] = { ...this.stepper.prefs(), file: this.file };
			vscode.setState(state);
		}

		async load() {
			const data = await call('gauge', { name: this.name });
			if (page !== this) {
				return;
			}
			this.data = data;

			document.body.classList.add('gauge-page');

			const about = el('div', { class: 'readme', html: marked.parse(data.readme || '') });
			rewriteLinks(about, data.path);
			this.statusEl = el('span', { class: 'status muted' });
			const bar = el('div', { class: 'gauge-bar' },
				el('h1', {}, data.title),
				el('details', { class: 'gauge-about' }, el('summary', {}, 'About this gauge'), about),
				el('span', { class: 'spacer' }),
				this.statusEl,
				el('a', { class: 'muted', title: 'Open the gauge’s directory’s gauge.go in VS Code', onclick: () => openFile(`${data.path}/gauge.go`) }, data.path));

			this.runButton = el('button', { onclick: () => this.gauge(), title: 'Ctrl/Cmd+Enter in an editor' }, '▶ Run');
			this.resetButton = el('button', { class: 'secondary', onclick: () => this.reset(), title: 'Restore the gauge’s files as they’re committed' }, 'Reset');
			this.consoleEl = el('div', { class: 'gauge-console' });
			const st = this.stepper;

			// the gauge's other files, the values it reads and its own types,
			// beside gauge.go
			const others = (data.order || Object.keys(data.files)).filter((f) => f !== 'gauge.go');
			const code = split('column', 'gauge.code', [
				pane('gauge.go', [this.runButton, this.resetButton, this.openButton(() => 'gauge.go')], this.editor('gauge.go', 'go', data.files['gauge.go'] || ''), 'pane-editor'),
				this.filesPane(others),
				pane('Console', [], this.consoleEl),
			], [0.62, 0.26, 0.12]);
			// the steps, across the page, under its title; the die a step
			// shows, its forms and its observers, beside the code
			const head = el('header', { class: 'gauge-head' }, bar, st.stepperEl);
			const inspect = pane('Inspect', [st.outputTitle], st.outputEl, 'pane-output');
			app.replaceChildren(el('div', { class: 'gauge-layout' }, head, split('row', 'gauge.columns', [code, inspect], [0.44, 0.56])));
			st.followWidth();
			st.render();
			this.gauge();
		}

		// filesPane is a pane of a gauge's files but gauge.go, a tab each:
		// the values it reads, and the Go files of its own types. Its + makes
		// a new YAML file of values; a tab's context menu renames or deletes
		// one.
		filesPane(files) {
			const host = el('div', { class: 'pane-files' });
			const empty = el('p', { class: 'muted pane-files-empty' }, 'The gauge reads no files of values yet: + makes one, for gauge.go to read.');
			host.append(empty);
			const strip = el('span', { class: 'pane-tabs', role: 'tablist' });
			const add = el('button', { class: 'pane-new', title: 'A new YAML file of values, for gauge.go to read', 'aria-label': 'New YAML file', onclick: () => this.newFile(add) }, '+');
			const open = this.openButton(() => this.file);
			this.filesUI = { host, empty, strip, open, bodies: {}, tabs: {} };
			files.forEach((f) => this.addFileTab(f));
			this.showFile(files.includes(this.file) ? this.file : files[0]);
			return pane(el('span', { class: 'pane-files-head' }, strip, add), [open], host, 'pane-editor');
		}

		// openButton is a pane's button that opens its file, of file(), in
		// VS Code's own editor, beside the gauge.
		openButton(file) {
			return el('button', {
				class: 'secondary pane-open',
				title: 'Open in the editor',
				'aria-label': 'Open in the editor',
				onclick: () => this.openInEditor(file()),
			}, '↗');
		}

		// openInEditor opens a gauge's file in VS Code's own editor, saved
		// first, at the line its editor here has the cursor on.
		async openInEditor(f) {
			if (!f || !this.models[f]) {
				return;
			}
			await this.flush();
			const editor = this.fileEditors[f];
			const pos = editor && editor.getPosition();
			openFile(`${this.data.path}/${f}`, pos ? pos.lineNumber : undefined);
		}

		// addFileTab adds a tab of a file, and its editor: at the end of the
		// tabs, or where place puts it.
		addFileTab(f, place) {
			const ui = this.filesUI;
			ui.bodies[f] = this.editor(f, langOf(f), this.data.files[f] || '');
			ui.host.append(ui.bodies[f]);
			const tab = el('button', {
				role: 'tab',
				title: `${this.data.path}/${f}`,
				'aria-haspopup': 'menu',
				onclick: () => this.showFile(f),
				oncontextmenu: (e) => {
					e.preventDefault();
					const r = tab.getBoundingClientRect();
					this.fileMenu(f, e.clientX || r.left, e.clientY || r.bottom);
				},
			}, f);
			ui.tabs[f] = tab;
			if (place) {
				place(tab);
			} else {
				ui.strip.append(tab);
			}
		}

		// removeFileTab removes a file's tab, and its editor, unsaved.
		removeFileTab(f) {
			const ui = this.filesUI;
			clearTimeout(this.saveTimers[f]);
			delete this.saveTimers[f];
			const editor = this.fileEditors[f];
			if (editor) {
				this.editors = this.editors.filter((e) => e !== editor);
				editor.dispose();
				delete this.fileEditors[f];
			}
			if (this.models[f]) {
				this.models[f].dispose();
				delete this.models[f];
			}
			ui.tabs[f].remove();
			ui.bodies[f].remove();
			delete ui.tabs[f];
			delete ui.bodies[f];
			delete this.data.files[f];
		}

		// showFile shows a file's tab, or, of none, that there's none.
		showFile(f) {
			const ui = this.filesUI;
			this.file = f;
			for (const [n, tab] of Object.entries(ui.tabs)) {
				ui.bodies[n].hidden = n !== f;
				tab.classList.toggle('active', n === f);
				tab.setAttribute('aria-selected', String(n === f));
			}
			ui.empty.hidden = f in ui.tabs;
			ui.open.hidden = !(f in ui.tabs);
			this.remember();
		}

		// askName asks a file's name in an input, in place of an element:
		// Enter submits it, given the input, to put what follows in its
		// place; Escape, leaving or an error-free submit that leaves the
		// input puts the element back.
		askName(anchor, value, label, submit) {
			const input = el('input', { class: 'pane-new-name', value, placeholder: 'name.yaml', 'aria-label': label, spellcheck: 'false', autocomplete: 'off' });
			let busy = false;
			const restore = () => {
				if (input.isConnected) {
					input.replaceWith(anchor);
				}
			};
			input.addEventListener('input', () => input.classList.remove('invalid'));
			input.addEventListener('blur', () => { if (!busy) { restore(); } });
			input.addEventListener('keydown', async (e) => {
				if (e.key === 'Escape') {
					e.preventDefault();
					restore();
					anchor.focus();
					return;
				}
				if (e.key !== 'Enter' || busy) {
					return;
				}
				e.preventDefault();
				const name = input.value.trim();
				if (!name || name === value) {
					restore();
					return;
				}
				busy = true;
				try {
					await submit(name, input);
					restore();
				} catch (err) {
					input.classList.add('invalid');
					input.title = err.message;
					this.statusEl.textContent = err.message;
				} finally {
					busy = false;
				}
			});
			anchor.replaceWith(input);
			input.focus();
			// the name, without its extension, to type over
			const dot = value.lastIndexOf('.');
			input.setSelectionRange(0, dot > 0 ? dot : value.length);
		}

		// newFile asks, in place of the + button, the name of a new YAML file
		// of values, and makes it, as a tab of its own.
		newFile(button) {
			this.askName(button, '', 'The new file’s name', async (name) => {
				if (!/\.(ya?ml|json)$/.test(name)) {
					name += '.yaml';
				}
				if (this.models[name]) {
					this.showFile(name);
					return;
				}
				const r = await call('gaugeCreate', { name: this.name, file: name });
				this.data.files[r.file] = r.content;
				this.addFileTab(r.file);
				this.showFile(r.file);
				this.showStatus();
				setTimeout(() => this.fileEditors[r.file].focus());
			});
		}

		// renameFile asks, in place of its tab, a file's new name, and
		// renames it. gauge.go reads it by its old name until it's changed.
		renameFile(f) {
			this.askName(this.filesUI.tabs[f], f, `The new name of ${f}`, async (name, input) => {
				if (this.models[f] && this.saveTimers[f]) {
					await this.save(f);
				}
				const r = await call('gaugeRename', { name: this.name, file: f, to: name });
				const content = this.models[f].getValue();
				const shown = this.file === f;
				this.removeFileTab(f);
				this.data.files[r.file] = content;
				this.addFileTab(r.file, (tab) => input.replaceWith(tab));
				this.showFile(shown ? r.file : this.file);
				this.fileChanged(f, `gauge.go still reads ${f} by that name: change it to ${r.file}`);
			});
		}

		// deleteFile deletes a file of values.
		async deleteFile(f) {
			try {
				await call('gaugeDelete', { name: this.name, file: f });
			} catch (err) {
				this.statusEl.textContent = err.message;
				return;
			}
			const tabs = Object.keys(this.filesUI.tabs);
			const at = tabs.indexOf(f);
			this.removeFileTab(f);
			if (this.file === f) {
				const rest = tabs.filter((n) => n !== f);
				this.showFile(rest[Math.min(at, rest.length - 1)]);
			}
			this.fileChanged(f, `gauge.go still reads ${f}, which is deleted`);
		}

		// fileChanged marks the run stale, as a file gauge.go may read was
		// renamed or deleted, and says so if gauge.go names it.
		fileChanged(f, warning) {
			this.stepper.stale = !!this.stepper.run;
			this.showStatus();
			const go = this.models['gauge.go'];
			if (go && go.getValue().includes(JSON.stringify(f))) {
				this.statusEl.textContent = warning;
			}
		}

		// fileMenu is a tab's context menu: to rename or delete its file,
		// for a file of values; the Go files of its own types aren't,
		// whose dies diegen generates.
		fileMenu(f, x, y) {
			if (this.closeMenu) {
				this.closeMenu();
			}
			const values = /\.(ya?ml|json)$/.test(f);
			const why = values ? undefined : 'Only files of values are renamed or deleted here';
			const menu = el('div', { class: 'context-menu', role: 'menu', 'aria-label': f });
			const close = () => {
				menu.remove();
				document.removeEventListener('pointerdown', outside, true);
				window.removeEventListener('blur', close);
				window.removeEventListener('resize', close);
				this.closeMenu = null;
			};
			const outside = (e) => {
				if (!menu.contains(e.target)) {
					close();
				}
			};
			const rename = el('button', { role: 'menuitem', disabled: !values, title: why, onclick: () => { close(); this.renameFile(f); } }, 'Rename…');
			// a second click deletes: a webview has no confirm()
			let sure = false;
			const del = el('button', {
				role: 'menuitem',
				class: 'danger',
				disabled: !values,
				title: why,
				onclick: () => {
					if (!sure) {
						sure = true;
						del.textContent = `Delete ${f}? Click again`;
						return;
					}
					close();
					this.deleteFile(f);
				},
			}, 'Delete');
			const open = el('button', { role: 'menuitem', onclick: () => { close(); this.openInEditor(f); } }, 'Open in the editor');
			menu.append(open, rename, del);
			menu.addEventListener('keydown', (e) => {
				const items = [...menu.querySelectorAll('button:not([disabled])')];
				const i = items.indexOf(document.activeElement);
				if (e.key === 'Escape' || e.key === 'Tab') {
					e.preventDefault();
					close();
					this.filesUI.tabs[f] && this.filesUI.tabs[f].focus();
				} else if (e.key === 'ArrowDown' && items.length) {
					e.preventDefault();
					items[(i + 1) % items.length].focus();
				} else if (e.key === 'ArrowUp' && items.length) {
					e.preventDefault();
					items[(i - 1 + items.length) % items.length].focus();
				}
			});
			document.body.append(menu);
			menu.style.left = `${Math.max(0, Math.min(x, window.innerWidth - menu.offsetWidth - 4))}px`;
			menu.style.top = `${Math.max(0, Math.min(y, window.innerHeight - menu.offsetHeight - 4))}px`;
			document.addEventListener('pointerdown', outside, true);
			window.addEventListener('blur', close);
			window.addEventListener('resize', close);
			this.closeMenu = close;
			(values ? rename : menu.querySelector('button')).focus();
		}

		// editor makes an editor of a gauge's file, which saves as it's
		// edited.
		editor(file, lang, content) {
			const uri = monaco.Uri.file(`${root}/${this.data.path}/${file}`);
			const old = monaco.editor.getModel(uri);
			if (old) {
				old.dispose();
			}
			const model = monaco.editor.createModel(content, lang, uri);
			model.updateOptions(lang === 'go' ? { tabSize: 4, insertSpaces: false } : { tabSize: 2, insertSpaces: true });
			this.models[file] = model;
			if (lang === 'go') {
				lsp.open(model);
			}
			const container = el('div', { class: 'editor' });
			const editor = monaco.editor.create(container, {
				model,
				theme: 'mentor',
				automaticLayout: true,
				minimap: { enabled: false },
				scrollBeyondLastLine: false,
				overviewRulerLanes: 0,
				hideCursorInOverviewRuler: true,
				folding: false,
				glyphMargin: false,
				lineDecorationsWidth: 8,
				fixedOverflowWidgets: true,
				fontSize: editorFontSize(),
				padding: { top: 6, bottom: 6 },
				renderLineHighlightOnlyWhenFocus: true,
				stickyScroll: { enabled: false },
			});
			editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => this.gauge());
			editor.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyS, () => this.save(file));
			this.fileEditors[file] = editor;
			if (lang === 'go') {
				editor.addAction({
					id: 'mentor.definition',
					label: 'Go to Definition in VS Code',
					keybindings: [monaco.KeyCode.F12],
					contextMenuGroupId: 'navigation',
					run: (ed) => lsp.definition && lsp.definition(ed.getModel(), ed.getPosition()),
				});
			}
			if (file === 'gauge.go') {
				this.goEditor = editor;
				// a hover of an expression shows its value at the step shown
				this.disposables.push(monaco.languages.registerHoverProvider('go', {
					provideHover: (m, position) => (m === model ? this.stepper.valueHover(position) : null),
				}));
				// a click in the margin steps to the statement of its line
				editor.onMouseDown((e) => {
					const t = e.target.type;
					if (t === monaco.editor.MouseTargetType.GUTTER_LINE_NUMBERS || t === monaco.editor.MouseTargetType.GUTTER_LINE_DECORATIONS) {
						this.stepper.stepToLine(e.target.position.lineNumber);
					}
				});
			}
			this.editors.push(editor);
			this.disposables.push(model.onDidChangeContent(() => {
				this.scheduleSave(file);
				this.stepper.stale = true;
				this.showStatus();
			}));
			return container;
		}

		scheduleSave(file) {
			clearTimeout(this.saveTimers[file]);
			this.saveTimers[file] = setTimeout(() => this.save(file), 400);
		}

		async save(file) {
			clearTimeout(this.saveTimers[file]);
			delete this.saveTimers[file];
			const model = this.models[file];
			await call('gaugeSave', { name: this.name, file, content: model.getValue() });
			if (file.endsWith('.go')) {
				lsp.saved(model);
			}
		}

		async flush() {
			await Promise.all(Object.keys(this.saveTimers).map((f) => this.save(f)));
		}

		async reset() {
			const data = await call('gaugeReset', { name: this.name });
			for (const [file, content] of Object.entries(data.files)) {
				const model = this.models[file];
				if (model && model.getValue() !== content) {
					model.pushEditOperations([], [{ range: model.getFullModelRange(), text: content }], () => null);
				} else if (!model) {
					// a committed file deleted or renamed, restored
					this.data.files[file] = content;
					this.addFileTab(file);
					if (!(this.file in this.filesUI.tabs)) {
						this.showFile(file);
					}
				}
			}
			await this.flush();
			this.gauge();
		}

		// gauge runs the gauge, and shows what it recorded.
		async gauge() {
			if (this.running) {
				this.again = true;
				return;
			}
			this.running = true;
			this.runButton.disabled = true;
			this.statusEl.replaceChildren(el('span', { class: 'spinner' }), ' Running…');
			try {
				await this.flush();
				const r = await call('gaugeRun', { name: this.name });
				if (page !== this) {
					return;
				}
				const result = r.result || null;
				const st = this.stepper;
				st.stale = false;
				this.output = r;
				if (result && result.steps && result.steps.length) {
					// keep the step, when the run has as many, and the die,
					// if the run shows it; else m, or the first it shows
					st.load(result, r.exprs, true, ['m']);
				} else if (r.build || r.error) {
					// keep the last run's steps, as stale, to read while
					// fixing it
					st.stale = !!st.run;
				}
			} catch (err) {
				this.output = { error: err.message };
			} finally {
				this.running = false;
				this.runButton.disabled = false;
			}
			this.showStatus();
			this.stepper.render();
			if (this.again) {
				this.again = false;
				this.gauge();
			}
		}

		showStatus() {
			if (this.running) {
				return;
			}
			const r = this.output || {};
			const { run, stale } = this.stepper;
			if (r.build) {
				this.statusEl.textContent = 'The gauge doesn’t build';
			} else if (r.error) {
				this.statusEl.textContent = 'The gauge didn’t run';
			} else if (run && run.panic) {
				this.statusEl.textContent = 'Gauge panicked';
			} else if (stale) {
				this.statusEl.textContent = 'Edited since the run: run it again';
			} else if (run) {
				this.statusEl.textContent = `${run.steps.length} steps`;
			} else {
				this.statusEl.textContent = '';
			}
		}

		showConsole() {
			const r = this.output || {};
			const parts = [];
			if (r.build) {
				parts.push(el('ul', { class: 'build-errors' }, r.build.split('\n').map((line) => {
					const m = line.match(/^([\w.-]+):(\d+):(\d+):/);
					const known = m && this.fileEditors[m[1]];
					return el('li', known ? { class: 'link', onclick: () => this.reveal(parseInt(m[2], 10), parseInt(m[3], 10), m[1]) } : {}, line);
				})));
			}
			if (r.error) {
				parts.push(el('p', { class: 'notice error' }, r.error));
			}
			// what follows the last step shows only at it
			const { run, stale } = this.stepper;
			const last = !run || this.stepper.cur === run.steps.length - 1;
			if (run && run.panic && !stale && last) {
				parts.push(el('p', { class: 'notice error' }, `panic: ${run.panic}, after the last step`));
			}
			if (run && run.truncated && last) {
				parts.push(el('p', { class: 'notice' }, 'The gauge recorded its first 1000 steps, and stopped recording.'));
			}
			if (r.output && !r.build) {
				const { text, more } = this.outputAt(r);
				parts.push(el('div', { class: 'file' }, 'output'));
				if (text) {
					parts.push(el('pre', {}, text));
				}
				if (more) {
					parts.push(el('p', { class: 'muted' }, 'Later steps write more.'));
				}
			}
			this.consoleEl.replaceChildren(...parts);
		}

		// outputAt is what the gauge wrote by the end of the step shown, of
		// all it wrote, and whether later steps write more. A step records
		// how many bytes had been written; the last shows them all, with
		// what the gauge wrote after it, such as a panic's.
		outputAt(r) {
			const { run, cur } = this.stepper;
			const step = run && run.steps[cur];
			if (!step || typeof step.output !== 'number' || step.output < 0 || cur === run.steps.length - 1) {
				return { text: r.output, more: false };
			}
			if (this.outputBytes === undefined || this.outputBytesOf !== r) {
				this.outputBytesOf = r;
				this.outputBytes = new TextEncoder().encode(r.output);
			}
			const text = new TextDecoder().decode(this.outputBytes.subarray(0, step.output));
			return { text, more: step.output < this.outputBytes.length };
		}

		// reveal reveals a line of a gauge's file, by default gauge.go.
		reveal(line, column, file) {
			const editor = this.fileEditors[file || 'gauge.go'];
			if (!editor) {
				return;
			}
			if (file && file !== 'gauge.go' && this.showFile) {
				this.showFile(file);
			}
			editor.revealLineInCenterIfOutsideViewport(line);
			editor.setPosition({ lineNumber: line, column: column || 1 });
			editor.focus();
		}

		// markStep marks the statement of a step in gauge.go, and what it
		// did, as pills after it.
		markStep(step) {
			const model = this.models['gauge.go'];
			if (!model || !this.goEditor) {
				return;
			}
			const st = this.stepper;
			if (!step || !step.line || st.stale) {
				this.stepDecorations = model.deltaDecorations(this.stepDecorations, []);
				return;
			}
			if (st.revealStep) {
				st.revealStep = false;
				this.goEditor.revealLinesInCenterIfOutsideViewport(step.line, Math.min(step.endLine, model.getLineCount()));
			}
			this.stepDecorations = model.deltaDecorations(this.stepDecorations, st.stepDecorations(model, step));
		}

		async leave() {
			if (this.closeMenu) {
				this.closeMenu();
			}
			await this.flush().catch(() => {});
			this.stepper.dispose();
			for (const e of this.editors) {
				e.dispose();
			}
			for (const d of this.disposables) {
				d.dispose();
			}
			for (const model of Object.values(this.models)) {
				model.dispose();
			}
			document.body.classList.remove('gauge-page');
		}
	}

	// ---- a lesson ----

	class LessonPage {
		constructor(dir) {
			this.dir = dir;
			this.models = {}; // file → model
			this.cards = new Map(); // task → TaskCard
			this.saveTimers = {};
			this.dirty = new Set();
			this.edited = new Set(); // tasks edited since their tests ran, most recent last
			this.settled = null; // tasks a quiet check has reported, as it runs
			this.first = 0; // the task a quiet check runs first, as it was just edited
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
				this.disposables.push(model.onDidChangeContent((e) => {
					if (!this.remote) {
						this.noteEdit(file, e.changes);
						this.scheduleSave(file);
					}
					this.refreshViews(file);
					// a trace is of the code as it was run
					for (const card of this.cards.values()) {
						card.traceStale();
					}
				}));
			}
			// a hover of an expression in a task's editor shows its value at
			// the step its trace shows: the trace of the card hovered, as
			// each card's editor shows the same file
			this.disposables.push(monaco.languages.registerHoverProvider('go', {
				provideHover: (m, position) => {
					const card = this.hoverCard;
					return card && card.traceShown() && card.editors.some((e) => e.model === m && e.file === TRACE_FILE) ? card.stepper.valueHover(position) : null;
				},
			}));

			const article = el('article', { class: 'readme', html: marked.parse(data.readme) });
			forPage(article);
			rewriteLinks(article, data.path);
			colorize(article);

			const nav = el('div', { class: 'nav' },
				el('a', { onclick: () => navigate({ page: 'course' }) }, '← All lessons'),
				el('span', { class: 'spacer' }),
				data.prev ? el('a', { onclick: () => navigate({ page: 'lesson', dir: data.prev }, true) }, '‹ Previous') : null,
				data.next ? el('a', { onclick: () => navigate({ page: 'lesson', dir: data.next }, true) }, 'Next ›') : null);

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
		// section about mentor test.
		placeCheck(article) {
			const heading = [...article.querySelectorAll('h2')].find((h) => /^check it/i.test(h.textContent.trim()));
			this.summary = el('div', { class: 'summary' });
			this.checkButton = el('button', { onclick: () => this.check() }, 'Check the whole lesson');
			const panel = el('div', { class: 'check' },
				this.checkButton,
				el('span', { class: 'muted' }, ' runs every task’s tests, as mentor test does, and marks the lesson done when they pass.'),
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

		// noteEdit notes the tasks whose code an edit of a file changed, so
		// that their tests run first, for feedback as soon as can be.
		noteEdit(file, changes) {
			for (const c of changes) {
				const line = c.range.startLineNumber;
				for (const card of this.cards.values()) {
					if (card.spans().some((s) => s.file === file && s.start <= line && line <= s.end + 1)) {
						this.edited.delete(card.n);
						this.edited.add(card.n);
					}
				}
			}
		}

		async flush() {
			await Promise.all([...this.dirty].map((f) => this.save(f)));
		}

		setSaveStatus(text) {
			this.saveStatus = text;
			this.renderSaveStatus();
		}

		// renderSaveStatus shows, by each task, whether its file is saved,
		// with a spinner while the tests of what's saved run quietly.
		renderSaveStatus() {
			const text = this.saveStatus || '';
			const testing = this.autoRunning && !this.dirty.size;
			for (const card of this.cards.values()) {
				if (testing) {
					card.statusEl.replaceChildren(el('span', { class: 'spinner' }), ` ${text ? `${text}; running` : 'Running'} the tests…`);
				} else {
					card.statusEl.textContent = text;
				}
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

		// run runs a task's tests, n, or with 0 every task's. Traced, the
		// report has a trace of what the tests did with the learner's code,
		// step by step.
		async run(n, trace) {
			await this.flush();
			return call('test', { dir: this.dir, task: n, trace: !!trace });
		}

		async check() {
			this.checkButton.disabled = true;
			this.checking = true;
			this.renderIcons();
			this.summary.replaceChildren(el('span', { class: 'spinner' }), ' Running every task’s tests…');
			try {
				const r = await this.run(0, true);
				this.applyReport(r, 0, false);
			} catch (err) {
				this.summary.replaceChildren(el('p', { class: 'notice error' }, err.message));
			} finally {
				this.checkButton.disabled = false;
				this.checking = false;
				this.renderIcons();
			}
		}

		// renderIcons shows, of each task, a spinner while its tests run,
		// and otherwise its state.
		renderIcons() {
			for (const card of this.cards.values()) {
				card.renderIcon();
			}
		}

		// checkQuietly runs every task's tests as the page opens, to show
		// what's done already, without reporting what isn't.
		checkQuietly() {
			this.autoCheck();
		}

		// autoCheck runs every task's tests quietly, as the page opens and
		// after each save: a task that passes turns green, and one that
		// doesn't reports nothing until it's run. Each task's trace is of
		// the same run, so that it steps through the code as it passed or
		// failed. A check asked for while one
		// runs runs once more after it, and a result of code that's changed
		// since it started is dropped, as the next check replaces it.
		async autoCheck() {
			this.autoPending = true;
			if (this.autoRunning) {
				return;
			}
			this.autoRunning = true;
			this.renderIdleTraces();
			this.renderIcons();
			this.renderSaveStatus();
			try {
				while (this.autoPending && page === this && !this.dirty.size) {
					this.autoPending = false;
					this.settled = new Set();
					this.renderIcons();
					// the task just edited runs first, of the same build,
					// and its report comes first, to tested
					const first = [...this.edited].reverse().find((n) => this.cards.has(n)) || 0;
					this.edited.clear();
					this.first = first;
					let r;
					try {
						r = await call('test', { dir: this.dir, task: 0, trace: true, first });
					} catch (err) {
						// shown when a task is run
						continue;
					} finally {
						this.first = 0;
					}
					if (this.current()) {
						this.applyReport(r, 0, true, this.settled);
					} else if (first && !this.edited.size) {
						// checked again, with the task still first
						this.edited.add(first);
					}
				}
			} finally {
				this.autoRunning = false;
				this.settled = null;
				this.first = 0;
				this.renderIdleTraces();
				this.renderIcons();
				this.renderSaveStatus();
			}
		}

		// renderIdleTraces shows, of each trace without a run yet, whether
		// the tests run to trace it.
		renderIdleTraces() {
			for (const card of this.cards.values()) {
				if (card.stepper && !card.stepper.run) {
					card.stepper.render();
				}
			}
		}

		// current says whether a quiet check's results are of the code as
		// it is: none of it changed, or is to be checked again, since.
		current() {
			return page === this && !this.autoPending && !this.dirty.size;
		}

		// tested shows the report of a task that a quiet check ran first, as
		// it was just edited, before the other tasks' tests run. A report of
		// code that doesn't build waits for the check's, which says so of
		// every task.
		tested({ dir, task, report }) {
			if (dir !== this.dir || !task || task !== this.first || !this.settled || !this.current() || report.kind !== 'tested') {
				return;
			}
			this.applyTaskQuietly(report, task);
		}

		// applyTaskQuietly shows, of a quiet check, a run of a task's tests
		// that ran first, as its code was edited: whether it passes, and its
		// trace. Its spinner stops while the other tasks' tests run.
		applyTaskQuietly(r, n) {
			for (const t of r.tasks || []) {
				const card = this.cards.get(t.task);
				if (card) {
					card.showTest(t, true);
				}
			}
			const card = this.cards.get(n);
			if (card.traceable()) {
				card.showTrace(r);
			}
			this.settled.add(n);
			card.renderIcon();
			this.updateProgress();
		}

		// applyReport shows a test run: of a task, n, or of the whole lesson,
		// 0. quiet shows what passed, without reporting what didn't. The
		// traces of tasks in keep, already shown of the same code, stay.
		applyReport(r, n, quiet, keep) {
			if (n === 0) {
				// each task's trace, of a run of every task; none, as of
				// code that doesn't compile, leaves the trace before stale
				for (const card of this.cards.values()) {
					if (card.traceable() && !(keep && keep.has(card.n))) {
						const trace = r.traces && r.traces[card.n];
						card.showTrace(trace ? { trace } : null);
					}
				}
			}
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
				el('strong', {}, `✓ Lesson ${this.data.number} is done, and signed off.`), ' ',
				r.next
					? el('a', { onclick: () => navigate({ page: 'lesson', dir: r.next }, true) }, 'On to the next lesson →')
					: 'That was your masterpiece: your apprenticeship is complete.');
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
			this.renderIcon();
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
			this.hintsEl = el('div', { class: 'hints' });
			// the hints, collapsed, each within collapsed too
			this.hintsDetails = el('details', { class: 'task-disclosure task-hints' },
				el('summary', {}, el('strong', {}, 'Hints')),
				this.hintsEl);
			this.statusEl = el('span', { class: 'status' });
			this.resultEl = el('div', { class: 'result' });
			this.traceEl = el('div');
			this.diffEl = el('div');
			// the solution, collapsed: fetched as it's opened, of the code
			// as it is then, and let go as it's closed
			this.solutionDetails = el('details', { class: 'task-disclosure task-solution' },
				el('summary', { title: 'Your code beside a finished version of it' }, el('strong', {}, 'Compare with a finished version')),
				this.diffEl);
			this.solutionDetails.addEventListener('toggle', () => {
				if (this.solutionDetails.open) {
					this.compare();
				} else {
					this.closeDiff();
				}
			});
			const text = el('div', { class: 'text', html });
			rewriteLinks(text, lesson.data.path);
			this.el = el('section', { class: 'task', id: `task-${n}`, 'data-state': 'todo' },
				el('header', {}, this.iconEl, el('h3', {}, `Task ${n}`), t ? el('span', { class: 'subtitle' }, t.title) : null),
				text,
				this.editorsEl,
				this.elsewhereEl,
				el('div', { class: 'toolbar' }, this.runButton, this.statusEl),
				this.resultEl,
				this.hintsDetails,
				this.traceEl,
				this.solutionDetails);
			this.showHints((lesson.data.hints || {})[n] || []);
		}

		// showHints shows the task's hints, each collapsed until the learner
		// opens it, its summary a teaser of the idea it gives: as a content
		// warning would, enough, perhaps, for it to click unopened.
		showHints(hints) {
			const { lesson } = this;
			this.hintsEl.replaceChildren(...hints.map((h, i) => {
				const body = el('div', { class: 'hint-body', html: marked.parse(h.text) });
				rewriteLinks(body, lesson.data.path);
				colorize(body);
				const teaser = h.teaser ? el('span', { class: 'hint-teaser', html: marked.parseInline(h.teaser) }) : null;
				return el('details', { class: 'hint task-hint' },
					el('summary', {}, '💡 ', el('strong', {}, `Hint ${i + 1}`), teaser ? ': ' : null, teaser),
					body);
			}));
			this.hintsDetails.hidden = hints.length === 0;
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
					theme: 'mentor',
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
					id: 'mentor.definition',
					label: 'Go to Definition in VS Code',
					keybindings: [monaco.KeyCode.F12],
					contextMenuGroupId: 'navigation',
					run: (ed) => lsp.definition && lsp.definition(ed.getModel(), ed.getPosition()),
				});
				// the trace's step marks are the editor's own, as each card's
				// editor shows the same model
				entry.trace = editor.createDecorationsCollection();
				editor.onMouseMove(() => { this.lesson.hoverCard = this; });
				// a click in the margin steps to the statement of its line
				editor.onMouseDown((e) => {
					const t = e.target.type;
					if (this.traceShown() && file === TRACE_FILE && (t === monaco.editor.MouseTargetType.GUTTER_LINE_NUMBERS || t === monaco.editor.MouseTargetType.GUTTER_LINE_DECORATIONS)) {
						this.stepper.stepToLine(e.target.position.lineNumber);
					}
				});
				this.track(entry);
				this.refresh();
				const first = this.taskRanges(entry)[0];
				if (first) {
					editor.setPosition({ lineNumber: first.startLineNumber, column: 1 });
				}
			}
			// a function to implement can be stepped through before it's
			// run: the page traces it as it opens
			if (this.traceable() && !this.stepper) {
				this.mountTrace();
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
			this.renderIcon();
			if (this.lesson.cards.get(this.n) === this) {
				this.lesson.updateProgress();
			}
		}

		// renderIcon shows a spinner while the task's tests run, by its run
		// or every task's, until a quiet check reports it, and otherwise its
		// state.
		renderIcon() {
			const settled = this.lesson.settled && this.lesson.settled.has(this.n);
			if (this.running || this.lesson.checking || (this.lesson.autoRunning && !settled)) {
				if (!this.iconEl.querySelector('.spinner')) {
					this.iconEl.replaceChildren(el('span', { class: 'spinner', role: 'status', 'aria-label': `Running task ${this.n}’s tests` }));
				}
				return;
			}
			this.iconEl.textContent = { pass: '✓', fail: '✗', todo: '○' }[this.state] || '○';
		}

		async run() {
			if (this.running) {
				return;
			}
			this.running = true;
			this.renderIcon();
			this.runButton.disabled = true;
			this.resultEl.replaceChildren(el('span', { class: 'spinner' }), ` Running task ${this.n}’s tests…`);
			try {
				const r = await this.lesson.run(this.n, true);
				this.lesson.applyReport(r, this.n, false);
				this.showTrace(r);
			} catch (err) {
				this.showMessage('fail', err.message);
			} finally {
				this.running = false;
				this.renderIcon();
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

		// compare shows the learner's code beside the solution's.
		async compare() {
			this.closeDiff();
			this.diffEl.replaceChildren(el('p', { class: 'muted' }, 'Loading…'));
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
			if (!this.solutionDetails.open) {
				// closed while it loaded
				this.diffEl.replaceChildren();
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
		}

		// ---- the trace: what the tests did with the learner's code ----

		// traceShown reports whether the trace is expanded: only then does
		// the editor show its steps.
		traceShown() {
			return !!(this.stepper && this.traceDetails && this.traceDetails.open);
		}

		// traceable reports whether the task has a function of the lesson's
		// traced file to implement, whose calls by the tests a trace steps
		// through.
		traceable() {
			return this.spans().some((s) => s.file === TRACE_FILE && s.func);
		}

		// showTrace shows a run's trace: what the task's tests did with the
		// learner's code, step by step, a call at a time. A run without one,
		// as of code that doesn't compile, keeps the trace before, as stale.
		showTrace(r) {
			const result = r && r.trace && r.trace.result;
			if (!result) {
				this.traceStale();
				return;
			}
			if (!this.stepper) {
				this.mountTrace();
			}
			this.trace = { result, exprs: r.trace.exprs || [] };
			const calls = (result.calls || []).length;
			this.showCall(Math.min(this.call || 1, Math.max(calls, 1)), true);
		}

		mountTrace() {
			const st = new Stepper({
				remember: () => {
					const state = vscode.getState() || {};
					state.trace = st.prefs();
					vscode.setState(state);
				},
				markStep: (step) => this.markStep(step),
				fitDiff: true,
				idleText: () => (this.lesson.autoRunning ? `Running the tests to step through your code…` : `Run task ${this.n} to step through what its tests did with your code.`),
				staleText: 'Your code changed since this run: run the task again to step through it.',
				notices: (step) => this.stepNotices(step),
				absentText: (name) => (name.startsWith(RETURNED) ? `${name} is what the call returned: it’s shown at the call’s last step, as it returns.` : null),
			}, (vscode.getState() || {}).trace);
			this.stepper = st;
			this.callsEl = el('span', { class: 'trace-calls' });
			this.signatureEl = el('div', { class: 'trace-signature' });
			// collapsed until the learner opens it, a task's as they left it
			const key = `${this.lesson.dir}#${this.n}`;
			const open = !!((vscode.getState() || {}).traceOpen || {})[key];
			const details = el('details', { class: 'task-disclosure task-trace', open },
				el('summary', { title: 'As the tests ran it: each statement is a step, and each die it holds is shown' }, el('strong', {}, 'Step through your code')),
				// the call, as its dies read, and the die inspected, on a line
				el('div', { class: 'trace-head' }, this.callsEl, this.signatureEl, st.outputTitle),
				st.stepperEl,
				st.outputEl);
			details.addEventListener('toggle', () => {
				const state = vscode.getState() || {};
				// the editor marks the step only while the trace shows
				st.render();
				state.traceOpen = typeof state.traceOpen === 'object' && state.traceOpen ? state.traceOpen : {};
				if (details.open) {
					state.traceOpen[key] = true;
				} else {
					delete state.traceOpen[key];
				}
				vscode.setState(state);
			});
			this.traceDetails = details;
			this.traceEl.replaceChildren(details);
			st.followWidth();
			st.render();
		}

		// showCall shows the steps of a call the tests made of the learner's
		// code, k, from 1: with keep, at the step shown before, if the call
		// has as many.
		showCall(k, keep) {
			const res = this.trace.result;
			const calls = res.calls || [];
			this.call = k;
			const c = calls[k - 1];
			let steps = calls.length ? res.steps.filter((s) => s.call === k) : res.steps;
			// what the call was passed shows at each of its steps, and what
			// it returned at its last, as it returns
			if (c) {
				// an argument the parameter shows as it was passed, at each step,
				// isn't shown again
				const same = c.args.filter((a) => sameAsParam(a, c, steps));
				this.sameArgs = new Set(same.map((a) => a.name));
				const args = c.args.filter((a) => !same.includes(a)).map((a) => passed(a, `${ARG}${a.name}`));
				const results = c.results.map((a, i) => passed(a, `${RETURNED}${a.name || '#' + (i + 1)}`));
				steps = steps.map((s, i) => ({ ...s, dies: [...args, ...s.dies, ...(i === steps.length - 1 ? results : [])] }));
			}
			const st = this.stepper;
			this.signatureEl.replaceChildren(...(c ? this.signature(c, steps.length - 1) : []));
			if (steps.length) {
				// the panic is the run's, after its last step
				st.load({ steps, truncated: res.truncated, panic: k === calls.length ? res.panic : undefined }, this.trace.exprs, keep, liveliest(steps));
			} else {
				st.clear();
			}
			if (calls.length > 1) {
				const pick = el('select', {
					'aria-label': 'Call',
					title: 'Each call the tests made of your code',
					onchange: (e) => { st.revealStep = true; this.showCall(parseInt(e.target.value, 10), false); },
				}, calls.map((call, i) => el('option', { value: i + 1, selected: i + 1 === k }, `call ${i + 1} of ${calls.length}: ${call.func}${call.panic ? ' (panicked)' : ''}`)));
				this.callsEl.replaceChildren(el('span', { class: 'muted' }, 'The tests made '), pick);
			} else if (calls.length === 1) {
				// the signature says what was called
				this.callsEl.replaceChildren();
			} else {
				this.callsEl.replaceChildren(el('span', { class: 'muted' }, 'The tests didn’t call your code.'));
			}
			st.render();
		}

		// signature is a call, as the dies it was passed and returned read:
		// Retry(update) → DeploymentDie, each a link that inspects it, a
		// result at the call's last step, last. A call passed no die is its
		// function's name alone: Scale → DeploymentDie.
		signature(c, last) {
			const st = this.stepper;
			const value = (a, name, label, step) => el('a', {
				class: 'trace-value',
				title: `${name}: ${a.type || 'nil'}\n${clip(a.text, 400)}`,
				onclick: () => {
					st.die = name;
					if (step !== undefined) {
						st.setStep(step);
					} else {
						st.render();
					}
				},
			}, label);
			// a die by its name, or else fallback; a nil die as nil
			const label = (a, fallback) => {
				if (a.name) {
					return a.die ? a.name : `${a.name}=nil`;
				}
				return a.die ? fallback : 'nil';
			};
			// an argument its parameter shows as passed is the parameter's
			const owner = c.func.replace(/\.func$/, '');
			const nameOf = (a, prefix, i) => (prefix === ARG && this.sameArgs && this.sameArgs.has(a.name)
				? `${owner}.${a.name}`
				: `${prefix}${a.name || '#' + (i + 1)}`);
			const list = (vals, prefix, step) => vals.flatMap((a, i) => [
				i ? ', ' : '',
				// an unnamed die by its type, such as DeploymentDie
				value(a, nameOf(a, prefix, i), label(a, a.die ? a.die.type.split('.').pop() : `#${i + 1}`), step),
			]);
			const out = [el('code', {}, c.func)];
			if (c.args.length) {
				out.push('(', ...list(c.args, ARG), ')');
			}
			if (c.panic) {
				out.push(' ', el('span', { class: 'trace-panic' }, `panicked: ${c.panic}`));
			} else if (!c.returned) {
				out.push(' ', el('span', { class: 'muted' }, 'didn’t return'));
			} else if (c.results.length) {
				out.push(' → ', ...list(c.results, RETURNED, last));
			}
			return out;
		}

		// traceStale marks the trace as of code that's changed since.
		traceStale() {
			if (this.stepper && this.stepper.run && !this.stepper.stale) {
				this.stepper.stale = true;
				this.stepper.render();
			}
		}

		// traced reports whether an editor shows a step's statement.
		traced(entry, step) {
			return entry.file === TRACE_FILE && !!step && step.line > 0
				&& this.visible(entry).some((r) => step.line >= r.startLineNumber && step.line <= r.endLineNumber);
		}

		// markStep marks a step's statement in the editor that shows it, and
		// what it did, as pills after it. A step the editors don't show, of a
		// function the task's code called, marks the statement that called
		// it instead.
		markStep(step) {
			const st = this.stepper;
			if (!this.traceShown()) {
				// collapsed, the trace marks nothing
				step = null;
			}
			const caller = step && !st.stale && !this.editors.some((e) => this.traced(e, step)) ? this.caller() : null;
			for (const entry of this.editors) {
				if (!entry.trace) {
					continue;
				}
				if (step && !st.stale && this.traced(entry, step)) {
					entry.trace.set(st.stepDecorations(entry.model, step));
					if (st.revealStep) {
						entry.editor.revealLinesInCenterIfOutsideViewport(step.line, step.endLine);
					}
				} else if (caller && this.traced(entry, caller)) {
					const end = Math.min(caller.endLine, entry.model.getLineCount());
					const at = entry.model.getLineMaxColumn(end);
					entry.trace.set([{
						range: new monaco.Range(caller.line, 1, end, 1),
						options: { isWholeLine: true, className: 'trace-caller-line', linesDecorationsClassName: 'gauge-step-gutter', hoverMessage: { value: 'Calling: the step shown is of what this statement called' } },
					}, {
						range: new monaco.Range(end, at, end, at),
						options: { showIfCollapsed: true, after: { content: 'calling ↓', inlineClassName: 'gauge-pill calling', cursorStops: monaco.editor.InjectedTextCursorStops.None } },
					}]);
				} else {
					entry.trace.set([]);
				}
			}
			st.revealStep = false;
		}

		// caller is the statement of the task's code the step shown is
		// within: the last step before it shown as calling, that the task's
		// editors show, and that hasn't returned since.
		caller() {
			const { run, cur } = this.stepper;
			const steps = run.steps;
			const same = (a, b) => a.line === b.line && a.endLine === b.endLine;
			for (let i = cur - 1; i >= 0; i--) {
				const s = steps[i];
				if (!s.calling || !this.editors.some((e) => this.traced(e, s))) {
					continue;
				}
				// its own step, after its calls, is as it returned
				if (!steps.slice(i + 1, cur + 1).some((t) => !t.calling && same(t, s))) {
					return s;
				}
			}
			return null;
		}

		// stepNotices say where a step is that the task's editors don't show,
		// such as a function of another task its code calls.
		stepNotices(step) {
			if (!step || !step.line || this.stepper.stale || this.editors.some((e) => this.traced(e, step))) {
				return [];
			}
			const lesson = this.lesson;
			const path = `${lesson.data.path}/${TRACE_FILE}`;
			const other = [...lesson.cards.values()].find((c) => c !== this && c.editors.some((e) => c.traced(e, step)));
			return [el('p', { class: 'notice trace-elsewhere' },
				`This step is outside task ${this.n}’s code, at line ${step.line}: `,
				el('code', {}, step.source), ' ',
				other
					? el('a', { onclick: () => lesson.reveal(path, step.line, other) }, `See it in task ${other.n}`)
					: el('a', { onclick: () => openFile(path, step.line) }, `Open ${TRACE_FILE}`))];
		}

		dispose() {
			this.closeDiff();
			if (this.stepper) {
				this.stepper.dispose();
			}
			for (const entry of this.editors) {
				entry.editor.dispose();
			}
		}
	}

	// TRACE_FILE is the file of a lesson a trace steps through.
	const TRACE_FILE = 'exercise.go';

	// ARG and RETURNED name the values a call of a trace was passed and
	// returned, as its steps show them, such as "arg server".
	const ARG = 'arg ';
	const RETURNED = 'returned ';

	// sameAsParam reports whether a call's argument is as its parameter
	// shows it at the first step of the call that shows it, in each form:
	// the step of the call as it began, its parameters as passed. The
	// parameter, from there, shows what the call does to it, a mutable
	// die's writes included, so the argument needn't be shown apart. Its
	// function's variables are named by it, as a closure's by the function
	// it's within: Update.m, of a call of Update.func.
	function sameAsParam(a, c, steps) {
		if (!a.die || !a.name) {
			return false;
		}
		const name = `${c.func.replace(/\.func$/, '')}.${a.name}`;
		for (const s of steps) {
			const d = s.dies.find((x) => x.name === name);
			if (d) {
				return Object.keys(a.die.forms).every((f) => (d.forms[f] || {}).text === a.die.forms[f].text && (d.forms[f] || {}).error === a.die.forms[f].error);
			}
		}
		return false;
	}

	// passed is a die a call was passed or returned, as a step shows a die,
	// by name, in each of its forms: a nil die has none.
	function passed(a, name) {
		if (a.die) {
			return { name, type: a.die.type, forms: a.die.forms };
		}
		return { name, type: a.type || 'nil', forms: { value: { text: a.text } }, plain: true, note: `${name} is a nil die.` };
	}

	// liveliest are the names of the dies steps show, those the last step
	// shows first, as a trace opens at it, then those that change most, then
	// what the call returned, its own dies, and what it was passed: the die
	// a trace shows first.
	function liveliest(steps) {
		const last = new Set(steps.length ? steps[steps.length - 1].dies.map((d) => d.name) : []);
		const counts = new Map();
		steps.forEach((s, i) => {
			for (const d of s.dies) {
				const p = i > 0 && steps[i - 1].dies.find((x) => x.name === d.name);
				const text = (x, f) => (x.forms[f] || {}).text;
				const n = !p ? 0 : ['value', 'intent'].filter((f) => text(p, f) !== text(d, f)).length;
				counts.set(d.name, (counts.get(d.name) || 0) + n);
			}
		});
		const rank = (n) => (n.startsWith(RETURNED) ? 0 : n.startsWith(ARG) ? 2 : 1);
		return [...counts.keys()].sort((a, b) => (last.has(b) - last.has(a)) || (counts.get(b) - counts.get(a)) || (rank(a) - rank(b)));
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

		// renderIcon does nothing: the imports have no tests, so no icon.
		renderIcon() {}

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
