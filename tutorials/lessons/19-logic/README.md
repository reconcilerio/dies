# 19. Validation and defaulting logic

Some requirements can't be written as marks on a drawing. You learn to put validation and defaults in code, as methods of your dies.

**What you'll learn**

- validation and defaults that markers can't say, as methods of your dies
- errors located for you, from the root
- validating an update against the old value
- a fake server that defaults and validates by your dies

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

[`types.go`](types.go) has an order of items, already marked for dies.

## Methods of your dies

Some rules need code. A die package can add methods to its generated dies, in a file of its own beside them:

- `DieValidate(ctx, op)`, on the **immutable** die, returns a type's errors.
- `DieDefault(ctx)`, on the **mutable** die, sets its defaults.

`die.ValidateCreate` (lesson 18) and `die.Default` walk every die within the one you give them, and call each one's methods, after the markers' checks and defaults. So a rule of an order's item applies to every item of every order, with nothing in between:

```go
func (d *OrderItemDieMut) DieDefault(ctx context.Context) error {
	if d.Quantity().Get() == 0 {
		d.Quantity().Set(1)
	}
	return nil
}
```

**Task 1.** `DieDefault` defaults an item's quantity to 1.

## Errors where they are

`reconciler.io/dies/v2/die/validation` makes apimachinery's field errors at a location, a die or a handle, rather than a path you spell out: `Invalid`, `Required`, `Forbidden`, `NotSupported` and more. A die knows where it is, so the error's path is from the root, and an element of a list map is at its index, as the API server reports it:

```go
errs = append(errs, validation.Invalid(d.Quantity(), "is more than 10"))
// spec.items[1].quantity: Invalid value: 12: is more than 10
```

**Task 2.** `DieValidate` returns an error at the quantity of an item of more than 10.

## Updates

`die.ValidateUpdate(ctx, d, old)` validates a change. Each die it walks is paired with the old die at the same place: a field by name, and a list map's element by its key, wherever it moved. `die.OldOf(d, op)` returns it, as the die's own type, and false in a create, where there's none:

```go
if old, ok := die.OldOf(d, op); ok && old.Name().Get() != d.Name().Get() {
	errs = append(errs, validation.Forbidden(d.Name(), "may not change"))
}
```

`op` is a `die.Operation`, which also says whether it's a create, an update or a delete.

**Task 3.** In an update, `DieValidate` also forbids an item's quantity going down.

## A fake server that checks

The fake client of lesson 13 validates objects of kinds with dies, as `die.ValidateCreate` and `die.ValidateUpdate` do, so a test sees what a webhook would refuse. Defaulting is off unless asked, `fake.WithDefaulting(gvk)`, as a die's defaults only approximate the server's. A generated die package has a `SchemeGroupVersion`, so `SchemeGroupVersion.WithKind("Order")` is the kind of its orders.

**Task 4.** `Kitchen` returns a fake server that defaults orders, as well as validating them.

## Put it together

A waiter's app changes an order on the kitchen's server as a table asks: more of an item, or a new one. It patches only that item's quantity, and the server applies your rules: a new item without a quantity is 1, no item is more than 10, and an item already ordered can't go down. The app shows the server's refusal as it is.

**Task 5.** `Serve` sets the quantity of an item of an order on a server, and returns the order as the server has it, or the server's error. Your methods run in the server, so `Serve` needs none of them itself: test it against your `Kitchen`.

## Check it

```sh
mentor test
```

## Going further

- [Validation and defaulting](../../../README.md#validation-and-defaulting), [Updates](../../../README.md#updates) and [Field errors](../../../README.md#field-errors) in the README.
- [`examples/widget`](../../../examples/widget) validates and defaults a widget's ports.
