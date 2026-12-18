## Task 1

Read the file with `os.ReadFile`. `dieunstructured.StaticSpecs` is a map of each group version's saved document, which `dieunstructured.NewMolds` makes molds of.

## Task 1

`return dieunstructured.NewMolds(dieunstructured.StaticSpecs{WidgetKind.GroupVersion(): doc}), nil`, after checking the read's error.

## Task 2

Molds make blanks of their kinds, in their shape.

## Task 2

`return molds.Blank(WidgetKind)`.

## Task 3

Putting a die into its mold is casting it.

## Task 3

`return molds.Cast(d)`.

## Task 4

Shape `d` first, with your `Shape` of task 3: in its mold, the die knows the server keeps the hosts as one atomic list, and so its apply sends them all.

## Task 4

Stamp what `Shape` returns with `m.Node().Field("spec").Field("hosts").Item("name", host).Field("weight").Set(weight)`, check its error, and `return die.ReleaseApplyPatch(update)`.
