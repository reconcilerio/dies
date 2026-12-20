# Dies of your own types

A Recipe, a type of the gauge's own, declared in `types.go` and marked for dies. The gauge generates its dies before each run, so you can add a field, mark it, and use it in `gauge.go` at once. Lesson [16](../../lessons/16-owntypes) explains the markers, and the dies diegen writes.

To make a gauge of your own types, start from this one: `mentor gauge new <name> --from owntypes`.
