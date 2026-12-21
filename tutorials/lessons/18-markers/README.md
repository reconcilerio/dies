# 18. Validation from markers

Every part goes through QA before it goes to a customer. You learn to validate a die against the markers on its type, as the API server would.

**What you'll learn**

- validating a die with `die.ValidateCreate`, as the API server would
- the markers that validate: ranges, required fields, formats, enums and sets
- CEL rules

<!-- cli -->

Each section introduces an idea, then gives you a task to try it in [`exercise.go`](exercise.go). The last task puts them together. `mentor test` checks your work as you go.

<!-- /cli -->
<!-- gui
Each section introduces an idea, then gives you a task to try it in the editor that follows. The last task puts them together. **Run** checks a task as you go.
-->

[`exercise.go`](exercise.go) has the types of a booking, already marked for dies, and the tasks add markers to them. <!-- cli -->`mentor test`<!-- /cli --><!-- gui **Run** --> generates the dies with your markers, then tests them.

## Validating before you send

A custom resource is validated by the API server, by the schema in its CRD, which controller-gen builds from markers on its Go types. The same markers are read by diegen, so a die can check a value before you send it, in a test or a webhook, with the server's own validators and messages:

```go
errs, err := die.ValidateCreate(ctx, booking) // a field.ErrorList
// spec.guests: Invalid value: 20: must be less than or equal to 12
```

`errs` is the value's problems, as apimachinery's `field.ErrorList`, each at its field's path. `err` is for a validation that couldn't run at all. Built-in kinds are validated by their markers too, as far as they have them.

## Markers that validate

| Marker                                          | Checks                                           |
| ----------------------------------------------- | ------------------------------------------------ |
| `+kubebuilder:validation:Minimum=…`, `Maximum=…` | a number's range                                |
| `+required`                                     | the field is present                             |
| `+k8s:format=k8s-short-name`                    | a format: also `k8s-long-name`, `k8s-label-key`… |
| `+kubebuilder:validation:Enum=a;b`              | one of the values                                |
| `+kubebuilder:validation:Pattern=…`, `MaxLength=…` | a string                                      |
| `+listType=set`                                 | a list has each item once                        |

Both kubebuilder's markers and Kubernetes' declarative validation (`+k8s:…`) are read. Some, such as `+listType`, also shape the die (lesson 16).

**Task 1.** Mark a booking to have at least 1 guest and at most 12.

**Task 2.** Mark its table required, and a short name, such as `window-2`.

**Task 3.** Mark its seating `indoor` or `outdoor`.

**Task 4.** Mark its requests a set.

## CEL rules

A rule across fields is a CEL expression, `+kubebuilder:validation:XValidation`, on a field or a type, where `self` is its value:

```go
// +kubebuilder:validation:XValidation:rule="self.minReplicas <= self.maxReplicas",message="min may not exceed max"
```

A rule that reads an optional field checks it's there first, with `has`: reading a field that isn't there is an error, `no such key`, which makes the object invalid.

```go
// +kubebuilder:validation:XValidation:rule="!has(self.paused) || !self.paused || self.replicas == 0"
```

CEL brings much of the API server with it, so its rules are checked by a package of their own, `reconciler.io/dies/client/v2/validation/cel`, whose `ValidateCreate` is `die.ValidateCreate` with the rules' errors too.

**Task 5.** Mark `BookingSpec` with a CEL rule: an outdoor table seats at most 6.

## Put it together

A restaurant's booking form checks a booking before it's sent, with the server's own rules, so a guest sees every problem at once, each at its field, rather than one at a time from the server. `field.ErrorList`'s `ToAggregate()` is one error of them all, or nil when there are none.

**Task 6.** `Book` returns a die of a booking, a Go value as a form fills it in, or an error of all its problems: your markers' and the CEL rule's.

## Check it

```sh
mentor test
```

## Going further

- [Checks from markers](../../../README.md#checks-from-markers) and [CEL rules](../../../README.md#cel-rules) in the README, with every marker.
