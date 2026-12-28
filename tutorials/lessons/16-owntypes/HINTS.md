## Task 1: Every type needs a marker

Markers are comments, just above a type. An object's marker names its API version and kind; each of the other types needs a marker too, or `Recipe`'s die can't reach into it.

## Task 1: Object markers name the kind

`// +die:object:apiVersion=kitchen.example.dev/v1,kind=Recipe` above `Recipe`, and `// +die` above `RecipeSpec`, `Ingredient` and `RecipeStatus`.

## Task 2: List maps are marked on the field

A list map is two markers, on the field, not the type: one says it's a map, and one names its key.

## Task 2: Map, then key

Above `Ingredients`: `// +listType=map` and `// +listMapKey=name`.

## Task 3: Subresources are marked too

The status subresource is kubebuilder's marker, above `Recipe`, beside its die marker.

## Task 3: kubebuilder's status marker

`// +kubebuilder:subresource:status`

## Task 4: Your blank is like any other

`Pancakes` stamps `RecipeDieBlank`, as any blank: `RecipeDieBlank.DieStamp(func(m *RecipeDieMut) { … })`. Name it `pancakes`.

## Task 4: Servings, then ingredients

Set the servings with `m.Spec().Servings()`, and each ingredient's amount through `m.Spec().Ingredients().At(name)`: `flour` first, then `egg`.

## Task 5: One die, two releases

Start from `Pancakes()`, of task 4, and stamp it with the rating, `m.Status().Rating().Set(rating)`. Then release the two requests from the same die, each with a scope, as in lesson 11.

## Task 5: Main and status, scoped

`recipe, err = die.ReleaseApplyPatch(d, die.MainResource())` and `status, err = die.ReleaseMergePatch(d, die.Subresource("status"))`. Import `reconciler.io/dies/v2/die`.
