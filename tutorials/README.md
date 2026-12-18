# Learn dies

Hands-on lessons that teach dies from the first blank to jigs and observers. Each lesson explains a topic, then gives you code to finish and tests that tell you what's still wrong, in plain words. Each lesson builds on the ones before it.

[![Open in GitHub Codespaces](https://github.com/codespaces/badge.svg)](https://codespaces.new/reconcilerio/dies?devcontainer_path=.devcontainer/tutorials/devcontainer.json)

## Start

**In a Codespace:** open the badge above. You get an editor in your browser, with Go and everything the lessons need already compiled. Then, in its terminal:

```sh
tutor
```

**On your own machine:** you need Go 1.27 or later and a clone of this repository.

```sh
cd tutorials
go run ./tutor        # or: alias tutor='go run ./tutor'
```

The first run compiles the Kubernetes types the lessons use, which takes a minute. `go run ./tutor warm` does that ahead of time.

### In VS Code, a page a lesson

The tutorials' VS Code extension shows each lesson as a page: its explanation, with an editor of each task in place of its list of tasks. Each editor shows the part of `exercise.go` its task changes and saves to the file as you type. It completes and checks your Go as VS Code does, and **Run** checks just that task, turning it green when it passes.

In the Codespace it's installed already: it opens as the Codespace starts, or select **Dies Tutorials** in the status bar. On your own machine, install it once, then run **Dies Tutorials: Open** from the command palette:

```sh
go run ./tutor vscode
```

It needs gopls, which VS Code's Go extension installs, and the internet, for its editor. It runs `tutor serve --stdio` and talks to it through VS Code, so it opens no network port.

## How a lesson works

Each lesson is a directory of [`lessons/`](lessons):

- `README.md` explains the topic a section at a time, each with a task to try its idea, and ends with a task that puts them together.
- `exercise.go` has a function for each task, with a `TODO` to replace.
- `exercise_test.go` checks your work. You don't need to read it: `tutor test` explains each failure.

Work through the README, edit `exercise.go`, and check it:

| Command                     | Does                                                                 |
| --------------------------- | -------------------------------------------------------------------- |
| `tutor`                     | Your progress, and the lesson to do next                             |
| `tutor test`                | Checks the lesson you're on, and moves you on when it passes         |
| `tutor watch`               | Checks it again each time you save                                   |
| `tutor hint`                | Reveals a hint of the task you're on, one more each time             |
| `tutor solution`            | Shows how a finished version differs from your code                  |
| `tutor solution --apply`    | Replaces your code with the finished version, keeping yours          |
| `tutor reset`               | Starts the lesson over, keeping your code                            |

Each takes a lesson, such as `tutor test 2`, to work on one out of order, and `tutor hint` a task after it, such as `tutor hint 2 3`. Your progress, and any code `tutor` replaces, is kept in `.progress/`, which git ignores. Each lesson's finished version is in its `solution/` directory, if you'd rather read it there. Its tests build only with `-tags solution`, so `go test ./...` runs just yours.

## Lessons

**Part 1: Basics**

1. [Blanks and reading fields](lessons/01-blanks)
2. [Stamping: immutable and mutable dies](lessons/02-stamping)
3. [Field handles and presence](lessons/03-handles)
4. [Errors](lessons/04-errors)
5. [Nested dies, roots and unions](lessons/05-nesting)
6. [List maps](lessons/06-listmaps)
7. [Atomic lists](lessons/07-lists)
8. [Maps](lessons/08-maps)
9. [Feeding and releasing](lessons/09-feeding)

**Part 2: Intent and patches**

10. [Intent](lessons/10-intent)
11. [Patches and scopes](lessons/11-patches)
12. [Copying between dies](lessons/12-copying)

**Part 3: The die client**

13. [A typed client](lessons/13-client)
14. [Server-side apply](lessons/14-apply)
15. [Status and lists](lessons/15-status)

**Part 4: Your own types**

16. [Dies for your own types](lessons/16-owntypes)
17. [Dies for another package's types](lessons/17-foreign)
18. [Validation from markers](lessons/18-markers)
19. [Validation and defaulting logic](lessons/19-logic)
20. [Conversion between versions](lessons/20-conversion)

**Part 5: Advanced**

21. [Unstructured dies](lessons/21-unstructured)
22. [Molds](lessons/22-molds)
23. [JSONPath](lessons/23-jsonpath)
24. [Observers](lessons/24-observers)
25. [Jigs](lessons/25-jigs)

**Part 6: Capstone**

26. [A reconciler](lessons/26-capstone)

## For maintainers

A lesson's solution is its source: its stub, the `exercise.go` a learner starts from, is generated from it. `tutor sync`, which `make generate` runs, generates each lesson's stub from its solution, and copies each lesson's tests to its solution. `tutor verify`, which `make test` runs, checks each lesson's solution passes its tests, and that its stub is the one its solution generates, and fails each task through the tests' feedback, as a learner starts it, rather than with a panic or a build error.

In CI, `make verify` checks the stubs are committed as their solutions generate them, in this repository and the pull requests to it, and the tests run only the solutions. A fork's stubs are a learner's work, which CI leaves alone: `SKIP_TUTORIAL_STUBS=1` leaves them alone in `make generate`, `make verify` and `make test` too.

A solution marks the code its stub has in place of its own, in block comments, which gofmt leaves where they are:

```go
func BlankKind() string {
	/*tutor:stub
	// TODO(1): read the kind from dieappsv1.DeploymentBlank.
	_ = dieappsv1.DeploymentBlank
	return ""
	*/
	return dieappsv1.DeploymentBlank.Kind().Get()
	/*tutor:end*/
}
```

The stub has the lines within `/*tutor:stub` and `*/`, as they're written, in place of the solution's lines after them, to `/*tutor:end*/`. Lines within `/*tutor:solution*/` and `/*tutor:end*/` are the solution's alone, such as the markers of a type the learner writes. A solution declares no function its stub doesn't: a helper hidden from the stub isn't where the learner writes, nor in the solution they compare theirs with, so each task's solution does its work itself. `tutor sync` and `tutor verify` refuse a solution that does. Each marker is on a line of its own. The stub imports only what it uses of the solution's imports, and a file of which the stub has nothing, not even its package clause, isn't of the stub. A learner sees the solution, by `tutor solution` or in the VS Code page, without its markers.

diegen copies a type's doc and its fields' to its dies, and reads its markers from its doc or from a comment of markers alone above it, so a marker can't be within them: where a type's doc or markers differ, as a lesson's learner marks its types, the stub's lines and the solution's are each the whole declaration, separated from the markers by a blank line, as in [lesson 16](lessons/16-owntypes/solution/exercise.go). `tutor sync` says where one is.

A new lesson needs:
- a directory in `lessons/`, named `NN-slug`, with `lesson.json`, `README.md`, `HINTS.md` and `exercise_test.go`;
- its solution in the lesson's `solution/` directory, of the same package name, marked for its stub. `tutor sync` writes the lesson's stub, `exercise.go`, and the solution's tests, which build only with the `solution` build tag: `go test -tags solution ./lessons/.../solution/...` runs them.

A lesson whose learner generates dies sets `"generate": true` in `lesson.json`, so `tutor test` runs diegen on the learner's package first. If its stub has no markers yet, and so doesn't build, `"expectBuildError"` is a pattern every build error of the stub must match; if it has them, `tutor verify` generates its dies to test it. `go generate` in this directory, which `make generate` runs, generates the dies of [`course/`](course) and of every solution.

Its README introduces an idea in each `##` section, followed by its tasks, each a paragraph that starts `**Task N.**`, and ends with a `## Put it together` section, whose task builds on the others' functions in a scenario of its own. Its tests are subtests named `task N: …`, one for each `TODO(N)`, and use [`internal/check`](internal/check), whose failures say what should be true and how to get there.

A task whose function returns an error is also tested with an error it must return. Writes don't return errors, so the errors are at the boundaries: `check.FailingClient` makes a client whose requests fail with `check.Injected`, and `check.Propagated` checks the function returned it. Where the function has no client, test the errors its input can cause, such as YAML that doesn't parse, or content an unstructured node can't be written to. `check.Run` calls a learner's function that returns nothing, as `check.Call` does one that returns a value.

The README is read on GitHub, beside `tutor test`, and in the VS Code page, where each task has an editor and a **Run** button. Text only for the terminal goes between `<!-- cli -->` and `<!-- /cli -->`, and its text for the page in a `<!-- gui … -->` comment, as markdown: GitHub hides the comment, and the page swaps the one for the other. Either can be whole paragraphs, each comment on a line of its own, or words within one. The page already replaces the `## Check it` section with a check of the whole lesson.

Its `HINTS.md` has the hints of each task, a section headed `## Task N` each, revealed one at a time in the order they're written: a nudge toward the idea first, then the code. A hint is of its task alone, even if that repeats another task's. `tutor verify` checks every task has a hint, and every hint a task.

The VS Code extension's page shows each task's editor with the top-level declarations whose doc or body has its `TODO(N)`, with the comments above them, such as markers. A task whose `TODO` doesn't sit in each declaration it changes, or needs another declaration in view, such as a type it uses, names them in `lesson.json`, as `"fragments": {"1": ["Recipe", "RecipeSpec"]}`. `tutor verify` checks every task has code to show. The page is in [`tutor/web`](tutor/web), and the extension, which `tutor vscode` packs and installs, in [`vscode`](vscode).
