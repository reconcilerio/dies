## Task 1: Defaults write to themselves

`DieDefault` is a method of the mutable die, so it writes to its own fields: set the quantity when it's 0.

## Task 1: Default only the zero

`if d.Quantity().Get() == 0 { d.Quantity().Set(1) }`. The method returns an error for defaults that can fail, such as a lookup; this one can't, so it returns nil.

## Task 2: Errors point at fields

`reconciler.io/dies/v2/die/validation` makes field errors at a location, a die or a handle, so the error names the field's path.

## Task 2: Invalid, at the handle

`errs = append(errs, validation.Invalid(d.Quantity(), "is more than 10"))`, then return `errs, nil`.

## Task 3: Updates have an old

`die.OldOf(d, op)` returns the item as it was, in an update: its second result is false when there's no old item, such as in a create.

## Task 3: Compare with what was

```go
if old, ok := die.OldOf(d, op); ok && d.Quantity().Get() < old.Quantity().Get() {
	errs = append(errs, validation.Forbidden(d.Quantity(), "may not be fewer than were ordered"))
}
```

## Task 4: Fakes default when asked

`fake.New` takes options: `fake.WithDefaulting` names the kinds it defaults, by group, version and kind.

## Task 4: Name the kind

`return fake.New(schemes.Default(), fake.WithDefaulting(SchemeGroupVersion.WithKind("Order")))`: the generated `SchemeGroupVersion` is your package's.

## Task 5: The server runs your logic

`Serve` is client code, as in lesson 13: `client.For[*OrderDie](c)` is a typed client of orders. Get the order of the key, and stamp what `Get` returns.

## Task 5: Patch, and let it judge

In the stamp, `m.Spec().Items().At(item).Quantity().Set(quantity)`. Then `return orders.Patch(ctx, client.KeyOf(update), client.Intent(update))`: the server runs your `DieDefault` and `DieValidate`, and returns its error as it is.
