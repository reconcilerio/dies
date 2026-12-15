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

package maps

import (
	"errors"

	dieappsv1 "reconciler.io/dies/apis/v2/apps/v1"
)

// Labeled returns a copy of a Deployment with a label.
func Labeled(d *dieappsv1.DeploymentDie, key, value string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(1): set the label.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Metadata().Labels().Set(key, value)
	})
	/*tutor:end*/
}

// Unlabeled returns a copy of a Deployment without a label.
func Unlabeled(d *dieappsv1.DeploymentDie, key string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(2): remove the label.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Metadata().Labels().Remove(key)
	})
	/*tutor:end*/
}

// Tier returns a Deployment's tier label, and whether it has one.
func Tier(d *dieappsv1.DeploymentDie) (string, bool) {
	/*tutor:stub
	// TODO(3): read the "tier" label, and whether it's there.
	return "", false
	*/
	labels := d.Metadata().Labels()
	return labels.At("tier"), labels.Has("tier")
	/*tutor:end*/
}

// LabelKeys returns the keys of a Deployment's labels, sorted.
func LabelKeys(d *dieappsv1.DeploymentDie) []string {
	/*tutor:stub
	// TODO(4): return the labels' keys.
	return nil
	*/
	return d.Metadata().Labels().Keys()
	/*tutor:end*/
}

// Annotated returns a copy of a Deployment with annotations added, keeping
// those it has.
func Annotated(d *dieappsv1.DeploymentDie, annotations map[string]string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(5): set each annotation.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		var errs []error
		for k, v := range annotations {
			errs = append(errs, m.Metadata().Annotations().Set(k, v))
		}
		return errors.Join(errs...)
	})
	/*tutor:end*/
}

// NoPodLabels returns a copy of a Deployment whose pods have labels, but
// none in them: labels: {}.
func NoPodLabels(d *dieappsv1.DeploymentDie) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(6): make the pod template's labels present and empty.
	return nil, nil
	*/
	return d.DieStampE(func(m *dieappsv1.DeploymentDieMut) error {
		return m.Spec().Template().Metadata().Labels().Empty()
	})
	/*tutor:end*/
}

// Promote returns a copy of a Deployment promoted to a tier: labeled with
// it, without its canary label, and annotated previous-tier with the tier it
// had, if it had one.
func Promote(d *dieappsv1.DeploymentDie, tier string) (*dieappsv1.DeploymentDie, error) {
	/*tutor:stub
	// TODO(7): read the tier it had, then annotate it, label it, and remove
	// its canary label, with your functions above.
	return nil, nil
	*/
	var err error
	if previous, ok := Tier(d); ok {
		if d, err = Annotated(d, map[string]string{"previous-tier": previous}); err != nil {
			return nil, err
		}
	}
	if d, err = Labeled(d, "tier", tier); err != nil {
		return nil, err
	}
	return Unlabeled(d, "canary")
	/*tutor:end*/
}
