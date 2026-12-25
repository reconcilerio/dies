## Task 1: Molds come from saved documents

Read the file with `os.ReadFile`. `dieunstructured.StaticSpecs` is a map of each group version's saved document, which `dieunstructured.NewMolds` makes molds of.

## Task 1: One document per group version

`return dieunstructured.NewMolds(dieunstructured.StaticSpecs{WidgetKind.GroupVersion(): doc}), nil`, after checking the read's error.

## Task 2: Molds make blanks

Molds make blanks of their kinds, in their shape.

## Task 2: Ask the molds

`return molds.Blank(WidgetKind)`.

## Task 3: Into the mold is a cast

Putting a die into its mold is casting it.

## Task 3: Cast it

`return molds.Cast(d)`.

## Task 4: The mold knows the keys

Shape `d` first, with your `Shape` of task 3: in its mold, the die knows the server merges the hosts by their names, and so its apply sends only the one that changed.

## Task 4: Shape, stamp, apply

Stamp what `Shape` returns with `m.Node().Field("spec").Field("hosts").Item("name", host).Field("weight").Set(weight)`, check its error, and `return die.ReleaseApplyPatch(update)`.
