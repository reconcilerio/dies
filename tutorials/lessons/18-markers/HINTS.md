## Task 1: Validation lives in comments

Markers go in the field's comment, just above it. kubebuilder's validation markers include a minimum and a maximum.

## Task 1: A minimum and a maximum

`// +kubebuilder:validation:Minimum=1` and `// +kubebuilder:validation:Maximum=12` above `Guests`.

## Task 2: Required, and a format

Two markers above `Table`: one that needs the field present, and one of the format of a short name.

## Task 2: Two markers

`// +required` and `// +k8s:format=k8s-short-name`.

## Task 3: Enums are semicolon lists

An enum is a validation marker, whose values are separated by semicolons.

## Task 3: One marker, two values

`// +kubebuilder:validation:Enum=indoor;outdoor` above `Seating`.

## Task 4: Lists have types too

A list's type is a marker, as a list map's was in lesson 16.

## Task 4: A set

`// +listType=set` above `Requests`.

## Task 5: Cross-field rules go on the type

A rule of the whole spec goes on the type, `BookingSpec`, as kubebuilder's `XValidation` marker, with a CEL `rule` and a `message`. In the rule, `self` is the spec. An unset seating is neither indoor nor outdoor, so check `has(self.seating)` first.

## Task 5: Guard the unset case

```go
// +kubebuilder:validation:XValidation:rule="!has(self.seating) || self.seating != 'outdoor' || self.guests <= 6",message="an outdoor table seats at most 6"
```

## Task 6: Feed, then validate

Feed the booking in a stamp, `d, err := die.StampE(BookingBlank, func(m *BookingDieMut) error { return die.Feed(m, booking) })`, checking its error, then validate the die with `cel.ValidateCreate(ctx, d)`, which checks your markers and the CEL rule. Import `reconciler.io/dies/client/v2/validation/cel`.

## Task 6: Errors of the run before problems

`cel.ValidateCreate` returns the problems and an error of a validation that couldn't run: return that error first. Then `if err := errs.ToAggregate(); err != nil { return nil, err }`, and otherwise `return d, nil`.
