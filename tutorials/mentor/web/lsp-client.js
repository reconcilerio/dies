// A small client of the language server protocol, for Monaco's editors of
// Go, whose server is gopls, through mentor. Every model is a whole file on
// disk, with its real file:// URI, so that gopls sees exactly what the
// editors show.
//
// It speaks just what the editors need: documents opened and changed,
// diagnostics, completions, hover, signature help, formatting and
// definitions.

(function () {
	'use strict';

	const COMPLETION_KINDS = {}; // LSP CompletionItemKind → Monaco's, set on register

	class LSPClient {
		// send posts a message of the protocol to gopls.
		constructor(send) {
			this.send = send;
			this.nextId = 1;
			this.pending = new Map();
			this.models = new Map(); // uri → model
			this.diagnostics = new Map(); // uri → LSP diagnostics
			this.listeners = [];
			this.ready = null;
		}

		receive(msg) {
			if (msg.id !== undefined && msg.method === undefined) {
				const p = this.pending.get(msg.id);
				if (p) {
					this.pending.delete(msg.id);
					if (msg.error) {
						p.reject(new Error(msg.error.message));
					} else {
						p.resolve(msg.result);
					}
				}
				return;
			}
			if (msg.id !== undefined) {
				// a request of the server's own: answer what we can, and
				// nothing else
				let result = null;
				if (msg.method === 'workspace/configuration') {
					result = (msg.params.items || []).map(() => null);
				}
				this.send({ jsonrpc: '2.0', id: msg.id, result });
				return;
			}
			if (msg.method === 'textDocument/publishDiagnostics') {
				this.publish(msg.params);
			}
		}

		request(method, params) {
			const id = this.nextId++;
			return new Promise((resolve, reject) => {
				this.pending.set(id, { resolve, reject });
				this.send({ jsonrpc: '2.0', id, method, params });
			});
		}

		notify(method, params) {
			this.send({ jsonrpc: '2.0', method, params });
		}

		start(root) {
			if (this.ready) {
				return this.ready;
			}
			const rootUri = monaco.Uri.file(root).toString();
			this.ready = this.request('initialize', {
				processId: null,
				clientInfo: { name: 'dies-tutorials' },
				rootUri,
				workspaceFolders: [{ uri: rootUri, name: 'tutorials' }],
				capabilities: {
					general: { positionEncodings: ['utf-16'] },
					workspace: { configuration: true, didChangeWatchedFiles: { dynamicRegistration: false } },
					textDocument: {
						synchronization: { didSave: true, dynamicRegistration: false },
						completion: {
							contextSupport: true,
							completionItem: {
								snippetSupport: true,
								documentationFormat: ['markdown', 'plaintext'],
								deprecatedSupport: true,
							},
						},
						hover: { contentFormat: ['markdown', 'plaintext'] },
						signatureHelp: {
							signatureInformation: {
								documentationFormat: ['markdown', 'plaintext'],
								parameterInformation: { labelOffsetSupport: true },
							},
						},
						definition: {},
						formatting: {},
						publishDiagnostics: {},
					},
				},
				initializationOptions: { usePlaceholders: true },
			}).then((result) => {
				this.notify('initialized', {});
				return result;
			});
			return this.ready;
		}

		// open tells gopls of a model, and every change to it after.
		async open(model) {
			await this.ready;
			const uri = model.uri.toString();
			this.models.set(uri, model);
			this.notify('textDocument/didOpen', {
				textDocument: { uri, languageId: 'go', version: model.getVersionId(), text: model.getValue() },
			});
			const sub = model.onDidChangeContent(() => {
				this.notify('textDocument/didChange', {
					textDocument: { uri, version: model.getVersionId() },
					contentChanges: [{ text: model.getValue() }],
				});
			});
			model.onWillDispose(() => {
				sub.dispose();
				this.models.delete(uri);
				this.diagnostics.delete(uri);
				this.notify('textDocument/didClose', { textDocument: { uri } });
			});
		}

		saved(model) {
			this.notify('textDocument/didSave', { textDocument: { uri: model.uri.toString() } });
		}

		// onDiagnostics calls fn with a model's URI each time its
		// diagnostics change.
		onDiagnostics(fn) {
			this.listeners.push(fn);
		}

		publish({ uri, diagnostics }) {
			const key = monaco.Uri.parse(uri).toString();
			this.diagnostics.set(key, diagnostics);
			const model = this.models.get(key);
			if (model) {
				monaco.editor.setModelMarkers(model, 'gopls', diagnostics.map((d) => ({
					severity: severity(d.severity),
					message: d.message,
					source: d.source,
					code: typeof d.code === 'object' ? d.code.value : d.code,
					...toRange(d.range),
				})));
			}
			for (const fn of this.listeners) {
				fn(key);
			}
		}

		// register registers Monaco's providers of Go with gopls.
		register(definition) {
			const K = monaco.languages.CompletionItemKind;
			Object.assign(COMPLETION_KINDS, {
				1: K.Text, 2: K.Method, 3: K.Function, 4: K.Constructor, 5: K.Field, 6: K.Variable,
				7: K.Class, 8: K.Interface, 9: K.Module, 10: K.Property, 11: K.Unit, 12: K.Value,
				13: K.Enum, 14: K.Keyword, 15: K.Snippet, 16: K.Color, 17: K.File, 18: K.Reference,
				19: K.Folder, 20: K.EnumMember, 21: K.Constant, 22: K.Struct, 23: K.Event,
				24: K.Operator, 25: K.TypeParameter,
			});
			const client = this;
			const doc = (model) => ({ uri: model.uri.toString() });
			// isDeep reports whether a completion reaches through another
			// name, as gopls labels them: Method().Field, pkg.Var.Field
			const isDeep = (item) => (item.filterText || item.label).includes('.');

			monaco.languages.registerCompletionItemProvider('go', {
				triggerCharacters: ['.'],
				async provideCompletionItems(model, position, context) {
					if (!client.models.has(model.uri.toString())) {
						return { suggestions: [] };
					}
					const result = await client.request('textDocument/completion', {
						textDocument: doc(model),
						position: toPosition(position),
						context: { triggerKind: context.triggerKind + 1, triggerCharacter: context.triggerCharacter },
					});
					const items = Array.isArray(result) ? result : (result && result.items) || [];
					const word = model.getWordUntilPosition(position);
					const fallback = new monaco.Range(position.lineNumber, word.startColumn, position.lineNumber, word.endColumn);
					return {
						incomplete: !!(result && result.isIncomplete),
						suggestions: items.map((item) => {
							const edit = item.textEdit;
							const range = edit ? toMonacoRange(edit.range || edit.replace) : fallback;
							return {
								label: item.label,
								kind: COMPLETION_KINDS[item.kind] ?? K.Text,
								detail: item.detail,
								documentation: markup(item.documentation),
								insertText: edit ? edit.newText : item.insertText || item.label,
								insertTextRules: item.insertTextFormat === 2 ? monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet : undefined,
								range,
								filterText: item.filterText,
								// gopls's deep completions (Method().Field, chained to
								// reach the expected type) can outrank the bare
								// name; keep its order but put them after the
								// direct candidates
								sortText: (isDeep(item) ? '1' : '0') + (item.sortText || item.label),
								// no preselect: Monaco would select gopls's pick
								// ahead of the sort order above
								tags: item.deprecated ? [monaco.languages.CompletionItemTag.Deprecated] : undefined,
								additionalTextEdits: (item.additionalTextEdits || []).map(toEdit),
							};
						}),
					};
				},
			});

			monaco.languages.registerHoverProvider('go', {
				async provideHover(model, position) {
					const result = await client.request('textDocument/hover', { textDocument: doc(model), position: toPosition(position) });
					if (!result || !result.contents) {
						return null;
					}
					const contents = Array.isArray(result.contents) ? result.contents : [result.contents];
					return {
						contents: contents.map((c) => (typeof c === 'string' ? { value: c } : markup(c))),
						range: result.range ? toMonacoRange(result.range) : undefined,
					};
				},
			});

			monaco.languages.registerSignatureHelpProvider('go', {
				signatureHelpTriggerCharacters: ['(', ','],
				signatureHelpRetriggerCharacters: [')'],
				async provideSignatureHelp(model, position) {
					const result = await client.request('textDocument/signatureHelp', { textDocument: doc(model), position: toPosition(position) });
					if (!result || !result.signatures || result.signatures.length === 0) {
						return null;
					}
					return {
						value: {
							activeSignature: result.activeSignature || 0,
							activeParameter: result.activeParameter || 0,
							signatures: result.signatures.map((s) => ({
								label: s.label,
								documentation: markup(s.documentation),
								parameters: (s.parameters || []).map((p) => ({ label: p.label, documentation: markup(p.documentation) })),
							})),
						},
						dispose() {},
					};
				},
			});

			monaco.languages.registerDocumentFormattingEditProvider('go', {
				async provideDocumentFormattingEdits(model, options) {
					const edits = await client.request('textDocument/formatting', {
						textDocument: doc(model),
						options: { tabSize: options.tabSize, insertSpaces: options.insertSpaces },
					});
					return (edits || []).map(toEdit);
				},
			});

			// definitions open in VS Code, beside the page: most are in files
			// the page doesn't show
			this.definition = async (model, position) => {
				const result = await client.request('textDocument/definition', { textDocument: doc(model), position: toPosition(position) });
				const loc = Array.isArray(result) ? result[0] : result;
				if (loc) {
					const uri = loc.uri || loc.targetUri;
					const range = loc.range || loc.targetSelectionRange;
					definition(monaco.Uri.parse(uri).fsPath, range.start.line + 1);
				}
			};
		}
	}

	function severity(s) {
		const S = monaco.MarkerSeverity;
		return { 1: S.Error, 2: S.Warning, 3: S.Info, 4: S.Hint }[s] || S.Error;
	}

	function markup(m) {
		if (!m) {
			return undefined;
		}
		if (typeof m === 'string') {
			return { value: m };
		}
		if (m.kind === 'plaintext') {
			return { value: m.value.replace(/[\\`*_{}[\]()#+\-.!<>]/g, '\\$&') };
		}
		return { value: m.value, isTrusted: false };
	}

	function toPosition(p) {
		return { line: p.lineNumber - 1, character: p.column - 1 };
	}

	function toRange(r) {
		return {
			startLineNumber: r.start.line + 1,
			startColumn: r.start.character + 1,
			endLineNumber: r.end.line + 1,
			endColumn: r.end.character + 1,
		};
	}

	function toMonacoRange(r) {
		const x = toRange(r);
		return new monaco.Range(x.startLineNumber, x.startColumn, x.endLineNumber, x.endColumn);
	}

	function toEdit(e) {
		return { range: toMonacoRange(e.range), text: e.newText };
	}

	window.LSPClient = LSPClient;
})();
