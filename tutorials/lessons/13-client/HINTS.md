## Task 1: Clients can be typed

`client.For` makes a typed client of a client of any kind: its type parameter says what it reads and writes.

## Task 1: One type parameter

`return client.For[*diecorev1.ConfigMapDie](c)`.

## Task 2: Gets return dies

A typed client's `Get` takes a `client.ObjectKey` of the namespace and name, and returns a die.

## Task 2: Look up by key

`cm, err := cms.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name})`, then check `err` before returning `cm.Data().At("color")`.

## Task 3: Missing is its own error

Call your `Color`, of task 2. The client's error of an object that isn't there is a not found error, which `apierrors.IsNotFound(err)` tells from others. Import `apierrors "k8s.io/apimachinery/pkg/api/errors"`.

## Task 3: Absent means default

`color, err := Color(…)`. If `apierrors.IsNotFound(err)`, return the default and no error; otherwise return what `Color` did.

## Task 4: Stamp, then create

Stamp the ConfigMap blank with a namespace, a name and the color in its data, then create it with the client.

## Task 4: Create returns the server's copy

Make the three writes in the stamp, then `return cms.Create(ctx, cm)`: it returns the ConfigMap as the server has it.

## Task 5: Intent is the patch

Get the ConfigMap, then set its color in a stamp of what `Get` returned: that change is the die's intent, and `client.Intent` patches only that.

## Task 5: Patch only what you changed

`return cms.Patch(ctx, client.KeyOf(update), client.Intent(update))`.

## Task 6: Read, then decide

Make a typed client with `ConfigMaps(c)`, of task 1, and read the color with `Color`, of task 2. Its error tells a palette that isn't there, as `ColorOr`, of task 3, does with `apierrors.IsNotFound`: then `CreatePalette`, of task 4.

## Task 6: Create, skip or recolor

```go
switch {
case apierrors.IsNotFound(err):
	_, err := CreatePalette(ctx, cms, namespace, name, color)
	return "created", err
case err != nil:
	return "", err
case current == color:
	return "unchanged", nil
}
```

Otherwise `Recolor` it, of task 5, and return `"recolored"`.
