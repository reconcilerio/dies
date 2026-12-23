# 8. Maps

Labels and annotations are the tags on every part that leaves the shop. You learn to read and write them, and to tell an empty tag from a missing one.

**What you'll learn**

- reading and writing maps with string keys, such as labels and annotations
- an entry that's there and empty, as opposed to one that isn't there
- a map that's present and empty, as opposed to no map

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Map handles

A map with string keys, such as an object's labels, is a `die.Map`, and a mutable die's is a `die.MapMut`. Labels and annotations are `*fields.StringMap`s:

| Read                                | Write (mutable dies only)         |
| ----------------------------------- | --------------------------------- |
| `At(key)`: an entry's value         | `Set(key, value)`: one entry      |
| `Has(key)`: whether it's there      | `Remove(key)`: one entry          |
| `Keys()`: the keys, sorted          | `Clear()`: no map at all          |
| `Len()`, `All()`, `Get()`           | `Empty()`: a map with no entries  |

```go
m.Metadata().Labels().Set("tier", "web")
m.Metadata().Annotations().Remove("deprecated")
```

Writes go entry by entry, so setting one label leaves the others as they are, and a patch from it (lesson 11) sends only that label. `Get()` returns a copy of the whole map, as a Go `map[string]string`.

**Task 1.** `Labeled` returns a copy of a Deployment with a label.

**Task 2.** `Unlabeled` returns a copy without a label.

As with fields (lesson 3), a map tells an entry that's there with an empty value, `tier: ""`, from one that isn't there at all. `At(key)` reads `""` for both, so ask `Has(key)` when the difference matters.

**Task 3.** `Tier` returns the `tier` label, and whether there is one, even an empty one.

## Ranging

`All()` is an iterator of each key and value, sorted by key:

```go
for k, v := range d.Metadata().Labels().All() {
	fmt.Println(k, v)
}
```

A map has `Map`, `Filter` and the others that a list map has, whose functions take the key and the value.

**Task 4.** `LabelKeys` returns the labels' keys, sorted.

**Task 5.** `Annotated` returns a copy with annotations added, keeping the ones it has.

## There, and empty

A map itself can be there and empty too, as a field can (lesson 3):

- `Clear()` removes it, as if it had never been set.
- `Empty()` makes it present, with nothing in it: `labels: {}`.

The difference matters when you send changes: an empty map you set is a map you own, empty.

**Task 6.** `NoPodLabels` returns a copy whose pod template has labels present, and empty.

## Put it together

Promoting a Deployment to a tier labels it with the tier, and records where it came from, so it can go back: an annotation, `previous-tier`, of the tier it had, even an empty one. A Deployment that had no tier gets no annotation. A promoted Deployment isn't a canary any longer, so it loses its `canary` label.

**Task 7.** `Promote` returns a copy of a Deployment promoted to a tier. Build it from your functions of the tasks above.

## Check it

```sh
mentor test
```

## Going further

- [Fields](../../../README.md#fields) in the README.
- Lesson 12 copies a whole map from one die to another, as only the changes.
