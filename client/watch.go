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

package client

import (
	"sync"
)

// watcher maps the events of a source to events of type O, until the source
// closes or it is stopped.
type watcher[O Object] struct {
	stop   func()
	result chan Event[O]
	once   sync.Once
	done   chan struct{}
}

func (w *watcher[O]) ResultChan() <-chan Event[O] { return w.result }

func (w *watcher[O]) Stop() {
	w.once.Do(func() {
		close(w.done)
		w.stop()
	})
}

// NewWatcher returns a watcher of the events of a source, each mapped by fn,
// until the source closes or the watcher is stopped, which calls stop.
// Implementations of the client map the events of their watches by it.
func NewWatcher[O Object, E any](src <-chan E, stop func(), fn func(E) Event[O]) Watcher[O] {
	w := &watcher[O]{stop: stop, result: make(chan Event[O]), done: make(chan struct{})}
	go func() {
		defer close(w.result)
		for {
			select {
			case <-w.done:
				return
			case e, ok := <-src:
				if !ok {
					return
				}
				select {
				case w.result <- fn(e):
				case <-w.done:
					return
				}
			}
		}
	}()
	return w
}

// mapWatcher maps the events of a watcher to events of another type.
func mapWatcher[I, O Object](src Watcher[I], fn func(Event[I]) Event[O]) Watcher[O] {
	return NewWatcher(src.ResultChan(), src.Stop, fn)
}
