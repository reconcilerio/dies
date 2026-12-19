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

package schemes

import (
	"fmt"

	"k8s.io/apimachinery/pkg/runtime"
)

var (
	_ Scheme = (*Composite)(nil)
	_ Scheme = (*runtime.Scheme)(nil)
)

// Scheme defines common methods between [Composite] and [runtime.Scheme].
type Scheme interface {
	runtime.ObjectCreater
	runtime.ObjectTyper
}

func SchemeFor(scheme Scheme, obj runtime.Object) (*runtime.Scheme, error) {
	switch s := scheme.(type) {
	case *runtime.Scheme:
		return s, nil
	case *Composite:
		sf, _, err := s.SchemeFor(obj)
		return sf, err
	default:
		return nil, fmt.Errorf("schemes: unknown Scheme implementation: %T", s)
	}
}

func TypesScheme(scheme Scheme) *runtime.Scheme {
	switch s := scheme.(type) {
	case *runtime.Scheme:
		return s
	case *Composite:
		return s.Scheme(Types)
	default:
		panic(fmt.Errorf("schemes: unknown Scheme implementation: %T", s))
	}
}
