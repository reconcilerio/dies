# Design of dies v2

This document records why dies v2 is built the way it is: the principles behind it, the decisions that follow from them, and what each one costs. It's for people changing dies. To use dies, read the [README](README.md).

## Principles

1. **A die records what you meant, not only what the object is.** Every write is kept as intent beside the value it was made on, and everything that leaves a die is built from that intent: patches, applies, diffs and conversions.
2. **The wire is the source of truth.** Behaviour follows what the API server does with JSON, not what Go does with structs: presence, explicit zeros, list maps by key, atomic structs, `null`. It's checked against a real kube-apiserver, not only against the fake.
3. **Upstream is the input, not a dependency to wrap.** Dies are generated from the same source and markers as `k8s.io/api`, hold the upstream types, and hand them back unchanged. Kubernetes describes its types once, and dies don't describe them a second time.
4. **Mistakes fail at compile time where possible, at run time loudly otherwise, and never silently.** Types make misuse impossible where Go allows. A mistake in the code panics, while data from outside returns an error.
5. **Generated code is the user's code.** It lands in users' repositories, so it lints cleanly, starts with the user's header, costs nothing at init, and compiles to as little as possible.
6. **Decisions are measured.** Performance claims below come from benchmarks in the repository. Correctness is more important than raw performance.

## The die model

### An immutable base plus an intent overlay

A die holds a base value, which is never changed, and a persistent overlay of the writes made since. A write costs about the depth of its path, whatever the object's size. On a Deployment with 50 containers of 50 env vars each, a write takes 277 ns, where v0's deep copy on every stamp took 86 µs. Reads walk the path and stay flat too (about 740 ns). `die.DeepCopy` is O(1), because neither the base nor the overlay is ever mutated.

### Patches are encoded from intent, not from the Go value

The Go value can't tell `replicas: 0` from "unset", or "cleared" from "never mentioned". Intent can, so it decides what a patch sends:
- Explicit zeros are sent.
- `Clear` sends `null`, owned and absent, wherever the server accepts it.
- `Empty` sends `[]`.
- Untouched fields never appear, even ones without `omitempty`.
- Removing a map entry or list-map element leaves it out, because an apply can't remove what another manager owns.

**Writing a field's default is intent.** It says what you want, so an apply sends it and the applier owns the field. Only list-map keys are normalized by their defaults, so that an unset key and its default find the same element.

**New list-map elements are appended.** A map is unordered, and server-side apply orders elements it hasn't seen the same way. Ownership is by key, not position. Code that wants an order may sort in an observer or set the list whole. A list that's given in another order than this, as by `die.StampValue` or `Replace`, is set whole, as its order can't be said by key. That takes ownership of every element, so it's only done where writes by key would leave another order.

**Scopes fold rather than reset.** `die.Subresource("status")`, `die.Only` and `die.Except` narrow what a release sends. Intent a scope leaves out is folded into the base rather than discarded. Discarding it first lost the object's identity: a status apply had no name, because the name was only intent. Scopes are arguments to a release, not methods that change the die. What a patch sends belongs to the patch, and one scope can serve several releases.

### Presence is kept beside the base

Decoding records what was present on the wire, zero or not, and the fields the Go type doesn't have, at every level. Releases put back exactly what came in. A value set from Go follows Go's rules, because Go is all it has. Setting a pod template whole once sent `"containers": null` in an apply, which would have cleared another owner's containers. The presence tree exists to prevent that. It also records what was cleared once intent is folded into the base, as Go's rules would bring back an empty field that isn't `omitempty`.

### Decoding resets intent; Rebase keeps it

A die decoded from a server response is exactly what the server has, with no intent laid over it. Keeping intent across a new value is explicit: `die.Rebase(d, latest)`. `die.Tare` folds intent into the base after a successful write. Taring, as on a scale, starts the next measurement.

## The shape of the API

### One method per field, returning a handle

Every field accessor returns a handle: a `StringValue`, `Int32Optional` or the like for a leaf, a collection (`ListMap`, `Map`, `List`), or a child die. For example: `c.Image().Get()`, `.Set("busybox")`, `.Has()`, `.Clear()`.

Writes return nothing. A handle costs one allocation and about 15 ns.

The die's own methods keep a `Die` prefix (`DieStamp`, `DieMutable`), because every other method on a die is a field accessor. Generation fails when an accessor would collide with one, and `+die:field:…,accessor=` renames it.

### Handles and child dies are locations

Navigating a blank gives a typed location that can be declared at package level: `DeploymentDieBlank.Spec().Template()`. Scopes, jigs, diffs and JSONPath all take locations, so code never spells out a path. Bindings that need matching types are checked by the compiler. A location from another root type is refused at run time, rather than silently matching nothing.

A list map's `AtEach` is a location too, of every element: the element's die at `[*]`. A map's is of every entry's value. Observers, scopes, comparisons, jigs, `die.Values` and `die.Locations` take it, so each needs no method or function of its own for elements, and one within it, such as `AtEach().Image()`, comes with it. Its type is that of one element's die, so its reads and writes compile, but panic, as it has no one value. A type of its own would be another for every die and handle.

### Reads have no side effects; writes create

A missing element reads as zero, with its keys set, and the first write creates it. A get-chain through absent parents is safe to read and creates the parents only when written.

### Immutable and mutable dies are separate types

Every die is a pair: `DeploymentDie`, which only reads, and `DeploymentDieMut`, which also writes in place.

An alternative design where a single type has mutable/immutable modes, like Dies v0, was rejected. One type that could be either compiled writes to an immutable die, and those writes failed at run time. A write through a child had nowhere to go and panicked, while one on a root returned a new root, so the same call meant two things. Now an immutable die has no writing methods at all:
- Blanks are immutable.
- `DieStamp` passes a mutable copy and returns an immutable die.
- `DieMutable()` and `DieImmutable()` always copy.
- Methods Go requires on both, such as `metav1.Object`'s setters, panic on the immutable die.

The cost is spelling the mutable type in stamp functions (`func(m *DeploymentDieMut)`), and a duplicate type hierarchy.

### Compiled once, not once per die

Go compiles a generic method once per shape of type argument. Every pointer type is one shape, while every struct is its own. So:
- The bases that hold a die's state, `DieBase` and `DieMutBase`, aren't generic. A die is declared as a type of one, `type DeploymentDie base.DieBase`, as a handle is of its own base, rather than as a struct that embeds it: the die has the methods of what the base embeds, which isn't exported, so editors don't suggest a base as a field of every die and handle, and a package can reach the base of another's handle by converting it. A generic base's methods are compiled for each die, and again in every package that can reach it: when they were `DieBase[*T, M]`, they were four fifths of the functions of a package that only named `PodTemplateSpecDie`. A die's types are instead what its generated `DieTypes` method returns nil pointers of, for the functions that take any die. The method only returns constants, so it adds 0.3% to core/v1.
- The methods that name a die's types, such as `DieStamp`, and an object die's `metav1.Object` methods are generated on each die, over functions that take any die. They are compiled once per die.
- The handles of leaves, lists, list maps and maps are types generated for each type of leaf or element, such as `PullPolicyDieValue`, `TolerationDieItems`, `ContainerDieListMap` and `QuantityDieMapByResourceName`, over bases and functions that aren't generic. As generic types, their methods were compiled again in every package that could reach them, which through a die's accessors is every package that uses the die: they were four fifths of the functions of a package that only named `PodTemplateSpecDie`. A declared type's methods are compiled once, in its own package. The cost is more generated source, and that two packages' handles of the same type can be different types. `die.Value`, `die.Optional`, `die.List`, `die.ListMap` and `die.Map`, and their mutable forms, are interfaces that all of them have, for generic code.
- The handles' `Map`, `Reduce`, `Filter`, `Find`, `Any` and `Every` are generic methods, which Go compiles only where they are called. As ordinary methods of every handle type, they and a `RemoveFunc` made core/v1 17% larger; as generic ones, they add less than 1%. That's why `Any` is `Any[T struct{}](fn die.ElemPredicate[E, T]) bool`: its type parameter is only there to make the method generic, and is inferred, as only one type satisfies its constraint. The cost is that the interfaces can't have them, so generic code calls functions, such as `fields.FilterSeq`.
- Field tables aren't generic, and aren't code: each is constant data, its types named by nil pointers, and an accessor names its field by index.
- Operations that don't need to be methods are functions in the `die` package (`die.FeedJSON`, `die.ReleaseApplyPatch`, `die.Intent`). A method of a base is compiled for every die whether it's called or not: about 460 functions per method in core/v1, and 2% of its size for one that calls a function. A function is compiled once. The exceptions are `DieFeed` and `DieRelease`, which are generated on the dies of objects only: those are the dies most often fed and released, and few, 18 of the 232 in core/v1, so both methods add 0.4% to it; and `DieStampE`, `DieStampAtomic`, `DieObserve` and `DieObserveAt`, which are generic methods of every die, the observers' of every mutable one, and `DieObserve` of every mutable handle, as the handles' `Map` is, and so are compiled only where they are called. But for `DieObserveAt`'s, their type parameter is, as `Any`'s, only there to make them generic, `DieStampE[T struct{}](fn die.StampFunc[*M, T])`, where a `StampFunc[M, T]` is a `func(m M) error`. The function's type carries `T` so that gopls completes the name as `DieStampE(…)`: it writes the type arguments, `DieStampE[…](…)`, of a type parameter that the arguments' types don't have. And it completes a function literal for `StampFunc`, but not for `DieStampE[F ~func(m *M) error](fn F)`. The cost is that a function of another named type, or a slice of functions, has to be converted. Generic code has the functions, as an interface can't have the methods.

### Errors at the boundaries; mistakes panic

**Reads and writes can't fail, and return no error.** Content is checked where it enters a die, so a die can never hold something its reads would fail on.

**A die is liberal in what it accepts, and conservative in what it emits.** An API server can have stored a list map that repeats a key, such as a container's `env`. An earlier design refused it, so a die couldn't read, or fix, an object the cluster had. Now a die holds it unchanged, a key reads the last element with it, as the kubelet does, and a write through the key leaves one, at the first's place, as the server's apply does. The die's own writes can't repeat a key the list didn't, and an apply that would is an error, as the server refuses it. `die.AtomicListOf` reaches the elements that a key hides, by index. It's a function rather than a method, as a method returning a generic type would be compiled for every list map.

**An element's key can't be changed through its die.** The key is part of the path to the element, so a write that changed it would leave the die at a path that's another element's, or no one's. An earlier design followed such renames, at the cost of tracking which element each die, observer, intent and jig meant, and a key of several fields still passed through keys it was never meant to have, which could be another element's. Now the write panics, and `Remove`, a change, and `Set` say what a strategic merge patch has to anyway: that one element is gone and another is there. The removed element is a die of its own, so it keeps its intent, and setting it as it was changes nothing. Only the keys in the path are locked, so an element found by its index has none.

Most such writes don't compile: `At` returns a type that embeds the element's mutable die, and whose key accessors only read. A write of the whole element has the key in its value, so it can only panic. The cost is a second mutable type for an element: a function of any container takes a `*ContainerDieMut`, which `DieMut` returns of an element, rather than making every such function generic. The die is embedded by an unexported name, so that an editor doesn't offer it as a field.

A rejected design had writes return an error, which errcheck made every caller check, so `errors.Join` and `NoError` wrapped nearly every stamp and fixture. Almost none of those failures depended on data the die hadn't already checked: an index past the end, a key a write would duplicate, a value a transform can't represent. Those are mistakes in the code, so they panic with a `*die.Error`, as a slice index does.

**Errors stay where dies meet the world:** feeds and decodes (but not `die.Feed` and `DieFeed`, whose Go value is already of the die's type, so what they can't write is a mistake), releases, clients, JSONPath, a jig's `Hold` and `Clamp`, molds, and validation hooks.

**Unstructured content has no schema to check it,** so code that writes to content of unknown shape checks a node's `Writable()` first, as reflect's callers check a `Kind`.

**Two naming conventions:**
- **`Must` forms** are for operations that usually take data from outside. The plain name returns the error, and the `Must` form panics, as `regexp.MustCompile` does: `ReleaseJSON` and `MustReleaseJSON`, `Find` and `MustFind`, `Hold` and `MustHold`.
- **`E` forms** are for operations whose failure is usually a mistake in the code. The plain name panics, and the `E` form returns the error: `DieStamp` and `DieStampE` (work that can fail, such as a client read), `client.For` and `ForE`.

**`DieStampAtomic`** groups writes as one change for observers, and rolls the whole stamp back if a function returns an error or panics.

## Generation

### Dies hold the upstream types

The die for `Deployment` stores and releases `appsv1.Deployment`, so values cross into client-go and other libraries without conversion, and upstream methods (`ResourceList.Cpu()`) come with them. Struct tags can't be added to upstream types, so markers are registered by each package (`codegen.Annotate`) instead.

### From the same source as `k8s.io/api`

diegen reads upstream source and its markers with `go/packages`, type checking from source, which also makes upstream docs available.

**There's no central configuration.** Each die package drives its own generation from its `doc.go`:
1. **Phase 1:** `+die:types:package=…` aliases the upstream types, constants, functions and variables, so one import is enough. It also normalizes upstream's markers (plain, `k8s:` and `kubebuilder:` forms, often stated twice) into canonical `+die:` markers.
2. **Phase 2:** every type marked `+die` gets a die, whether it's an alias or declared locally.

**Upstream metadata is extended without editing upstream.** A `type _ = corev1.VolumeSource` declaration with markers adds unions upstream only documents, renames accessors, or changes list types. A die package's metadata is read from that package, wherever the type is used.

**Third-party types may be cloned or depended on.** `mode=clone` copies a package's data types, docs and markers, and drops its dependencies: Knative serving's 191 non-standard packages become none. A type with custom JSON methods stops generation. Its encoding is the user's to declare, because a clone can't reproduce it.

### Drift and errors are caught at generation or test time

- **New upstream fields fail a test:** every die package's generated test compares the fields each die manages with the fields its type has now. A bump that adds fields fails that test, naming them.
- **Bad metadata fails generation:** a marker that names a missing field, a missing die package, an accessor collision, or an invalid default.
- **Errors outside metadata don't block generation:** a type error in hand-written code that refers to dies not generated yet is tolerated, because regenerating is what fixes it.

### Generated names say they are generated

A die package's upstream aliases and generated names are in one scope, so every generated name has `Die` in it, after the API type's name: `PodDie`, `PodDieBlank`, `PullPolicyDieValue`, `ContainerDieListMap`. The exceptions are the names that every API package has, such as `AddToScheme`, and a test of diegen holds every generated name to it.

`Die` follows the type, rather than ending the name, so that what comes after it is only ever diegen's. As a suffix, `ExtraValueDie` could be the value handle of a type `Extra`, or the die of a type `ExtraValue`. The handles in the `die` package, such as `die.StringValue`, don't repeat it, as the package's name says it.

### Generated code behaves like the user's own

- **No per-type work at init:** each field table is a static variable, which the linker lays out, and is built and checked against its type on first use.
- **One `dieAnnotated` variable per package:** every table depends on it, so annotations are registered before any schema is built, whatever order Go initializes variables in.
- **The user's header:** generated files start with the user's header, then the standard `Code generated … DO NOT EDIT.` line.
- **Lint-clean output:** generated code passes golangci-lint's default linters, which users may run over generated files too. An alias of a deprecated upstream declaration is deprecated too, with upstream's notice, and carries only the `nolint` directives it needs. Upstream's own lint directives aren't copied into die docs.
- **Deepcopy generators skip dies:** a die copies itself, so dies are marked for controller-gen and deepcopy-gen to skip.

## Views of other shapes

**Jigs** present a source die as a die of another type, through bindings declared between locations, by navigating blanks. Transforms must be lossless:
- **get-put** is checked over samples by `jigs.CheckTransform`.
- **put-get** is checked on every write, which panics rather than store a value the jig would read back differently.

A jig records no intent of its own, because its writes go to its sources. Its intent, equality and diffs are derived from theirs.

**Conversion between versions is a jig.** One set of bindings converts both ways, and what a conversion drops is stashed in an annotation and restored on the way back. Converting back is the only way to find what a transform loses, so the converter does exactly that.

**Unstructured dies** behave as typed dies do: immutable or mutable, with intent, patches and validation. A **mold**, built from the server's OpenAPI schema, gives one the server's list maps, atomic types and `null` handling. Without a mold it guesses, as any schema-less client must: a list is atomic, as the server's is unless its schema says otherwise. So a node that `Find` returns is at its mold's keys, or its index, not at whatever fields it was found by, which a write may change.

**JSONPath resolves to live locations, not copies of values,** so writes through matches are intent and patches carry them. The grammar is kubectl's: client-go's parser, copied unchanged so the core doesn't depend on client-go. The resolver is the dies' own.

## Validation and defaulting

A die validates and defaults only its own fields. `die.ValidateCreate`, `ValidateUpdate` and `Default` walk the die through its field tables, so the dies in between need no plumbing. Errors are apimachinery's `field.ErrorList`, made by apimachinery's declarative validation, so they read as the server's.

Upstream gates some checks as alpha or beta. The server enforces alpha checks through hand-written validation that dies don't have. So a die runs every level by default, the nearest it can come to what the server refuses, and marks each error with its level. `SkipAlpha` and `SkipBeta` leave them out.

## Clients

**The core doesn't depend on client-go, controller-runtime or reconciler.io/runtime.** The client is its own module. Adapters for controller-runtime and reconciler.io/runtime live in `examples/clients`, a module of its own.

**A client returns new objects of the type it's given, and never writes to them.** A die read from the server is exactly what the server has.

**Lists are plain lists of dies**, not dies, for two reasons:
- A list is the result of a query: it's read, not patched.
- apimachinery's `meta.SetList` and `ExtractList` find items by reflecting on an `Items` field.

**Dies are JSON only.** Real clients send built-in types as protobuf unless the REST config asks for JSON, so a client of dies must set `ContentType: runtime.ContentTypeJSON`.

**Behaviour is defined by a conformance suite run against a real kube-apiserver**, of the version the dies are built from, with every API version enabled. The same suite runs against the fake, so the fake's fidelity is measured rather than assumed.

## Modules and versions

The core (`reconciler.io/dies/v2`, with diegen), the built-in API dies (`reconciler.io/dies/apis/v2`) and the client (`reconciler.io/dies/client/v2`) are released together at one version, `v2.<Kubernetes minor>.<patch>`.

- **diegen shares the core's module**, so the generator and the runtime it generates for are always the same version.
- **The version's minor is the Kubernetes minor of the generated API dies,** so a user picks dies by their cluster's version.

See [RELEASING.md](RELEASING.md).

## Measured and declined

- **Decoding in one pass:** decoding once into a generic value, deriving presence from it and converting it, was about 15% faster on a Deployment (28 µs against 33 µs). It was declined because apimachinery's converter isn't `encoding/json`: field names match case-sensitively, and an embedded struct without an `inline` tag isn't flattened. A decode that differs from `encoding/json` in edge cases isn't worth the time it saves.
- **Generated backing types (die-first schemas):** dropped. Types are declared in Go, and dies are generated from them. Schema first dies without Go types can use dieunstructureds and molds.

## Deferred

- **Decoupling the core from Kubernetes versions:** the core still depends on apimachinery at the API dies' minor.
- **Validation not yet supported:** checks that depend on the subresource being written (apimachinery's `Operation.Request`), and the gated markers with no die equivalent: `+k8s:subfield`, `+k8s:item`, `+k8s:dependentRequired` and `+k8s:ifMode`.
- **Upstream gaps:** controller-runtime's informer cache and fake client accept only apimachinery's own unstructured type, so an unstructured die can't come from the cache. Until that changes, read the cache as unstructured objects and feed them to dies, or go through reconciler.io/runtime's duck wrapper. That wrapper would cover unstructured dies too if its `IsDuck` accepted other `runtime.Unstructured` implementations.
