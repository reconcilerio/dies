# Learn dies

Learn dies as an apprentice in the tool and die shop: hands-on lessons that take you from the first blank to jigs and observers, and end with a masterpiece of your own. The `mentor` command is your mentor. Each lesson explains a skill, then sets you work to finish, and checks it with tests that tell you what's still wrong, in plain words. Each lesson builds on the ones before it.

[![Open in GitHub Codespaces](https://github.com/codespaces/badge.svg)](https://codespaces.new/reconcilerio/dies?devcontainer_path=.devcontainer/devcontainer.json)

## Start

**In a Codespace:** open the badge above. You get an editor in your browser, with Go and everything the lessons need already compiled. Then, in its terminal:

```sh
mentor
```

**On your own machine:** you need Go 1.27 or later and a clone of this repository.

```sh
cd tutorials
go run ./mentor        # or: alias mentor='go run ./mentor'
```

The first run compiles the Kubernetes types the lessons use, which takes a minute. `go run ./mentor warm` does that ahead of time.

### In VS Code

The tutorials' VS Code extension adds **Dies Tutorials** to the activity bar, beside Explorer and Search: a list of the lessons, by part, and of the gauges. Each opens in a tab of its own, so you can keep several open, or side by side. A lesson is a page: its explanation, with an editor of each task in place of its list of tasks. Each editor shows the part of `exercise.go` its task changes and saves to the file as you type. It completes and checks your Go as VS Code does, and **Run** checks just that task, turning it green when it passes. Under it, **Step through your code** steps through what the task's tests did with your code, as a gauge does: each call they made of your functions, a statement at a time, with each die your code held, named by its function, such as `Update.m`, and the dies each call was passed and returned, or the panic that ended it. A gauge steps through its code with a slider across the top, beside its code and files and an **Inspect** pane of what each step did to its dies, which you can resize.

In the Codespace it's installed already: it opens as the Codespace starts, or select **Dies Tutorials** in the activity bar or the status bar. On your own machine, install it once, then run **Dies Tutorials: Open** from the command palette:

```sh
go run ./mentor vscode
```

It needs gopls, which VS Code's Go extension installs, and the internet, for its editor. It runs `mentor serve --stdio` and talks to it through VS Code, so it opens no network port.

## Your own gauges

In the shop, a gauge is how you check your work. Here, a gauge is a directory of [`gauges/`](gauges): a `Gauge` function, in `gauge.go`, that makes dies of values it reads and changes them, a step per statement. Make one of your own, of a ConfigMap of `input.yaml` to start, and open it from **Dies Tutorials**:

```sh
go run ./mentor gauge new my-gauge
```

Gauge any kind you like: feed its blank YAML of that kind, from as many files beside `gauge.go` as you like. The page edits each of them, in a tab of its own. To gauge dies of your own types, declare the types, marked for dies, in a Go file beside `gauge.go`: the gauge generates their dies before each run, as lesson 16 explains. [`owntypes`](gauges/owntypes) is such a gauge, to start from:

```sh
go run ./mentor gauge new my-types --from owntypes
```

## How a lesson works

Each lesson is a directory of [`lessons/`](lessons):

- `README.md` explains the topic a section at a time, each with a task to try its idea, and ends with a task that puts them together.
- `exercise.go` is your bench: a function for each task the lesson sets, with a `TODO` to replace.
- `exercise_test.go` is how your mentor checks your work. You don't need to read it: `mentor test` explains each failure.

Work through the README, edit `exercise.go`, and have it checked:

| Command                      | Does                                                                 |
| ---------------------------- | -------------------------------------------------------------------- |
| `mentor`                     | Your progress, and the lesson to do next                             |
| `mentor test`                | Checks the lesson you're on, and moves you on when it passes         |
| `mentor watch`               | Checks it again each time you save                                   |
| `mentor hint`                | Reveals a hint of the task you're on, one more each time             |
| `mentor solution`            | Shows how your mentor's version differs from your code               |
| `mentor solution --apply`    | Replaces your code with your mentor's version, keeping yours         |
| `mentor reset`               | Starts the lesson over, keeping your code                            |

Each takes a lesson, such as `mentor test 2`, to work on one out of order, and `mentor hint` a task after it, such as `mentor hint 2 3`. Your progress, and any code `mentor` replaces, is kept in `.progress/`, which git ignores. Each lesson's finished version, your mentor's own work, is in its `solution/` directory, if you'd rather read it there. Its tests build only with `-tags solution`, so `go test ./...` runs just yours.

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

A lesson's solution is its source: its stub, the `exercise.go` a learner starts from, is generated from it. `mentor sync`, which `make generate` runs, generates each lesson's stub from its solution, and copies each lesson's tests to its solution. `mentor verify`, which `make test` runs, checks each lesson's solution passes its tests, and that its stub is the one its solution generates, and fails each task through the tests' feedback, as a learner starts it, rather than with a panic or a build error.

In CI, `make verify` checks the stubs are committed as their solutions generate them, in this repository and the pull requests to it, and the tests run only the solutions. A fork's stubs are a learner's work, which CI leaves alone: `SKIP_TUTORIAL_STUBS=1` leaves them alone in `make generate`, `make verify` and `make test` too.

A solution marks the code its stub has in place of its own, in block comments, which gofmt leaves where they are:

```go
func BlankKind() string {
	/*mentor:stub
	// TODO(1): read the kind from dieappsv1.DeploymentDieBlank.
	_ = dieappsv1.DeploymentDieBlank
	return ""
	*/
	return dieappsv1.DeploymentDieBlank.Kind().Get()
	/*mentor:end*/
}
```

The stub has the lines within `/*mentor:stub` and `*/`, as they're written, in place of the solution's lines after them, to `/*mentor:end*/`. Lines within `/*mentor:solution*/` and `/*mentor:end*/` are the solution's alone, such as the markers of a type the learner writes. A solution declares no function its stub doesn't: a helper hidden from the stub isn't where the learner writes, nor in the solution they compare theirs with, so each task's solution does its work itself. `mentor sync` and `mentor verify` refuse a solution that does. Each marker is on a line of its own. The stub imports only what it uses of the solution's imports, and a file of which the stub has nothing, not even its package clause, isn't of the stub. A learner sees the solution, by `mentor solution` or in the VS Code page, without its markers.

diegen copies a type's doc and its fields' to its dies, and reads its markers from its doc or from a comment of markers alone above it, so a marker can't be within them: where a type's doc or markers differ, as a lesson's learner marks its types, the stub's lines and the solution's are each the whole declaration, separated from the markers by a blank line, as in [lesson 16](lessons/16-owntypes/solution/exercise.go). `mentor sync` says where one is.

A new lesson needs:
- a directory in `lessons/`, named `NN-slug`, with `lesson.json`, `README.md`, `HINTS.md` and `exercise_test.go`;
- its solution in the lesson's `solution/` directory, of the same package name, marked for its stub. `mentor sync` writes the lesson's stub, `exercise.go`, and the solution's tests, which build only with the `solution` build tag: `go test -tags solution ./lessons/.../solution/...` runs them.

A lesson whose learner generates dies sets `"generate": true` in `lesson.json`, so `mentor test` runs diegen on the learner's package first. If its stub has no markers yet, and so doesn't build, `"expectBuildError"` is a pattern every build error of the stub must match; if it has them, `mentor verify` generates its dies to test it. `go generate` in this directory, which `make generate` runs, generates the dies of [`course/`](course) and of every solution.

Its README introduces an idea in each `##` section, followed by its tasks, each a paragraph that starts `**Task N.**`, and ends with a `## Put it together` section, whose task builds on the others' functions in a scenario of its own. Its tests are subtests named `task N: …`, one for each `TODO(N)`, and use [`internal/check`](internal/check), whose failures say what should be true and how to get there.

A task whose function returns an error is also tested with an error it must return. Writes don't return errors, so the errors are at the boundaries: `check.FailingClient` makes a client whose requests fail with `check.Injected`, and `check.Propagated` checks the function returned it. Where the function has no client, test the errors its input can cause, such as YAML that doesn't parse, or content an unstructured node can't be written to. `check.Run` calls a learner's function that returns nothing, as `check.Call` does one that returns a value.

The README is read on GitHub, beside `mentor test`, and in the VS Code page, where each task has an editor and a **Run** button. Text only for the terminal goes between `<!-- cli -->` and `<!-- /cli -->`, and its text for the page in a `<!-- gui … -->` comment, as markdown: GitHub hides the comment, and the page swaps the one for the other. Either can be whole paragraphs, each comment on a line of its own, or words within one. The page already replaces the `## Check it` section with a check of the whole lesson.

Its `HINTS.md` has the hints of each task, a section headed `## Task N: teaser` each, revealed one at a time in the order they're written: a nudge toward the idea first, then the code. The teaser, shown before its hint is opened, is a few words of the idea the hint gives, not of what to do: enough, on its own, for the idea to click, as `A blank is a die` is. A hint is of its task alone, even if that repeats another task's. `mentor verify` checks every task has a hint, and every hint a task.

The VS Code extension's page shows each task's editor with the top-level declarations whose doc or body has its `TODO(N)`, with the comments above them, such as markers. A task whose `TODO` doesn't sit in each declaration it changes, or needs another declaration in view, such as a type it uses, names them in `lesson.json`, as `"fragments": {"1": ["Recipe", "RecipeSpec"]}`. `mentor verify` checks every task has code to show. The page is in [`mentor/web`](mentor/web), and the extension, which `mentor vscode` packs and installs, in [`vscode`](vscode).
