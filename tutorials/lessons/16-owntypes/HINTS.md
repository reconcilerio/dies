## Task 1

Markers are comments, just above a type. An object's marker names its API version and kind; each of the other types needs a marker too, or `Recipe`'s die can't reach into it.

## Task 1

`// +die:object:apiVersion=kitchen.example.dev/v1,kind=Recipe` above `Recipe`, and `// +die` above `RecipeSpec`, `Ingredient` and `RecipeStatus`.

## Task 2

A list map is two markers, on the field, not the type: one says it's a map, and one names its key.

## Task 2

Above `Ingredients`: `// +listType=map` and `// +listMapKey=name`.

## Task 3

The status subresource is kubebuilder's marker, above `Recipe`, beside its die marker.

## Task 3

`// +kubebuilder:subresource:status`

## Task 4

`Pancakes` stamps `RecipeBlank`, as any blank: `RecipeBlank.DieStampE(func(m *RecipeDieMut) error { … })`. Name it `pancakes`.

## Task 4

Set the servings with `m.Spec().Servings()`, and each ingredient's amount through `m.Spec().Ingredients().At(name)`: `flour` first, then `egg`. Join the writes with `errors.Join`.

## Task 5

Start from `Pancakes()`, of task 4, and stamp it with the rating, `m.Status().Rating().Set(rating)`. Then release the two requests from the same die, each with a scope, as in lesson 11.

## Task 5

`recipe, err = die.ReleaseApplyPatch(d, die.MainResource())` and `status, err = die.ReleaseMergePatch(d, die.Subresource("status"))`. Import `reconciler.io/dies/v2/die`.
