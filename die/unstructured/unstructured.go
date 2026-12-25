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

// Package unstructured has dies for objects with no Go type, held as
// apimachinery's unstructured objects hold them, and nodes to traverse them.
package unstructured

import (
	"reflect"
	"slices"

	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/base"
	"reconciler.io/dies/v2/die/internal/core"
	"reconciler.io/dies/v2/die/internal/dies"
	"reconciler.io/dies/v2/die/lists"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
)

// Object is an immutable die for an object with no Go type, held as
// [unstructured.Unstructured] holds one, and [ObjectMut] is its mutable die.
// They behave as any die, with intent recorded and patches from it. They are
// objects, each a [runtime.Object] and a [metav1.Object], but have no field
// accessors: their values are read, and an ObjectMut's written, through
// nodes, from [Object.Node].
type Object base.DieBase

// DieValue marks the die as a location of its value. It does nothing.
func (*Object) DieValue(*map[string]any) {}

// DieTypes returns nil pointers of the types of the die's value and of its
// mutable die.
func (*Object) DieTypes() (value, other any) {
	return (*map[string]any)(nil), (*ObjectMut)(nil)
}

// DieStamp passes a mutable copy of the die to fn, and returns an immutable
// die of the copy, as fn left it.
func (d *Object) DieStamp(fn func(m *ObjectMut)) *Object {
	m, r := new(ObjectMut), new(Object)
	s := base.Stamp(d, m)
	fn(m)
	s.To(r)
	return r
}

// DieStampE is DieStamp for a fn that can fail, such as a client reading into
// the die: it returns the die as fn left it, with fn's error.
func (d *Object) DieStampE[T struct{}](fn die.StampFunc[*ObjectMut, T]) (*Object, error) {
	return base.StampE(d, fn)
}

// DieStampAtomic is DieStamp of several fns, with each fn's writes one change to
// observers. If a fn returns an error, it returns the die, unchanged, with the
// error.
func (d *Object) DieStampAtomic[T struct{}](fns ...die.StampFunc[*ObjectMut, T]) (*Object, error) {
	return base.StampAtomic(d, base.StampFuncs(fns)...)
}

// DieMutable returns a mutable copy of the die.
func (d *Object) DieMutable() *ObjectMut {
	m := new(ObjectMut)
	base.CopyTo(d, m)
	return m
}

// Equal reports whether two dies have the same value and intent.
func (d *Object) Equal(o *Object) bool { return base.Equal(d, o) }

// MarshalJSON encodes the current value as its presence says.
func (d *Object) MarshalJSON() ([]byte, error) { return base.Marshal(d) }

// UnmarshalJSON fails with ErrImmutable.
func (d *Object) UnmarshalJSON(data []byte) error { return base.Unmarshal(d, data) }

// DeepCopyObject returns a copy of the die.
func (d *Object) DeepCopyObject() runtime.Object { return base.DeepCopy(d) }

// ObjectMut is the mutable die of an object with no Go type: see [Object].
type ObjectMut base.DieMutBase

// DieValue marks the die as a location of its value. It does nothing.
func (*ObjectMut) DieValue(*map[string]any) {}

// DieTypes returns nil pointers of the types of the die's value and of its
// immutable die.
func (*ObjectMut) DieTypes() (value, other any) {
	return (*map[string]any)(nil), (*Object)(nil)
}

// DieStamp passes the die itself to fn, and returns it, as fn left it.
func (d *ObjectMut) DieStamp(fn func(m *ObjectMut)) *ObjectMut {
	s := base.StampMut(d)
	fn(d)
	s.Done()
	return d
}

// DieStampE is DieStamp for a fn that can fail, such as a client reading into
// the die: it returns the die as fn left it, with fn's error.
func (d *ObjectMut) DieStampE[T struct{}](fn die.StampFunc[*ObjectMut, T]) (*ObjectMut, error) {
	return base.StampMutE(d, fn)
}

// DieStampAtomic is DieStamp of several fns, with each fn's writes one change to
// observers. If a fn returns an error, or panics, the die is rolled back to what
// it was before the stamp.
func (d *ObjectMut) DieStampAtomic[T struct{}](fns ...die.StampFunc[*ObjectMut, T]) (*ObjectMut, error) {
	return base.StampMutAtomic(d, base.StampFuncs(fns)...)
}

// DieObserve observes the die: after each mutation that changes it, fn is called
// with it and the change.
func (d *ObjectMut) DieObserve[T struct{}](fn die.ObserveFunc[*ObjectMut, *Object, T]) {
	base.ObserveMut(d, fn)
}

// DieObserveAt observes the die at target, a location within it, such as a
// field's or a list map's handle: after each mutation that changes the target,
// fn is called with it and the change.
func (d *ObjectMut) DieObserveAt[L interface {
	die.Located
	DieReadOnly() LI
}, LI any](target L, fn func(l L, c die.Change[LI])) {
	base.ObserveAt(d, target, fn)
}

// DieImmutable returns an immutable copy of the die.
func (d *ObjectMut) DieImmutable() *Object {
	r := new(Object)
	base.CopyTo(d, r)
	return r
}

// DieReadOnly returns an immutable die sharing this die's state.
func (d *ObjectMut) DieReadOnly() *Object {
	r := new(Object)
	base.ShareTo(d, r)
	return r
}

// Equal reports whether two dies have the same value and intent.
func (d *ObjectMut) Equal(o *ObjectMut) bool { return base.Equal(d, o) }

// MarshalJSON encodes the current value as its presence says.
func (d *ObjectMut) MarshalJSON() ([]byte, error) { return base.Marshal(d) }

// UnmarshalJSON replaces the value, discarding the intent.
func (d *ObjectMut) UnmarshalJSON(data []byte) error { return base.Unmarshal(d, data) }

// DeepCopyObject returns a copy of the die.
func (d *ObjectMut) DeepCopyObject() runtime.Object { return base.DeepCopy(d) }

var (
	_ base.DieOf[map[string]any, *Object, *ObjectMut]    = (*Object)(nil)
	_ base.DieMutOf[map[string]any, *Object, *ObjectMut] = (*ObjectMut)(nil)
	_ base.DieObject                                     = (*Object)(nil)
	_ base.DieObject                                     = (*ObjectMut)(nil)
)

// Blank is an empty, immutable unstructured die.
var Blank = base.Blank[map[string]any, *Object, *ObjectMut]()

// BlankFor returns an immutable, empty unstructured die of a kind: a blank,
// with only its type metadata, and no mold. [Molds] makes blanks in a mold.
func BlankFor(apiVersion, kind string) *Object {
	return base.Tare(Blank.DieStamp(func(d *ObjectMut) {
		d.Node().Field("apiVersion").Set(apiVersion)
		d.Node().Field("kind").Set(kind)
	}))
}

// An unstructured die is a [runtime.Unstructured], so clients and libraries
// that handle unstructured objects, such as controller-runtime's client, take
// it directly. An immutable die's [Object.SetUnstructuredContent] panics.
var (
	_ runtime.Unstructured = (*Object)(nil)
	_ runtime.Unstructured = (*ObjectMut)(nil)
)

// NewEmptyInstance returns a mutable, empty die of the same kind.
func (d *Object) NewEmptyInstance() runtime.Unstructured { return newEmptyInstance(d) }

// NewEmptyInstance returns a mutable, empty die of the same kind.
func (d *ObjectMut) NewEmptyInstance() runtime.Unstructured { return newEmptyInstance(d) }

func newEmptyInstance(d runtime.Object) *ObjectMut {
	empty := &ObjectMut{}
	empty.GetObjectKind().SetGroupVersionKind(d.GetObjectKind().GroupVersionKind())
	// of the same kind, with the same schema, if it has one
	h, _ := dies.MustStateOf(empty)
	src, _ := dies.MustStateOf(d)
	h.Schema = src.Schema
	return empty
}

// UnstructuredContent returns a copy of the object's content. Unlike an
// unstructured.Unstructured's, changing it does not change the die.
func (d *Object) UnstructuredContent() map[string]any { return *base.Release(d) }

// UnstructuredContent returns a copy of the object's content. Unlike an
// unstructured.Unstructured's, changing it does not change the die; write
// through the die instead.
func (d *ObjectMut) UnstructuredContent() map[string]any { return *base.Release(d) }

// SetUnstructuredContent panics with ErrImmutable: the die is immutable.
func (d *Object) SetUnstructuredContent(map[string]any) {
	panic(core.Errorf("die: SetUnstructuredContent: %w", core.ErrImmutable))
}

// SetUnstructuredContent replaces the value of the die, discarding its
// intent, as decoding into it does. On a die within another, such as an
// item of a list, it sets the content as intent.
func (d *ObjectMut) SetUnstructuredContent(content map[string]any) {
	h, at := dies.MustStateOf(d)
	core.Check(setUnstructuredContent(h, at, content))
}

func setUnstructuredContent(h *core.Holder, at die.Path, content map[string]any) error {
	content = runtime.DeepCopyJSON(content)
	if len(at) > 0 || h.View != nil {
		_, err := h.Write(at, nil, core.SetOp(core.OpSet, reflect.ValueOf(content)), false)
		return err
	}
	return h.Commit(reflect.ValueOf(content), nil, nil, nil)
}

// IsList reports whether the content is a list, with items, as an
// [unstructured.Unstructured] does.
func (d *Object) IsList() bool { return isList(d) }

// IsList reports whether the content is a list, with items, as an
// [unstructured.Unstructured] does.
func (d *ObjectMut) IsList() bool { return isList(d) }

func isList(d Location) bool {
	h, at := d.unstructuredAt()
	items := (&node{h: h, at: at}).field("items")
	_, ok := items.Get().([]any)
	return ok
}

// ToList converts the die to a list, when its content is a list. The list is
// a copy, whose items are mutable dies.
func (d *Object) ToList() (*ObjectList, bool) { return toList(d) }

// ToList converts the die to a list, when its content is a list. The list is
// a copy, whose items are mutable dies.
func (d *ObjectMut) ToList() (*ObjectList, bool) { return toList(d) }

func toList(d interface {
	Location
	base.Die
	DieValue(*map[string]any)
}) (*ObjectList, bool) {
	if !isList(d) {
		return nil, false
	}
	l := &ObjectList{}
	l.SetUnstructuredContent(*base.Release(d))
	return l, true
}

// EachListItem calls fn with each item of a list, as an immutable
// unstructured die within the list. It fails if the content is not a list,
// or an item is not an object.
func (d *Object) EachListItem(fn func(runtime.Object) error) error {
	h, at := dies.MustStateOf(d)
	return eachListItem(h, at, false, fn)
}

// EachListItem calls fn with each item of a list, as a mutable unstructured
// die within the list: like an unstructured.Unstructured's items, reads and
// writes go to the list, so a change to an item changes the list. An item is
// located by its index, and a change is recorded as intent on the whole list.
// It fails if the content is not a list, or an item is not an object.
func (d *ObjectMut) EachListItem(fn func(runtime.Object) error) error {
	h, at := dies.MustStateOf(d)
	return eachListItem(h, at, false, fn)
}

// EachListItemWithAlloc calls fn with each item of a list, as a mutable
// copy: changing it does not change the list.
func (d *Object) EachListItemWithAlloc(fn func(runtime.Object) error) error {
	h, at := dies.MustStateOf(d)
	return eachListItem(h, at, true, fn)
}

// EachListItemWithAlloc calls fn with each item of a list, as a mutable
// copy: changing it does not change the list.
func (d *ObjectMut) EachListItemWithAlloc(fn func(runtime.Object) error) error {
	h, at := dies.MustStateOf(d)
	return eachListItem(h, at, true, fn)
}

func eachListItem(h *core.Holder, at die.Path, alloc bool, fn func(runtime.Object) error) error {
	v, err := h.ValueAt(core.ChildPath(at, core.FieldStep("items")))
	if err != nil {
		return err
	}
	items, ok := v.Interface().([]any)
	if !ok {
		return core.Errorf("die: the content of an unstructured die is not a list")
	}
	for i, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			return core.Errorf("die: an item of an unstructured die is not an object")
		}
		var obj runtime.Object
		switch {
		case alloc:
			o := Blank.DieMutable()
			base.Feed(o, &m)
			obj = o
		case h.Mutable:
			obj = dies.Wrap[*ObjectMut](h, itemAt(at, i))
		default:
			obj = dies.Wrap[*Object](h, itemAt(at, i))
		}
		if err := fn(obj); err != nil {
			return err
		}
	}
	return nil
}

// itemAt is the location of the item of a list at an index.
func itemAt(at die.Path, i int) die.Path {
	return core.ChildPath(core.ChildPath(at, core.FieldStep("items")), core.IndexStep(i))
}

// Node returns the node for the whole of this die's object, from which its
// fields are read: d.Node().Field("spec"). The die is the object, with its
// lifecycle, metadata and patches; nodes read its values.
func (d *Object) Node() *Node {
	h, at := dies.MustStateOf(d)
	return &Node{node{h: h, at: at}}
}

// Node returns the node for the whole of this die's object, from which its
// fields are reached: d.Node().Field("spec"). The die is the object, with its
// lifecycle, metadata and patches; nodes read and write its values.
func (d *ObjectMut) Node() *NodeMut {
	h, at := dies.MustStateOf(d)
	return &NodeMut{node{h: h, at: at}}
}

// ObjectList is a list of unstructured dies, as
// [unstructured.UnstructuredList] is a list of unstructured objects. Like
// every list die, it is a plain list: see [lists.List]. It is also a
// [runtime.Unstructured], so clients list into it, when it is registered as a
// kind's list type for those that need it. Fields of the list other than its
// type and list metadata and items are not kept.
type ObjectList struct {
	lists.List[*ObjectMut]
}

var _ runtime.Unstructured = (*ObjectList)(nil)
var _ metav1.ListInterface = (*ObjectList)(nil)

// NewList returns an unstructured list of a kind, with items.
func NewList(apiVersion, kind string, items ...*ObjectMut) *ObjectList {
	return &ObjectList{lists.NewList(apiVersion, kind, items...)}
}

// ListFrom returns a list of an unstructured list's content. Its items are
// mutable, as decoded items are.
func ListFrom(u *unstructured.UnstructuredList) (*ObjectList, error) {
	l := &ObjectList{}
	if err := l.setContent(u.UnstructuredContent()); err != nil {
		return nil, err
	}
	return l, nil
}

// MustListFrom is [ListFrom], panicking rather than returning an error.
func MustListFrom(u *unstructured.UnstructuredList) *ObjectList { return core.Must(ListFrom(u)) }

// UnstructuredList returns the list as an unstructured list.
func (l *ObjectList) UnstructuredList() *unstructured.UnstructuredList {
	u := &unstructured.UnstructuredList{}
	u.SetUnstructuredContent(l.UnstructuredContent())
	return u
}

// DeepCopy returns a copy of the list, with its items copied.
func (l *ObjectList) DeepCopy() *ObjectList {
	return &ObjectList{l.DieCopy()}
}

func (l *ObjectList) DeepCopyObject() runtime.Object { return l.DeepCopy() }

// NewEmptyInstance returns an empty list of the same kind.
func (l *ObjectList) NewEmptyInstance() runtime.Unstructured {
	return &ObjectList{lists.List[*ObjectMut]{TypeMeta: l.TypeMeta}}
}

// UnstructuredContent returns the list's content, items included.
func (l *ObjectList) UnstructuredContent() map[string]any {
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&struct {
		metav1.TypeMeta `json:",inline"`
		metav1.ListMeta `json:"metadata,omitempty"`
	}{l.TypeMeta, l.ListMeta})
	if err != nil {
		panic(core.Wrap(err))
	}
	items := make([]any, len(l.Items))
	for i, item := range l.Items {
		items[i] = item.UnstructuredContent()
	}
	content["items"] = items
	return content
}

// SetUnstructuredContent replaces the list with content, as decoding into it
// does. Its items are mutable, as decoded items are.
func (l *ObjectList) SetUnstructuredContent(content map[string]any) {
	core.Check(l.setContent(content))
}

func (l *ObjectList) setContent(content map[string]any) error {
	var meta struct {
		metav1.TypeMeta `json:",inline"`
		metav1.ListMeta `json:"metadata,omitempty"`
	}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(content, &meta); err != nil {
		return core.Errorf("die: the content of an unstructured list: %w", err)
	}
	l.TypeMeta, l.ListMeta = meta.TypeMeta, meta.ListMeta
	raw, _ := content["items"].([]any)
	l.Items = make([]*ObjectMut, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			obj := Blank.DieMutable()
			base.Feed(obj, new(runtime.DeepCopyJSON(m)))
			l.Items = append(l.Items, obj)
		}
	}
	return nil
}

// IsList is true: a list of dies is a list.
func (l *ObjectList) IsList() bool { return true }

// EachListItem calls fn with each item.
func (l *ObjectList) EachListItem(fn func(runtime.Object) error) error {
	for _, item := range l.Items {
		if err := fn(item); err != nil {
			return err
		}
	}
	return nil
}

// EachListItemWithAlloc calls fn with a copy of each item.
func (l *ObjectList) EachListItemWithAlloc(fn func(runtime.Object) error) error {
	for _, item := range l.Items {
		if err := fn(item.DeepCopyObject()); err != nil {
			return err
		}
	}
	return nil
}

// node is a location within an unstructured die, with the methods [Node] and
// [NodeMut] both have, which read.
type node struct {
	h  *core.Holder
	at die.Path
}

// Node is a location within an immutable unstructured die, which reads it:
// an object, a list, or a value. Like a child die, it is attached to its
// root, and reads never create anything.
type Node struct {
	node
}

// NodeMut is a location within a mutable unstructured die, which also
// writes it. The first write creates what its path needs.
type NodeMut struct {
	node
}

// Field returns the node for a field of this object.
func (n *NodeMut) Field(name string) *NodeMut { return &NodeMut{n.field(name)} }

// Item returns the node for the element of this list with key fields: see
// [Node.Item].
func (n *NodeMut) Item(keysAndValues ...any) *NodeMut { return &NodeMut{n.item(keysAndValues)} }

// Index returns the node for the element of this list at an index: see
// [Node.Index].
func (n *NodeMut) Index(i int) *NodeMut { return &NodeMut{n.index(i)} }

// Find returns the nodes that a JSONPath expression matches: see
// [Node.Find].
func (n *NodeMut) Find(expr string) ([]*NodeMut, error) {
	found, err := n.find(expr)
	if err != nil {
		return nil, err
	}
	nodes := make([]*NodeMut, len(found))
	for i, f := range found {
		nodes[i] = &NodeMut{f}
	}
	return nodes, nil
}

// MustFind is [NodeMut.Find], panicking rather than returning an error.
func (n *NodeMut) MustFind(expr string) []*NodeMut { return core.Must(n.Find(expr)) }

// Field returns the node for a field of this object.
func (n *Node) Field(name string) *Node { return &Node{n.field(name)} }

func (n *node) field(name string) node {
	return node{h: n.h, at: core.ChildPath(n.at, core.FieldStep(name))}
}

// Item returns the node for the element of this list with key fields, given
// as name and value pairs: Item("name", "app"). A list without keys of its
// own is addressed by the key fields its elements are known by. It panics if
// its arguments aren't pairs of string names and values. A key that is not
// unique is ambiguous, so reading or writing through it panics, as an
// unstructured die has no schema to tell that the list is one of keys;
// [Node.Find] with a filter finds every element with a key.
//
// If the die's mold says the list is a list map, an element it has is found by
// the list's keys, whichever fields are given, and one it doesn't have can only
// be written if its keys are.
//
// A write through the node can't change the fields it's found by, which panics:
// [Node.Index] and [Node.Find] without a mold find an element by its index.
func (n *Node) Item(keysAndValues ...any) *Node { return &Node{n.item(keysAndValues)} }

func (n *node) item(keysAndValues []any) node {
	if len(keysAndValues) == 0 || len(keysAndValues)%2 != 0 {
		panic(core.Errorf("die: Item takes key names and values, in pairs"))
	}
	var keys []string
	var vals []any
	for i := 0; i < len(keysAndValues); i += 2 {
		k, ok := keysAndValues[i].(string)
		if !ok {
			panic(core.Errorf("die: Item key %v is not a string", keysAndValues[i]))
		}
		keys = append(keys, k)
		vals = append(vals, core.Must(core.ToUnstructured(reflect.ValueOf(keysAndValues[i+1]))))
	}
	return node{h: n.h, at: core.ChildPath(n.at, n.h.ItemStep(n.at, keys, vals))}
}

// Index returns the node for the element of this list at an index. Unlike
// [Node.Item], it is for lists whose elements have no keys: the element is
// found by its position in the list as it is, and a write through it sets the
// whole list. Clearing the element removes it from the list. Reading an
// element past the end of the list reads as absent, and writing one panics;
// [Node.Len] says how long the list is, and [Node.Writable] whether a write
// would panic. A negative index panics.
func (n *Node) Index(i int) *Node { return &Node{n.index(i)} }

func (n *node) index(i int) node {
	return node{h: n.h, at: core.ChildPath(n.at, core.IndexStep(i))}
}

// Find returns the nodes that a JSONPath expression matches, as the jsonpath
// package resolves them: $ is the die's root, and an expression that doesn't
// start with it starts at this node; an element of a list is found by its keys
// if the die's mold says the list is a list map, and otherwise by its index,
// whatever a filter matched it by, and a definite path finds a node whether or
// not it has a value, so that setting it creates it.
func (n *Node) Find(expr string) ([]*Node, error) {
	found, err := n.find(expr)
	if err != nil {
		return nil, err
	}
	nodes := make([]*Node, len(found))
	for i, f := range found {
		nodes[i] = &Node{f}
	}
	return nodes, nil
}

// MustFind is [Node.Find], panicking rather than returning an error.
func (n *Node) MustFind(expr string) []*Node { return core.Must(n.Find(expr)) }

func (n *node) find(expr string) ([]node, error) {
	paths, err := core.ResolveJSONPath(n.h, n.at, expr)
	if err != nil {
		return nil, err
	}
	nodes := make([]node, len(paths))
	for i, p := range paths {
		nodes[i] = node{h: n.h, at: p}
	}
	return nodes, nil
}

func (n *node) DiePath() die.Path { return n.at }

// DieRoot returns the root die this is within: see [base.Root].
func (n *node) DieRoot() die.Die { return base.RootOf(n.h) }

// DieRootType returns the type of the root value this is within.
func (n *node) DieRootType() reflect.Type { return n.h.Base.Type() }

// Get returns a copy of the value, in unstructured form, or nil.
func (n *node) Get() any {
	v := core.Must(n.h.ValueAt(n.at))
	if !v.IsValid() || (v.Kind() == reflect.Interface && v.IsNil()) {
		return nil
	}
	return v.Interface()
}

// Location is a location in an unstructured die, immutable or mutable: the
// die itself, or a node within it.
type Location interface {
	unstructuredAt() (*core.Holder, die.Path)
}

// ImmutableLocation is a location in an immutable unstructured die: an
// [Object], or a [Node].
type ImmutableLocation interface {
	Location
	immutableAt()
}

// MutableLocation is a location in a mutable unstructured die: an
// [ObjectMut], or a [NodeMut].
type MutableLocation interface {
	Location
	mutableAt()
}

func (*Object) immutableAt()  {}
func (*Node) immutableAt()    {}
func (*ObjectMut) mutableAt() {}
func (*NodeMut) mutableAt()   {}

func (d *Object) unstructuredAt() (*core.Holder, die.Path) { return dies.MustStateOf(d) }

func (d *ObjectMut) unstructuredAt() (*core.Holder, die.Path) { return dies.MustStateOf(d) }

func (n *node) unstructuredAt() (*core.Holder, die.Path) { return n.h, n.at }

// GetAs reads the value of an unstructured die or node as a T. A die is read
// as a detached copy; to keep it linked, use [JigAs].
func GetAs[T any](u Location) (T, error) {
	h, at := u.unstructuredAt()
	return core.GetAt[T](h, at, nil)
}

// MustGetAs is [GetAs], panicking rather than returning an error.
func MustGetAs[T any](u Location) T { return core.Must(GetAs[T](u)) }

// JigAs presents an immutable unstructured die or node as an immutable
// typed die, D, such as a *DeploymentDie or a *ContainerDie. Like any jig,
// it holds no state of its own: reads come from the unstructured die, so
// what D's type does not describe, such as fields newer than it, is kept.
// A mutable die or node has [JigAsMut].
func JigAs[D base.ImmutableDie](u ImmutableLocation) D { return jigAs[D](u) }

// JigAsMut presents a mutable unstructured die or node as a mutable typed
// die, M, such as a *DeploymentDieMut. Writes go to the unstructured die as
// intent, changing only the fields written.
func JigAsMut[M base.MutableDie](u MutableLocation) M { return jigAs[M](u) }

func jigAs[D base.Die](u Location) D {
	h, at := u.unstructuredAt()
	d := reflect.New(reflect.TypeFor[D]().Elem()).Interface().(D)
	t := core.ValueTypeOf(d)
	src := core.DieSource{H: h}
	held := &core.Holder{Base: reflect.Zero(t), Mutable: src.Mutable(), View: core.WholeView(src, at, t)}
	held.DerivedFrom(h, at)
	core.SetState(d, held, nil)
	return d
}

// Has reports whether the value is present.
func (n *node) Has() bool { return core.Must(n.h.Has(n.at)) }

// Lookup returns what Get and Has do together: a copy of the value, in
// unstructured form, and whether it is present, as a map lookup's comma-ok
// does. A present value can be nil, a JSON null.
func (n *node) Lookup() (any, bool) { return n.Get(), n.Has() }

// Set records the value as intent. Typed values, such as structs, are
// converted to unstructured form.
func (n *NodeMut) Set(v any) {
	_, err := n.h.Write(n.at, nil, core.SetOp(core.OpSet, reflect.ValueOf(&v).Elem()), false)
	core.Check(err)
}

// Clear records that the value is absent: null in patches, or a removed
// list element.
func (n *NodeMut) Clear() {
	_, err := n.h.Write(n.at, nil, core.SetOp(core.OpClear, reflect.Value{}), false)
	core.Check(err)
}

// EmptyObject records that the value is present and an empty object.
func (n *NodeMut) EmptyObject() {
	_, err := n.h.Write(n.at, nil, core.SetOp(core.OpEmpty, reflect.ValueOf(map[string]any{})), false)
	core.Check(err)
}

// EmptyList records that the value is present and an empty list.
func (n *NodeMut) EmptyList() {
	_, err := n.h.Write(n.at, nil, core.SetOp(core.OpEmpty, reflect.ValueOf([]any{})), false)
	core.Check(err)
}

// Writable returns the error a write at the node would panic with, or nil if
// it wouldn't, writing nothing. Writes through nodes panic, as a die's writes
// do, as a mistake in the code; code that writes where unstructured content
// it doesn't know the shape of decides checks first, as reflect's callers
// check a Kind:
//
//	n := d.Node().Field("spec").Field("args").Index(2)
//	if err := n.Writable(); err != nil {
//		return err
//	}
//	n.Set("--verbose")
//
// A write fails where its path steps into a value of another kind, such as a
// field of a string, or an element of what an earlier write made an object by
// writing its field, where an [Node.Item] key is more than one element's, and
// where an [Node.Index] is past the end of its list. A value Set can't
// convert to unstructured form still panics.
func (n *NodeMut) Writable() error { return n.h.Writable(n.at) }

// Keys returns the fields of this object, sorted.
func (n *node) Keys() []string {
	m, _ := n.Get().(map[string]any)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Len returns the length of this list, or the number of fields of this
// object.
func (n *node) Len() int {
	switch v := n.Get().(type) {
	case []any:
		return len(v)
	case map[string]any:
		return len(v)
	}
	return 0
}

// Type is the JSON type of an unstructured value. Each is held as one Go
// type, which Get returns and [GetAs] reads without conversion; [GetAs] also
// reads a value as any other type with the same JSON form, such as an object
// as a struct.
type Type uint8

const (
	// TypeAbsent is a value that is missing or null: nil.
	TypeAbsent Type = iota
	// TypeObject is held as a map[string]any.
	TypeObject
	// TypeList is held as a []any.
	TypeList
	// TypeString is held as a string.
	TypeString
	// TypeBool is held as a bool.
	TypeBool
	// TypeInt is held as an int64.
	TypeInt
	// TypeFloat is held as a float64.
	TypeFloat
)

func (t Type) String() string {
	switch t {
	case TypeObject:
		return "object"
	case TypeList:
		return "list"
	case TypeString:
		return "string"
	case TypeBool:
		return "bool"
	case TypeInt:
		return "int"
	case TypeFloat:
		return "float"
	}
	return "absent"
}

// Type returns the JSON type of this value. Unstructured objects hold
// integers as int64 and other numbers as float64, but a value that was fed in
// another Go form is classified by its kind.
func (n *node) Type() Type {
	v := n.Get()
	if v == nil {
		return TypeAbsent
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Map:
		return TypeObject
	case reflect.Slice, reflect.Array:
		return TypeList
	case reflect.String:
		return TypeString
	case reflect.Bool:
		return TypeBool
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return TypeInt
	case reflect.Float32, reflect.Float64:
		return TypeFloat
	}
	// writes convert what they set to unstructured form, so it can't be held
	panic(core.Errorf("die: %s holds %T, which is not an unstructured value", n.at, v))
}
