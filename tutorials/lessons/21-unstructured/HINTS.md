## Task 1: Blanks for any kind

`dieunstructured.BlankFor` returns a blank of a kind by its API version and kind, which stamps as any blank does: `dieunstructured.BlankFor("example.dev/v1", "Widget").DieStamp(func(m *dieunstructured.ObjectMut) { … })`.

## Task 1: Fields by name

Within it, `m.SetNamespace(namespace)` and `m.SetName(name)`, then `m.Node().Field("spec").Field("replicas").Set(replicas)`.

## Task 2: Values come back as `any`

`d.Node().Field("spec").Field("replicas")` is the node. Its `Get()` returns an `any`: a type assertion reads an `int64` from it, and `Has()` says whether it's there.

## Task 2: Assert, then check

```go
n := d.Node().Field("spec").Field("replicas")
replicas, ok := n.Get().(int64)
return replicas, ok && n.Has()
```

## Task 3: Items by key field

`Item(key, value)` is the item of a list whose key field has a value, added when it isn't there. Stamp `d`, as in task 1.

## Task 3: Field, item, field

`m.Node().Field("spec").Field("ports").Item("name", name).Field("port").Set(port)`, inside the stamp.

## Task 4: Not every node can be written

Returning an error calls for a `die.StampE`, whose function returns one: in `die.StampE(d, func(m *dieunstructured.ObjectMut) error { … })`, take the node `m.Node().Field("spec").Field("replicas")`. Its `Writable()` says whether `Set` would succeed. Import `reconciler.io/dies/v2/die`.

## Task 4: Check, then set

Within the stamp:

```go
if err := n.Writable(); err != nil {
	return err
}
n.Set(replicas)
return nil
```

Then check the stamp's error, and return its die.

## Task 5: View a node as a typed die

`dieunstructured.JigAs` reads a node through a typed die: its type parameter is the die. The template's spec is a pod spec, at `.spec.template.spec`.

## Task 5: The pod spec, at its path

`spec := dieunstructured.JigAs[*diecorev1.PodSpecDie](d.Node().Field("spec").Field("template").Field("spec"))`, then `return spec.Containers().At("app").Image().Get()`.

## Task 6: Mutable views write

Writing through a typed die needs a mutable one: `dieunstructured.JigAsMut`, of a node of a stamp of `d`.

## Task 6: Mutable view, then set

`spec := dieunstructured.JigAsMut[*diecorev1.PodSpecDieMut](m.Node().Field("spec").Field("template").Field("spec"))`, then `spec.Containers().At("app").Image().Set(image)`.

## Task 7: Skip what's done already

Return nil when `AppImage(d)`, of task 5, is the image already. Otherwise make the canary with `Widget(d.GetNamespace(), d.GetName()+"-canary", 1)`, of task 1, and finish with `WithAppImage`, of task 6.

## Task 7: Walk the list by index

Copy the ports between: `ports := d.Node().Field("spec").Field("ports")`, then `for i := range ports.Len()`, read `ports.Index(i).Field("name").Get().(string)` and `….Field("port").Get().(int64)`, and add each with `WithPort`, of task 3.
