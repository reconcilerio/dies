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

package clienttest

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	eventsv1 "k8s.io/api/events/v1"

	"reconciler.io/dies/client/v2"
	"reconciler.io/dies/client/v2/events"
)

var _ = register("Events", func(t *testing.T, s *suite) {
	ctx := s.ctx()
	cm, err := client.For[*corev1.ConfigMap](s.Client).Create(ctx, s.configMap("web", nil, nil))
	s.noError(err)
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events.New(rctx, s.Client, "suite").Eventf(cm, nil, corev1.EventTypeNormal, "Tested", "Test", "tested %s", cm.Name)
	evs := client.For[*eventsv1.Event](s.Client)
	s.eventually("the event is recorded", func() bool {
		l, err := evs.List(ctx, client.InNamespace(s.namespace()))
		if err != nil || len(l.Items) != 1 {
			return false
		}
		e := l.Items[0]
		return e.Note == "tested web" && e.Regarding.Name == "web" && e.Regarding.Kind == "ConfigMap" && e.ReportingController == "suite"
	})
})
