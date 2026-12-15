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

package v1_test

import (
	"context"
	"testing"

	flowcontrolv1 "reconciler.io/dies/apis/v2/flowcontrol/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// Writing into a member of a discriminated union sets the discriminator,
// and clears the other members.
func TestDiscriminatedUnionWrites(t *testing.T) {
	s, err := flowcontrolv1.SubjectBlank.DieStamp(func(d *flowcontrolv1.SubjectDieMut) error {
		return d.User().Name().Set("alice")
	})
	dietesting.NoError(t, err)
	if got := s.DieRelease(); got.Kind != flowcontrolv1.SubjectKindUser || got.User == nil {
		t.Errorf("setting user: %+v", got)
	}
	s, err = s.DieStamp(func(d *flowcontrolv1.SubjectDieMut) error {
		return d.Group().Name().Set("admins")
	})
	dietesting.NoError(t, err)
	if got := s.DieRelease(); got.Kind != flowcontrolv1.SubjectKindGroup || got.User != nil || got.Group == nil {
		t.Errorf("setting group: %+v", got)
	}
	if want := "set .kind = \"Group\"\nclear .user\nset .group.name = \"admins\""; die.Intent(s) != want {
		t.Errorf("intent\n%s\nwant\n%s", die.Intent(s), want)
	}

	// the discriminator's value for a member needn't be its name
	l, err := flowcontrolv1.LimitResponseBlank.DieStamp(func(d *flowcontrolv1.LimitResponseDieMut) error {
		return d.Queuing().Queues().Set(64)
	})
	dietesting.NoError(t, err)
	if got := l.DieRelease(); got.Type != flowcontrolv1.LimitResponseTypeQueue {
		t.Errorf("setting queuing: %+v", got)
	}
	// setting the discriminator clears the members of other values
	l, err = l.DieStamp(func(d *flowcontrolv1.LimitResponseDieMut) error {
		return d.Type().Set(flowcontrolv1.LimitResponseTypeReject)
	})
	dietesting.NoError(t, err)
	if got := l.DieRelease(); got.Type != flowcontrolv1.LimitResponseTypeReject || got.Queuing != nil {
		t.Errorf("setting reject: %+v", got)
	}
}

// The member the discriminator names must be set, and no other.
func TestDiscriminatedUnionValidation(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		v    flowcontrolv1.LimitResponse
		errs int
	}{
		{"queue with queuing", flowcontrolv1.LimitResponse{Type: flowcontrolv1.LimitResponseTypeQueue, Queuing: &flowcontrolv1.QueuingConfiguration{}}, 0},
		{"reject", flowcontrolv1.LimitResponse{Type: flowcontrolv1.LimitResponseTypeReject}, 0},
		{"queue without queuing", flowcontrolv1.LimitResponse{Type: flowcontrolv1.LimitResponseTypeQueue}, 1},
		{"reject with queuing", flowcontrolv1.LimitResponse{Type: flowcontrolv1.LimitResponseTypeReject, Queuing: &flowcontrolv1.QueuingConfiguration{}}, 1},
	} {
		d, err := flowcontrolv1.LimitResponseBlank.DieStamp(func(d *flowcontrolv1.LimitResponseDieMut) error {
			return d.DieFeed(&c.v)
		})
		dietesting.NoError(t, err)
		errs, err := die.ValidateCreate(ctx, d)
		dietesting.NoError(t, err)
		if len(errs) != c.errs {
			t.Errorf("%s: %v", c.name, errs)
		}
	}
}
