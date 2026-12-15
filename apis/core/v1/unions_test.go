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
	"errors"
	"strings"
	"testing"

	corev1 "reconciler.io/dies/apis/v2/core/v1"
	"reconciler.io/dies/v2/die"
	dietesting "reconciler.io/dies/v2/die/testing"
)

// A probe's handler is a union upstream only documents: setting one clears
// the others, and exactly one must be set.
func TestProbeHandlerUnion(t *testing.T) {
	p, err := corev1.ProbeBlank.DieStamp(func(d *corev1.ProbeDieMut) error {
		return errors.Join(
			d.ProbeHandler().Exec().Command().SetValue("true"),
			d.ProbeHandler().HTTPGet().Path().Set("/healthz"),
		)
	})
	dietesting.NoError(t, err)
	got := p.DieRelease()
	if got.Exec != nil || got.HTTPGet == nil {
		t.Errorf("setting httpGet should clear exec, got %+v", got.ProbeHandler)
	}

	errs, err := die.ValidateCreate(context.Background(), corev1.ProbeBlank)
	dietesting.NoError(t, err)
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "exactly one") && !strings.Contains(errs[0].Error(), "must specify one") {
		t.Errorf("a probe without a handler: %v", errs)
	}
	errs, err = die.ValidateCreate(context.Background(), p)
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("a probe with a handler: %v", errs)
	}
}

// A container's state is at most one of its members.
func TestContainerStateUnion(t *testing.T) {
	s, err := corev1.ContainerStateBlank.DieStamp(func(d *corev1.ContainerStateDieMut) error {
		return errors.Join(
			d.Waiting().Reason().Set("ContainerCreating"),
			d.Running().StartedAt().Set(corev1.ContainerStateRunning{}.StartedAt),
		)
	})
	dietesting.NoError(t, err)
	if got := s.DieRelease(); got.Waiting != nil || got.Running == nil {
		t.Errorf("setting running should clear waiting, got %+v", got)
	}
	errs, err := die.ValidateCreate(context.Background(), corev1.ContainerStateBlank)
	dietesting.NoError(t, err)
	if len(errs) != 0 {
		t.Errorf("no state is valid: %v", errs)
	}
}

// A seccomp profile's localhost profile is set only for type Localhost.
func TestSeccompProfileUnion(t *testing.T) {
	p, err := corev1.SeccompProfileBlank.DieStamp(func(d *corev1.SeccompProfileDieMut) error {
		return d.LocalhostProfile().Set("profiles/audit.json")
	})
	dietesting.NoError(t, err)
	if got := p.DieRelease(); got.Type != corev1.SeccompProfileTypeLocalhost {
		t.Errorf("setting the localhost profile: %+v", got)
	}
	p, err = p.DieStamp(func(d *corev1.SeccompProfileDieMut) error {
		return d.Type().Set(corev1.SeccompProfileTypeRuntimeDefault)
	})
	dietesting.NoError(t, err)
	if got := p.DieRelease(); got.LocalhostProfile != nil {
		t.Errorf("RuntimeDefault keeps the localhost profile: %+v", got)
	}
	bad, err := corev1.SeccompProfileBlank.DieStamp(func(d *corev1.SeccompProfileDieMut) error {
		return d.DieFeed(&corev1.SeccompProfile{Type: corev1.SeccompProfileTypeLocalhost})
	})
	dietesting.NoError(t, err)
	errs, err := die.ValidateCreate(context.Background(), bad)
	dietesting.NoError(t, err)
	if len(errs) != 1 {
		t.Errorf("Localhost without a profile: %v", errs)
	}
}
