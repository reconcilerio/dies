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

package cel

import (
	"encoding/json"
	"reflect"

	apiextensionsv1 "k8s.io/apiextensions-api/pkg/apis/apiextensions/v1"
	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"

	"reconciler.io/dies/v2/die/descriptor"
)

// Schema returns the structural schema of a type, with the CEL rules of its
// markers, as controller-gen would make a CRD's: for a resource's root, its
// metadata is an object, of which rules see the name and generateName, as
// the API server has it.
func Schema(t reflect.Type, root bool) *schema.Structural {
	b := &builder{visiting: map[reflect.Type]bool{}}
	s := b.of(t, nil, nil)
	if root {
		if s.Properties == nil {
			s.Properties = map[string]schema.Structural{}
		}
		s.Properties["metadata"] = schema.Structural{Generic: schema.Generic{Type: "object"}}
		s.Properties["apiVersion"] = schema.Structural{Generic: schema.Generic{Type: "string"}}
		s.Properties["kind"] = schema.Structural{Generic: schema.Generic{Type: "string"}}
	}
	return s
}

// isResource reports whether a type is a resource's: one with type and
// object metadata.
func isResource(t reflect.Type) bool {
	var kind, meta bool
	for _, fd := range descriptor.Fields(t) {
		kind = kind || fd.Wire == "kind"
		meta = meta || fd.Wire == "metadata" && descriptor.Deref(fd.Typ) == reflect.TypeFor[metav1.ObjectMeta]()
	}
	return kind && meta
}

type builder struct {
	visiting map[reflect.Type]bool
}

var (
	timeType       = reflect.TypeFor[metav1.Time]()
	microTimeType  = reflect.TypeFor[metav1.MicroTime]()
	durationType   = reflect.TypeFor[metav1.Duration]()
	quantityType   = reflect.TypeFor[resource.Quantity]()
	intOrStrType   = reflect.TypeFor[intstr.IntOrString]()
	rawType        = reflect.TypeFor[runtime.RawExtension]()
	jsonType       = reflect.TypeFor[apiextensionsv1.JSON]()
	rawMessageType = reflect.TypeFor[json.RawMessage]()
)

// of returns the schema of a value of a type: of a field, whose descriptor
// is fd, or of an item, whose checks are c.
func (b *builder) of(t reflect.Type, fd *descriptor.Field, c *descriptor.Checks) *schema.Structural {
	t = descriptor.Deref(t)
	if fd != nil {
		c = fd.Checks
	}
	s := &schema.Structural{}
	switch t {
	case timeType, microTimeType:
		s.Type = "string"
		s.ValueValidation = &schema.ValueValidation{Format: "date-time"}
		return s
	case durationType:
		s.Type = "string"
		return s
	case quantityType, intOrStrType:
		s.XIntOrString = true
		return s
	case rawType, jsonType, rawMessageType:
		s.XPreserveUnknownFields = true
		return s
	}
	switch t.Kind() {
	case reflect.String:
		s.Type = "string"
	case reflect.Bool:
		s.Type = "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		s.Type = "integer"
	case reflect.Float32, reflect.Float64:
		s.Type = "number"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			s.Type = "string"
			s.ValueValidation = &schema.ValueValidation{Format: "byte"}
			break
		}
		s.Type = "array"
		var ic *descriptor.Checks
		if c != nil {
			ic = c.Each
		}
		s.Items = b.of(t.Elem(), nil, ic)
		lt := "atomic"
		switch {
		case fd != nil && len(fd.Keys) > 0:
			lt = "map"
			s.XListMapKeys = fd.Keys
		case c != nil && c.Unique:
			lt = "set"
		}
		s.XListType = &lt
		if fd != nil {
			s.Items.XValidations = append(s.Items.XValidations, rules(fd.ItemRules)...)
		}
	case reflect.Map:
		s.Type = "object"
		var ic *descriptor.Checks
		if c != nil {
			ic = c.Each
		}
		s.AdditionalProperties = &schema.StructuralOrBool{Structural: b.of(t.Elem(), nil, ic), Bool: true}
		if fd != nil {
			s.AdditionalProperties.Structural.XValidations = append(s.AdditionalProperties.Structural.XValidations, rules(fd.ItemRules)...)
		}
	case reflect.Struct:
		if descriptor.CustomJSON(t) || b.visiting[t] {
			// a value the schema can't describe, or a recursion
			s.XPreserveUnknownFields = true
			return s
		}
		b.visiting[t] = true
		defer delete(b.visiting, t)
		s.Type = "object"
		s.Properties = map[string]schema.Structural{}
		var required []string
		for _, f := range descriptor.Fields(t) {
			p := b.of(f.Typ, f, nil)
			p.XValidations = append(p.XValidations, rules(f.Rules)...)
			s.Properties[f.Wire] = *p
			if f.Required || f.RequiredNonZero {
				required = append(required, f.Wire)
			}
		}
		s.XValidations = append(rules(descriptor.Rules(t)), s.XValidations...)
		if len(required) > 0 {
			s.ValueValidation = &schema.ValueValidation{Required: required}
		}
	default:
		// an interface, unstructured
		s.XPreserveUnknownFields = true
		return s
	}
	bounds(s, c)
	return s
}

// bounds sets the bounds of checks on a schema, from which the cost of its
// rules is estimated.
func bounds(s *schema.Structural, c *descriptor.Checks) {
	if c == nil {
		return
	}
	if s.ValueValidation == nil {
		s.ValueValidation = &schema.ValueValidation{}
	}
	vv := s.ValueValidation
	count := func(n *int) *int64 {
		if n == nil {
			return nil
		}
		v := int64(*n)
		return &v
	}
	vv.MaxLength, vv.MinLength = count(c.MaxLength), count(c.MinLength)
	vv.MaxItems, vv.MinItems = count(c.MaxItems), count(c.MinItems)
	vv.MaxProperties, vv.MinProperties = count(c.MaxProperties), count(c.MinProperties)
	vv.Maximum, vv.Minimum = c.Maximum, c.Minimum
	vv.ExclusiveMaximum, vv.ExclusiveMinimum = c.ExclusiveMaximum, c.ExclusiveMinimum
	if c.Format != "" && vv.Format == "" {
		vv.Format = c.Format
	}
	for _, e := range c.Enum {
		vv.Enum = append(vv.Enum, schema.JSON{Object: e})
	}
}

// rules returns die rules as a schema's.
func rules(rs []descriptor.Rule) apiextensionsv1.ValidationRules {
	var out apiextensionsv1.ValidationRules
	for _, r := range rs {
		vr := apiextensionsv1.ValidationRule{
			Rule:              r.Rule,
			Message:           r.Message,
			MessageExpression: r.MessageExpression,
			FieldPath:         r.FieldPath,
		}
		if r.Reason != "" {
			reason := apiextensionsv1.FieldValueErrorReason(r.Reason)
			vr.Reason = &reason
		}
		if r.OptionalOldSelf {
			t := true
			vr.OptionalOldSelf = &t
		}
		out = append(out, vr)
	}
	return out
}
