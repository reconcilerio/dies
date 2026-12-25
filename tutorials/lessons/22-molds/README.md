# 22. Molds

When work comes without a drawing, a mold gives it its shape. You learn to make blanks in a mold, from the server's schema, and to cast dies into it.

**What you'll learn**

- why an unstructured die guesses how the server merges it
- molds: the server's schema, which gives an unstructured die its shape
- making blanks in their mold, and casting dies into it

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

[`testdata/example.dev-v1.json`](testdata/example.dev-v1.json) is the OpenAPI document of `example.dev/v1`, whose Widgets have `hosts`, a list map keyed by name.

## What an apply needs to know

A server-side apply (lesson 14) is merged by the kind's schema, which says how each part merges:

- a **list map** element by element, by its keys;
- an **atomic** list or struct as one value, which an apply replaces whole.

A typed die knows its type's schema, from its markers. An unstructured die (lesson 21) doesn't, so it guesses: every list is atomic, and every object merges field by field. When the server's list is a list map, an apply of a change to one element sends every element, so its manager comes to own them all. When the server's struct is atomic, an apply of a change to one field sends only that field, and the server replaces the whole struct with it, losing the others.

## Molds

A mold gives material its shape. Here, a **mold** is a kind's schema, from the OpenAPI v3 document the server publishes for its group and version, and it gives an unstructured die the shape the server merges by. `dieunstructured.Molds` reads the documents and makes blanks in their kind's mold:

```go
molds := dieunstructured.NewMolds(client.OpenAPISpecs(discovery.OpenAPIV3()))
blank, err := molds.Blank(schema.GroupVersionKind{Group: "example.dev", Version: "v1", Kind: "Widget"})
```

`NewMolds` takes a `dieunstructured.Specs`, the source of the documents: a server's discovery, or `dieunstructured.StaticSpecs`, documents at hand by group version, such as a server's saved for a test.

**Task 1.** `Load` returns the molds of a saved document of `example.dev/v1`.

**Task 2.** `Blank` returns a widget's blank, in its mold.

`molds.Cast(d)` returns a die read without its mold, such as one fed from a file, in its mold. A client decodes into a die without one, so cast what a client returns too, or stamp a blank in its mold and decode into the stamp, which keeps the mold.

**Task 3.** `Shape` returns a widget read without its mold, in its mold.

An apply from a die in its mold merges as a typed die's does: changing one element of a list map sends only that element, and the server keeps the others, and whoever owns them.

Only applies use the mold. A merge patch (lesson 11) replaces lists whole anyway.

## Put it together

A controller balances a widget's traffic between its hosts, and reweighs one of them at a time. It reads the widget from the server, without its mold, and applies the change. In the widget's mold, its apply sends the one host, by its name; without it, the apply would send every host, and the controller would take over the weights that others set.

**Task 4.** `Reweigh` returns a server-side apply of a change to one host's weight, which sends only that host, as the server merges them. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Molds](../../../README.md#molds-unstructured-dies-with-the-servers-schema) in the README, with their caveats.
- `client.MoldsOf(c)` makes molds of a dies client's discovery.
