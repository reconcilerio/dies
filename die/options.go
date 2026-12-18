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

package die

import (
	"context"
	"reflect"
	"slices"

	"k8s.io/apimachinery/pkg/util/validation/field"

	"reconciler.io/dies/v2/die/internal/core"
)

// ValidationOptions are the options of validation, which a context carries
// to [ValidateCreate], [ValidateUpdate] and [ValidateDelete]: see
// [WithValidationOptions].
//
// Checks of declarative validation's markers may be gated by a stability
// level, as +k8s:beta(since: "1.36")=+k8s:maxItems=16 is. The API server
// always enforces ungated checks, beta checks unless its
// DeclarativeValidationBeta gate is disabled, and alpha checks never: an
// alpha check stands beside the server's hand-written validation, which is
// enforced, and is meant to match it. A die has no hand-written validation,
// so it makes every level's checks by default, the nearest it can come to
// what the server refuses, marking the errors of beta and alpha checks, as
// the server's generated validation does: see [field.Error.IsAlpha] and
// [field.Error.IsBeta].
//
// Checks may also be gated by a validation option, usually a feature gate,
// as +k8s:ifEnabled(Feature)=… and +k8s:ifDisabled(Feature)=… are: the
// option must be enabled, or disabled, for them to run. An option that
// isn't defined runs neither, as a die can't know what a server's feature
// gates are.
type ValidationOptions struct {
	// Options are validation options by name, such as feature gates, and
	// whether each is enabled.
	Options map[string]bool
	// SkipAlpha leaves out alpha checks, which the server never enforces.
	SkipAlpha bool
	// SkipBeta leaves out beta checks, as a server with its
	// DeclarativeValidationBeta gate disabled does.
	SkipBeta bool
}

type validationOptionsKey struct{}

// WithValidationOptions returns a context carrying validation options.
func WithValidationOptions(ctx context.Context, o ValidationOptions) context.Context {
	return context.WithValue(ctx, validationOptionsKey{}, o)
}

// ValidationOptionsFrom returns the validation options a context carries.
func ValidationOptionsFrom(ctx context.Context) ValidationOptions {
	o, _ := ctx.Value(validationOptionsKey{}).(ValidationOptions)
	return o
}

// active reports whether a gate's checks run.
func active(ctx context.Context, g *core.Gate) bool {
	o := ValidationOptionsFrom(ctx)
	switch g.Level {
	case "alpha":
		return !o.SkipAlpha
	case "beta":
		return !o.SkipBeta
	}
	enabled, defined := o.Options[g.Option]
	return defined && enabled == g.Enabled
}

// gated returns the errors of the active gates of checks, each found by fn,
// which finds those of a gate's own gates, marked with their gates'
// stability levels.
func gated(ctx context.Context, c *core.Checks, fn func(c *core.Checks) field.ErrorList) field.ErrorList {
	if c == nil {
		return nil
	}
	var errs field.ErrorList
	for _, g := range c.Gates {
		if !active(ctx, g) {
			continue
		}
		ge := fn(g.Checks)
		switch g.Level {
		case "alpha":
			ge = ge.MarkAlpha()
		case "beta":
			ge = ge.MarkBeta()
		}
		errs = append(errs, ge...)
	}
	return errs
}

// presence returns the errors of a field's presence that checks have, and
// their active gates': required, present and not empty unless held by
// pointer, which only a gate's checks have, and forbidden, not set to other
// than its zero value, as declarative validation has it. Errors that repeat
// those of have aren't returned.
func presence(ctx context.Context, fp *field.Path, c *core.Checks, present bool, value reflect.Value, have field.ErrorList) field.ErrorList {
	if c == nil {
		return nil
	}
	var errs field.ErrorList
	if c.Required && (!present || empty(value)) {
		errs = append(errs, field.Required(fp, ""))
	}
	if c.Forbidden && present && !empty(value) {
		errs = append(errs, field.Forbidden(fp, ""))
	}
	errs = distinct(errs, have)
	return append(errs, gated(ctx, c, func(gc *core.Checks) field.ErrorList {
		return presence(ctx, fp, gc, present, value, slices.Concat(have, errs))
	})...)
}

// distinct returns the errors that aren't of a type and field an error of
// have has, as a gated check that repeats an ungated one, such as a
// +k8s:required beside +required, reports nothing more.
func distinct(errs, have field.ErrorList) field.ErrorList {
	var out field.ErrorList
	for _, e := range errs {
		dup := false
		for _, h := range have {
			if h.Type == e.Type && h.Field == e.Field {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, e)
		}
	}
	return out
}
