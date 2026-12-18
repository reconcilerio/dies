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

package dynamic

import (
	"context"

	"github.com/go-logr/logr"
	"k8s.io/client-go/rest"
)

// WarningLogger logs the warnings of the server's responses, such as of a
// deprecated API or a field it doesn't know, by the logger of each
// request's context, logr.FromContextOrDiscard, and passes them on to the
// handler it wraps, if any. [NewForConfig] sets it as its config's warning
// handler; a config for [New]'s dynamic client may set it:
//
//	cfg.WarningHandlerWithContext = dynamic.WarningLogger{Next: cfg.WarningHandlerWithContext}
type WarningLogger struct {
	// Next is the handler it passes warnings on to, if any.
	Next rest.WarningHandlerWithContext
}

var _ rest.WarningHandlerWithContext = WarningLogger{}

func (w WarningLogger) HandleWarningHeaderWithContext(ctx context.Context, code int, agent string, text string) {
	if code == 299 && text != "" {
		logr.FromContextOrDiscard(ctx).Info("warning from the API server", "warning", text, "agent", agent)
	}
	if w.Next != nil {
		w.Next.HandleWarningHeaderWithContext(ctx, code, agent, text)
	}
}

// legacyWarnings is a warning handler without a context as one with.
type legacyWarnings struct{ rest.WarningHandler }

func (w legacyWarnings) HandleWarningHeaderWithContext(_ context.Context, code int, agent string, text string) {
	w.HandleWarningHeader(code, agent, text)
}

// logWarnings returns a copy of a config that logs the server's warnings,
// and passes them on to the handler it had, if any.
func logWarnings(cfg *rest.Config) *rest.Config {
	cfg = rest.CopyConfig(cfg)
	next := cfg.WarningHandlerWithContext
	if next == nil && cfg.WarningHandler != nil {
		next = legacyWarnings{cfg.WarningHandler}
	}
	cfg.WarningHandlerWithContext = WarningLogger{Next: next}
	cfg.WarningHandler = nil
	return cfg
}
