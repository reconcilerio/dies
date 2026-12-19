/*
Copyright 2026 the original author or authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package cel validates dies by the CEL rules of their types, kubebuilder's
// +kubebuilder:validation:XValidation, as the API server validates a custom
// resource by its CRD's x-kubernetes-validations: with apiextensions-apiserver's
// own validator, so a rule means what it means to the server, transition
// rules of oldSelf included.
//
// It is a package of its own, as the validator brings CEL and much of the
// API server with it: [die.ValidateCreate] and [die.ValidateUpdate] don't
// evaluate rules, and [ValidateCreate] and [ValidateUpdate] here are theirs
// with the rules' errors added.
//
// The schema a rule is evaluated against is built from the die's type, as
// controller-gen builds a CRD's: a struct is an object of its fields, a list
// map a list of map type with its keys, a set a list of set type, other lists
// atomic, a metav1.Time a date-time string, a Quantity or IntOrString an
// integer or string, and the bounds of a field's markers, such as
// +kubebuilder:validation:MaxLength, the schema's, from which a rule's cost
// is estimated. A type that encodes itself in a way the schema can't say is
// left untyped, as are a recursive type's recursions.
package cel

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"

	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	apiextensionscel "k8s.io/apiextensions-apiserver/pkg/apiserver/schema/cel"
	"k8s.io/apimachinery/pkg/util/validation/field"
	celconfig "k8s.io/apiserver/pkg/apis/cel"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/descriptor"
	"reconciler.io/dies/v2/die/validation"
)

// ValidateCreate is [die.ValidateCreate], with the errors of the CEL rules
// of the die's type and the types within it.
func ValidateCreate(ctx context.Context, d die.ImmutableDie) (field.ErrorList, error) {
	errs, err := die.ValidateCreate(ctx, d)
	if err != nil {
		return errs, err
	}
	rerrs, err := Rules(ctx, d, nil)
	return append(errs, rerrs...), err
}

// ValidateUpdate is [die.ValidateUpdate], with the errors of the CEL rules
// of the die's type and the types within it, transition rules, of oldSelf,
// included.
func ValidateUpdate[D die.ImmutableDie](ctx context.Context, d, old D) (field.ErrorList, error) {
	errs, err := die.ValidateUpdate(ctx, d, old)
	if err != nil {
		return errs, err
	}
	rerrs, err := Rules(ctx, d, old)
	return append(errs, rerrs...), err
}

// Rules returns the errors of the CEL rules of a die's type and the types
// within it, for an update when old isn't nil, located from the die's root.
// An unstructured die has no rules, but those of a typed die within it.
func Rules(ctx context.Context, d, old die.ImmutableDie) (field.ErrorList, error) {
	t := descriptor.ValueType(d)
	if t.Kind() != reflect.Struct {
		return nil, nil
	}
	root := descriptor.IsRoot(d) && isResource(t)
	v := validatorFor(t, root)
	if v.validator == nil {
		return nil, nil
	}
	obj, err := descriptor.Encode(d)
	if err != nil {
		return nil, err
	}
	var oldObj any
	if old != nil {
		if oldObj, err = descriptor.Encode(old); err != nil {
			return nil, err
		}
	}
	errs, _ := v.validator.Validate(ctx, validation.Path(d), v.schema, numbers(obj), numbers(oldObj), celconfig.RuntimeCELCostBudget)
	return errs, nil
}

// numbers returns an encoded value with its numbers as unstructured content
// has them, as the API server decodes them: an int64, or a float64 when it
// isn't an integer.
func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, e := range v {
			v[k] = numbers(e)
		}
	case []any:
		for i, e := range v {
			v[i] = numbers(e)
		}
	}
	return v
}

// compiled is the schema of a type and the validator of its rules, which
// is nil if it has none.
type compiled struct {
	schema    *schema.Structural
	validator *apiextensionscel.Validator
}

type compiledKey struct {
	t    reflect.Type
	root bool
}

// compiledRules are the compiled schemas and validators, by type and whether
// it's a resource's root, which they're compiled for once.
var compiledRules sync.Map

func validatorFor(t reflect.Type, root bool) *compiled {
	k := compiledKey{t, root}
	if c, ok := compiledRules.Load(k); ok {
		return c.(*compiled)
	}
	s := Schema(t, root)
	c := &compiled{schema: s, validator: apiextensionscel.NewValidator(s, root, celconfig.PerCallLimit)}
	actual, _ := compiledRules.LoadOrStore(k, c)
	return actual.(*compiled)
}
