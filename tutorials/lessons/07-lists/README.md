# 7. Atomic lists

Not every list is sorted into bins. The server takes some back only as a whole, and you learn to work with them that way.

**What you'll learn**

- lists without keys, which the server replaces whole
- setting, appending to and removing from them
- writing to an element by its index

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

## Lists the server replaces whole

Not every list has keys. A container's `args` are a list of strings, in order, and a role's `rules` are a list of rules that nothing tells apart. The server treats such a list as one value, an **atomic** list: a change to any element sends the whole list.

A die's atomic list is a `fields.List`. Its elements are found by index:

| Read                     | Write (mutable dies only)                        |
| ------------------------ | ------------------------------------------------ |
| `At(i)`: the element at i | write through `At(i)`                           |
| `Len()`, `All()`, `Get()`, `Has()` | `SetValue(values...)`, `Set(dies...)`: the whole list |
|                          | `AppendValue(values...)`, `Append(dies...)`      |
|                          | `Remove(i)`, `Clear()`, `Empty()`                |

## Values and dies

An element whose type has a die, such as a `PolicyRule`, is read as a die: `role.Rules().At(0)` is a `*PolicyRuleDie`. An element without one, such as a string, is read through a handle: `args.At(0).Get()`.

The writes come in pairs:

- `SetValue` and `AppendValue` take Go values: `args.SetValue("--port=8080", "--tls")`.
- `Set` and `Append` take dies, or handles, of the element's type, and copy them. They may come from any die, mutable or immutable.

```go
m.Rules().Set(readRule, writeRule)
m.Rules().At(0).Verbs().AppendValue("list")
```

**Task 1.** `WithArgs` returns a copy of a Deployment whose app container runs with args, in place of any it had.

**Task 2.** `Verbose` returns a copy whose app container's args end with `--verbose`.

## Ranging

`All()` is an iterator of each index and its element, as ranging over a slice gives:

```go
for i, rule := range role.Rules().All() {
	fmt.Println(i, rule.Verbs().Get())
}
```

A list has `Map`, `Filter` and the others that a list map has, whose functions take the index too, as the element doesn't have it.

**Task 3.** `Resources` returns the resources of each of a Role's rules, in order.

## Indexes

`At(i)` and `Remove(i)` take an index, as a slice does. Reading an index past the end reads zero values, so you can name a location before the list has it. Writing one panics, as indexing past the end of a slice does: it's a mistake in the code, and `Append` is how to add elements. Check `Len()` first where an index may be past the end. `Remove(i)` moves the elements after `i` down one, and panics for an index the list doesn't have.

**Task 4.** `GrantWatch` returns a copy of a Role whose rule at an index may also `watch`.

**Task 5.** `WithoutRule` returns a copy of a Role without its rule at an index.

**Task 6.** `WithRules` returns a copy of a Role with two rules, from dies, in place of any it had: `Set` takes dies, as above.

## Put it together

Revoking a Role's access to a resource takes it out of every rule. A rule that grants only that resource goes, and one that grants others too keeps them. Removing a rule moves the rules after it down, so going from the last rule to the first keeps the indexes of those still to come.

**Task 7.** `Revoke` returns a copy of a Role without access to a resource. Build it from your functions of the tasks above, and the writes of this lesson.

## Check it

```sh
mentor test
```

## Going further

- [Fields](../../../README.md#fields) in the README, on lists.
