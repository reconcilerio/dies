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

package main

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	apischema "k8s.io/apimachinery/pkg/runtime/schema"
)

const diesFile = "zz_generated.dies.go"

// reserved method names that a field accessor cannot use.
var reserved = []string{"Equal", "MarshalJSON", "UnmarshalJSON", "GetObjectKind", "DeepCopyObject"}

// pkgGen generates the dies of one package.
type pkgGen struct {
	*pkgMeta
	g     *generator
	f     *file
	keys  map[string][]wfield
	specs map[*types.Named]*typeSpec
	// dies is the other die packages the generated dies refer to
	dies map[string]bool
	// checks are the interfaces the dies are checked to satisfy, by the
	// generated test
	checks []dieCheck
	// byHand is the methods the package declares by hand, and those shared
	// from them, as Type.Method: see sharedMethods
	byHand map[string]bool
	// listMaps are the list maps of the package's fields and markers: see
	// listMapNames
	listMaps map[string]*listMapNames
	// lists are the list handle types the package declares, by name
	lists map[string]*listType
	// leaves are the leaf handle types the package declares, by name
	leaves map[string]*leafType
	// maps are the map handle types the package declares, by name
	maps map[string]*mapType
	err  error
}

// dieCheck is a die's pair of interfaces to satisfy.
type dieCheck struct {
	name, check, mutCheck string
}

func (g *generator) diesFor(p *packages.Package) error {
	pg := &pkgGen{pkgMeta: g.meta[p.PkgPath], g: g, f: newFile(p.Name), keys: map[string][]wfield{}, specs: map[*types.Named]*typeSpec{}, dies: map[string]bool{}}
	out := filepath.Join(filepath.Dir(p.GoFiles[0]), diesFile)
	if len(pg.targets) == 0 {
		if err := removeFile(filepath.Dir(out), diesFile); err != nil {
			return err
		}
		return removeFile(filepath.Dir(out), acFile)
	}
	if err := pg.emit(); err != nil {
		return err
	}
	if pg.err != nil {
		return pg.err
	}
	if err := g.checkDiePackages(p, pg.dies); err != nil {
		return err
	}
	pg.f.hidden = true
	if err := pg.f.write(filepath.Dir(out), diesFile); err != nil {
		return err
	}
	if err := pg.emitTest(filepath.Dir(out)); err != nil {
		return err
	}
	return pg.removeApplyConfigurations(filepath.Dir(out))
}

// checkDiePackages fails when generated dies would refer to a die package
// that does not exist, such as the default for a Kubernetes group that has
// no dies yet, rather than leaving it to fail to compile.
func (g *generator) checkDiePackages(p *packages.Package, paths map[string]bool) error {
	var missing []string
	for path := range paths {
		if !g.dieExists(p, path) {
			missing = append(missing, path)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	slices.Sort(missing)
	return fmt.Errorf("%s refers to dies in packages that don't exist: %v; create them (a die package with +die:types), or map their upstream packages elsewhere with +die:import", p.PkgPath, missing)
}

func (g *generator) dieExists(from *packages.Package, path string) bool {
	if _, ok := g.exists[path]; !ok {
		pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedFiles, Dir: filepath.Dir(from.GoFiles[0])}, path)
		g.exists[path] = err == nil && len(pkgs) == 1 && len(pkgs[0].Errors) == 0 && len(pkgs[0].GoFiles) > 0
	}
	return g.exists[path]
}

// emitTest writes a test that each die still matches its type. It catches
// an upstream dependency that moved forward without the dies being
// regenerated, which would otherwise compile and silently miss new fields.
//
// The test is in the package's external test package, so that go test
// compiles the package once, rather than again with the test in it.
func (pg *pkgGen) emitTest(dir string) error {
	f := newFile(pg.p.Name + "_test")
	f.use("reconciler.io/dies/v2/die")
	f.use("testing")
	self := f.useAs(pg.p.PkgPath, pg.p.Name)
	f.p("func TestDiesMatchTypes(t *testing.T) {")
	f.p("\tfor _, check := range []func() error{")
	for _, tg := range pg.targets {
		if _, ok := pg.listItem(tg); ok {
			f.p("\t\tdie.CheckList[%s.%s],", self, tg.name())
			continue
		}
		f.p("\t\tdie.CheckManaged[%s.%s],", self, tg.name())
	}
	f.p("\t} {")
	f.p("\t\tif err := check(); err != nil {")
	f.p("\t\t\tt.Error(err)")
	f.p("\t\t}")
	f.p("\t}")
	f.p("}")
	var lists []string
	for _, tg := range pg.targets {
		if items, ok := pg.listItemType(tg); ok {
			path, name, _ := pg.dieOf(items)
			lists = append(lists,
				fmt.Sprintf("\t_ die.DieListOf[*%s.%sDie] = (*%s.%sDie)(nil)", f.use(path), name, self, tg.name()),
				fmt.Sprintf("\t_ die.DieListOf[*%s.%sDieMut] = (*%s.%sDieMut)(nil)", f.use(path), name, self, tg.name()))
		}
	}
	if len(pg.checks) > 0 || len(lists) > 0 {
		f.p("")
		f.p("// typed, object and list dies have the methods of their interfaces")
		f.p("var (")
		for _, c := range pg.checks {
			params := fmt.Sprintf("%s.%s, *%s.%sDie, *%s.%sDieMut", self, c.name, self, c.name, self, c.name)
			f.p("\t_ %s[%s] = (*%s.%sDie)(nil)", c.check, params, self, c.name)
			f.p("\t_ %s[%s] = (*%s.%sDieMut)(nil)", c.mutCheck, params, self, c.name)
		}
		for _, l := range lists {
			f.p("%s", l)
		}
		f.p(")")
	}
	if up, ok := pg.p.Imports[pg.upstream]; ok && pg.hasObjects() && up.Types.Scope().Lookup("AddToScheme") != nil {
		f.p("")
		f.p("func TestDiesRegisterUpstreamKinds(t *testing.T) {")
		f.p("	if err := die.CheckRegisteredCategories(%s.SchemeBuilder, %s.AddToScheme, %s.SchemeGroupVersion); err != nil {", self, f.use(pg.upstream), self)
		f.p("		t.Error(err)")
		f.p("	}")
		f.p("}")
	}
	return f.write(dir, "zz_generated.dies_test.go")
}

func marked(doc []string) bool {
	for _, m := range dieMarkers(doc) {
		if m.name == "die" || m.name == "die:object" {
			return true
		}
	}
	return false
}

func (pg *pkgGen) mapping(upstream string) (string, bool) {
	if out, ok := pg.mappings[upstream]; ok {
		return out, true
	}
	return defaultMapping(upstream)
}

// dieOf locates the die for a type: declared here, in a mapped die package,
// or with a type marked +die in its own package.
func (pg *pkgGen) dieOf(t types.Type) (pkgPath, name string, ok bool) {
	n, _, ok := structOf(t)
	if !ok {
		return "", "", false
	}
	if tg := pg.byNamed[n]; tg != nil {
		return pg.p.PkgPath, tg.name(), true
	}
	path := n.Obj().Pkg().Path()
	if out, ok := pg.mapping(path); ok && out != pg.p.PkgPath {
		return out, n.Obj().Name(), true
	}
	if marked(pg.g.typeDocs[n.Obj()]) {
		return path, n.Obj().Name(), true
	}
	return "", "", false
}

func (pg *pkgGen) hasDie(t types.Type) bool {
	_, _, ok := pg.dieOf(t)
	return ok
}

// typeExpr prints a type as seen from the die package. Types of mapped
// packages are referenced through their die package's aliases.
func (pg *pkgGen) typeExpr(t types.Type) string {
	switch t := t.(type) {
	case *types.Alias:
		return pg.typeExpr(types.Unalias(t))
	case *types.Basic:
		return t.Name()
	case *types.Pointer:
		return "*" + pg.typeExpr(t.Elem())
	case *types.Slice:
		return "[]" + pg.typeExpr(t.Elem())
	case *types.Map:
		return "map[" + pg.typeExpr(t.Key()) + "]" + pg.typeExpr(t.Elem())
	case *types.Named:
		if tg := pg.byNamed[t]; tg != nil {
			return tg.name()
		}
		obj := t.Obj()
		if obj.Pkg() == nil {
			return obj.Name()
		}
		path := obj.Pkg().Path()
		if out, ok := pg.mapping(path); ok {
			path = out
		}
		if path == pg.p.PkgPath {
			return obj.Name()
		}
		return pg.f.use(path) + "." + obj.Name()
	case *types.Interface:
		if t.Empty() {
			return "any"
		}
	}
	panic(fmt.Sprintf("diegen: unsupported type %s", t))
}

// dieMutExpr is the mutable die of a type.
func (pg *pkgGen) dieMutExpr(t types.Type) string { return mutName(pg.dieExpr(t)) }

func (pg *pkgGen) dieExpr(t types.Type) string {
	path, name, ok := pg.dieOf(t)
	if !ok {
		panic(fmt.Sprintf("diegen: %s has no die", t))
	}
	if path == pg.p.PkgPath {
		return "*" + dieTypeName(name)
	}
	pg.dies[path] = true
	return "*" + pg.f.use(path) + "." + dieTypeName(name)
}

// specOf returns the structural markers of a type: those of a target, or
// the normalized upstream markers of any other type.
func (pg *pkgGen) specOf(n *types.Named, st *types.Struct) *typeSpec {
	if tg := pg.byNamed[n]; tg != nil {
		return tg.spec
	}
	if s, ok := pg.specs[n]; ok {
		return s
	}
	// a type with a die in another package has its spec there, including
	// that package's own metadata; the runtime schema comes from the same
	// place, through that package's annotations
	// a die package that doesn't exist falls back to upstream's markers here,
	// and is reported by checkDiePackages
	var s *typeSpec
	if path, _, ok := pg.dieOf(n); ok && path != pg.p.PkgPath && pg.g.dieExists(pg.p, path) {
		m, err := pg.g.metaFor(path)
		if err != nil {
			pg.err = errors.Join(pg.err, fmt.Errorf("reading the die metadata for %s: %w", n.Obj().Name(), err))
		} else {
			s = m.byName[qualified(n)]
		}
	}
	if s == nil {
		s = pg.g.upstreamSpec(n, st)
	}
	pg.specs[n] = s
	return s
}

// wfield is a field as it appears on the wire. Fields of embedded structs
// with an empty json name are flattened into their parent, as encoding/json
// does.
type wfield struct {
	v       *types.Var
	wire    string
	jsonTag string
	spec    *fieldSpec
	doc     []string
	// accessor is the die method name.
	accessor string
	// inline is set for a struct inlined, as an embedded struct without a
	// json name, whose accessor is its die, at the location of the die of
	// the struct inlining it
	inline bool
}

// inlines returns the structs a struct inlines, embedded without a json
// name, that have dies, of their accessors: named after their types, as
// VolumeSource of a Volume, of the struct's fields, which a die of it reads
// and writes as a whole.
func (pg *pkgGen) inlines(st *types.Struct) []wfield {
	var out []wfield
	for i := range st.NumFields() {
		f := st.Field(i)
		jsonTag := reflect.StructTag(st.Tag(i)).Get("json")
		name, _, _ := strings.Cut(jsonTag, ",")
		if !f.Embedded() || name != "" || !f.Exported() {
			continue
		}
		t := deref(f.Type())
		if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "k8s.io/apimachinery/pkg/apis/meta/v1" && n.Obj().Name() == "TypeMeta" {
			continue
		}
		if !pg.hasDie(t) {
			continue
		}
		doc := append([]string{f.Name() + " is the " + f.Name() + " this inlines, whose fields are this one's, on the wire."}, docText(pg.g.fieldDocs[f])...)
		out = append(out, wfield{v: f, accessor: f.Name(), doc: doc, inline: true})
	}
	return out
}

func (pg *pkgGen) flatten(n *types.Named, st *types.Struct) []wfield {
	spec := pg.specOf(n, st)
	var out []wfield
	for i := range st.NumFields() {
		f := st.Field(i)
		jsonTag := reflect.StructTag(st.Tag(i)).Get("json")
		name, opts, _ := strings.Cut(jsonTag, ",")
		if name == "-" && opts == "" {
			continue
		}
		if f.Embedded() && name == "" {
			en, est, ok := structOf(deref(f.Type()))
			if !ok {
				panic(fmt.Sprintf("diegen: cannot flatten embedded %s", f.Type()))
			}
			// the embedded type's annotations shape this type's schema, so
			// its die package must be initialized first
			if path, _, ok := pg.dieOf(en); ok && path != pg.p.PkgPath {
				pg.f.blank(path)
			}
			out = append(out, pg.flatten(en, est)...)
			continue
		}
		if !f.Exported() {
			continue
		}
		if name == "" {
			name = f.Name()
		}
		accessor := f.Name()
		if f.Embedded() {
			// an embedded type with a json name, such as ObjectMeta at
			// "metadata", is named after its wire name
			accessor = strings.ToUpper(name[:1]) + name[1:]
		}
		if fs := spec.fields[name]; fs != nil && fs.accessor != "" {
			accessor = fs.accessor
		}
		out = append(out, wfield{v: f, wire: name, jsonTag: jsonTag, spec: spec.fields[name], doc: docText(pg.g.fieldDocs[f]), accessor: accessor})
	}
	return out
}

// directFields are a struct's own fields, as declared rather than flattened.
func (g *generator) directFields(st *types.Struct) []wfield {
	var out []wfield
	for i := range st.NumFields() {
		fv := st.Field(i)
		if !fv.Exported() && !fv.Embedded() {
			continue
		}
		jsonTag := reflect.StructTag(st.Tag(i)).Get("json")
		wf := wfield{v: fv, wire: fv.Name(), jsonTag: jsonTag}
		if name, _, _ := strings.Cut(jsonTag, ","); name != "" {
			wf.wire = name
		}
		out = append(out, wf)
	}
	return out
}

// fkind is how a die exposes a field.
type fkind int

const (
	fValue fkind = iota
	fOptional
	fChild
	fListMap
	fMap
	// fList is a list other than a list map, such as an atomic list
	fList
)

func (pg *pkgGen) kind(f wfield) fkind {
	t := types.Unalias(f.v.Type())
	// a struct with a die is a child, atomic or not: an atomic struct is
	// applied whole, which its die tag tells the runtime
	if p, ok := t.(*types.Pointer); ok {
		if pg.hasDie(p.Elem()) {
			return fChild
		}
		return fOptional
	}
	if pg.hasDie(t) {
		return fChild
	}
	if sl, ok := t.Underlying().(*types.Slice); ok && isList(t) {
		if !f.spec.atomic() && f.spec.listMap() && pg.hasDie(sl.Elem()) {
			return fListMap
		}
		// written whole, as the API server replaces it, but reached by index
		return fList
	}
	if f.spec.atomic() {
		return fValue
	}
	switch u := t.Underlying().(type) {
	case *types.Map:
		if b, ok := u.Key().Underlying().(*types.Basic); ok && b.Kind() == types.String && !pg.hasDie(u.Elem()) {
			return fMap
		}
	}
	return fValue
}

// isList reports whether a slice type is a list on the wire: not bytes,
// which are a base64 string, nor a type with JSON of its own.
func isList(t types.Type) bool {
	if n, ok := t.(*types.Named); ok && customJSON(n) {
		return false
	}
	sl := t.Underlying().(*types.Slice)
	b, ok := sl.Elem().Underlying().(*types.Basic)
	return !ok || b.Kind() != types.Byte
}

// dieTag expresses a field's structural markers as a die tag for the
// runtime.
func dieTag(owner *target, f wfield) string {
	var opts []string
	if fs := f.spec; fs != nil {
		if fs.listMap() {
			opts = append(opts, "listMap="+strings.Join(fs.listMapKey, ","))
		}
		if fs.atomic() {
			opts = append(opts, "atomic")
		}
		if fs.def != "" {
			opts = append(opts, "default="+fs.def)
		}
		if fs.union != "" && fs.oneOf {
			opts = append(opts, "oneOf="+fs.union)
		} else if fs.union != "" {
			opts = append(opts, "union="+fs.union)
		}
		if fs.union != "" && fs.discriminated != "" {
			opts = append(opts, "discriminated="+fs.discriminated)
		}
		if fs.discriminator != "" {
			opts = append(opts, "discriminator="+fs.discriminator)
		}
		if fs.rules != "" {
			opts = append(opts, "rules="+fs.rules)
		}
		if fs.itemRules != "" {
			opts = append(opts, "each.rules="+fs.itemRules)
		}
		if fs.nullable {
			opts = append(opts, "nullable")
		}
		switch fs.required {
		case "present":
			opts = append(opts, "required")
		case "nonzero":
			opts = append(opts, "required=nonzero")
		}
		opts = append(opts, fs.checks...)
	}
	if f.wire == "status" && slices.Contains(owner.spec.subresources, "status") {
		opts = append(opts, "subresource=status")
	}
	return strings.Join(opts, ";")
}

func (pg *pkgGen) emit() error {
	f := pg.f
	f.use("reconciler.io/dies/v2/die")

	// markers can't be struct tags on aliased or hand-written types, so they
	// are registered, with the package's field tables: a die package does no
	// work at init, its types are annotated before any of their schemas is
	// built, and its tables are built on first use
	var tables []string
	annotations := pg.annotations()
	defer func() {
		if pg.err == nil {
			pg.emitPackage(tables, annotations)
		}
	}()

	shared, err := pg.sharedMethods()
	if err != nil {
		return err
	}
	pg.listMaps, pg.lists, pg.leaves, pg.maps = pg.listMapNames(), map[string]*listType{}, map[string]*leafType{}, map[string]*mapType{}
	if pg.err != nil {
		return pg.err
	}
	// the names that markers give are taken before any other
	pg.nameListMaps(true)
	for _, tg := range pg.targets {
		if items, ok := pg.listItemType(tg); ok {
			if err := pg.emitList(tg, items); err != nil {
				return err
			}
			continue
		}
		name, dname := tg.name(), dieTypeName(tg.name())
		mname := mutName(dname)
		fields := append(pg.flatten(tg.named, tg.st), pg.inlines(tg.st)...)
		if err := pg.checkAccessors(tg, fields); err != nil {
			return err
		}

		kind := pg.objectKind(tg)
		f.noDeepCopy()
		if doc := docText(tg.doc); len(doc) > 0 {
			f.doc(doc)
			f.p("//")
		}
		f.p("// %s is immutable: it reads.", dname)
		f.p("// [%s], its mutable die, also writes, as DieStamp passes it.", mname)
		f.p("type %s die.DieBase", dname)
		f.p("")
		f.noDeepCopy()
		f.p("// %s is the mutable die of [%s]: see [%s].", mname, name, dname)
		f.p("type %s die.DieMutBase", mname)
		f.p("")
		pg.dieMethods(name, dname, mname, kind)
		// the generated test checks the die is a DieOf and its mutable die a
		// DieMutOf, which would compile method tables for each die here
		pg.checks = append(pg.checks, dieCheck{name: name, check: kind.check, mutCheck: kind.mutCheck})
		blank := fmt.Sprintf("die.BlankOf(new(%s), nil)", dname)
		if m, ok := findDieMarker(tg.doc, "die:object"); ok {
			if typeMeta(tg.st) {
				// a literal, so that a blank costs no field table at init
				blank = fmt.Sprintf("die.BlankOf(new(%s), %s{TypeMeta: %s.TypeMeta{APIVersion: %q, Kind: %q}})", dname, name, f.use("k8s.io/apimachinery/pkg/apis/meta/v1"), m.arg("apiVersion"), m.arg("kind"))
			} else {
				blank = fmt.Sprintf("die.TypedBlank(new(%s), %q, %q)", dname, m.arg("apiVersion"), m.arg("kind"))
			}
		}
		f.p("var %s = %s", blankName(name), blank)
		f.p("")

		// the field table is laid out statically and built on first use
		table := fieldsName(name)
		tables = append(tables, table)
		f.p("var %s = die.Table{Of: (*%s)(nil), %sFields: []die.Decl{", table, name, map[bool]string{true: "Annotated: &" + annotatedName + ", "}[len(annotations) > 0])
		for _, wf := range fields {
			f.p("\t%s,", pg.fieldDecl(wf))
		}
		f.p("}}")
		f.p("")

		for i, wf := range fields {
			pg.accessor(dname, fmt.Sprintf("&%s, %d", table, i), wf)
		}
		for i, wf := range fields {
			pg.accessorMut(mname, fmt.Sprintf("&%s, %d", table, i), wf)
		}
		for _, fn := range shared[dname] {
			pg.emitShared(dname, mname, fn)
		}
		for _, fn := range shared[mname] {
			pg.emitStamped(dname, mname, fn)
		}
	}

	if err := pg.emitRegister(); err != nil {
		return err
	}
	pg.nameListMaps(false)
	pg.emitLists()
	pg.emitMaps()
	pg.emitLeaves()

	names := slices.Sorted(func(yield func(string) bool) {
		for k := range pg.keys {
			if !yield(k) {
				return
			}
		}
	})
	for _, name := range names {
		// a name the generated dies declared last time is not a collision
		if obj := pg.p.Types.Scope().Lookup(name); obj != nil && filepath.Base(pg.p.Fset.File(obj.Pos()).Name()) != diesFile {
			return fmt.Errorf("%s: generated key %s collides with a declared name", pg.p.PkgPath, name)
		}
		f.noDeepCopy()
		f.p("// %s identifies an element of a list map.", name)
		f.p("type %s struct {", name)
		for _, kf := range pg.keys[name] {
			f.p("\t%s %s", kf.v.Name(), pg.typeExpr(kf.v.Type()))
		}
		f.p("}")
		f.p("")
	}
	return nil
}

func (pg *pkgGen) hasObjects() bool {
	for _, tg := range pg.targets {
		if _, ok := findDieMarker(tg.doc, "die:object"); ok {
			return true
		}
	}
	return false
}

// emitRegister emits the package's scheme registration: for each object and
// list with a kind, of each category, its Go type, as an upstream API
// package registers it, its immutable die and its mutable die, a list's
// being the lists of its items' immutable and mutable dies. A Go type that
// isn't a runtime.Object, as a cloned type isn't, isn't registered. A
// package with no such dies has a registration that does nothing, so group
// packages can register every version alike.
func (pg *pkgGen) emitRegister() error {
	f := pg.f
	type known struct{ kind, typ, die, dieMut string }
	type resource struct {
		kind string
		spec *typeSpec
	}
	var apiVersion string
	var kinds []known
	var resources []resource
	for _, tg := range pg.targets {
		m, ok := findDieMarker(tg.doc, "die:object")
		// an object without a kind, such as a duck type, is not a resource
		// of the API server, so is not registered
		if !ok || m.arg("kind") == "" {
			continue
		}
		av := m.arg("apiVersion")
		if apiVersion != "" && av != apiVersion {
			return fmt.Errorf("%s: object dies of more than one group version, %s and %s", pg.p.PkgPath, apiVersion, av)
		}
		apiVersion = av
		k := known{kind: m.arg("kind"), die: dieTypeName(tg.name()), dieMut: mutName(dieTypeName(tg.name()))}
		if isObject(tg.named) {
			k.typ = tg.name()
		}
		kinds = append(kinds, k)
		// an object with object metadata is a resource, served in
		// namespaces or of the cluster, with its subresources
		if _, list := pg.listItem(tg); !list && pg.objectKind(tg).object {
			resources = append(resources, resource{kind: k.kind, spec: tg.spec})
		}
	}
	for _, name := range []string{"SchemeGroupVersion", "SchemeBuilder", "AddToScheme", "addKnownTypes"} {
		if obj := pg.p.Types.Scope().Lookup(name); obj != nil && filepath.Base(pg.p.Fset.File(obj.Pos()).Name()) != diesFile {
			return fmt.Errorf("%s: generated scheme registration %s collides with a declared name", pg.p.PkgPath, name)
		}
	}
	schemes := f.use("reconciler.io/dies/v2/die/schemes")
	if len(kinds) == 0 {
		f.p("// SchemeBuilder registers this package's objects and lists, of which it")
		f.p("// has none.")
		f.p("var SchemeBuilder = %s.NewBuilder()", schemes)
		f.p("")
		f.p("// AddToScheme registers this package's mutable dies with a scheme: here,")
		f.p("// nothing.")
		f.p("var AddToScheme = SchemeBuilder.AddToScheme")
		f.p("")
		return nil
	}
	group, version, ok := strings.Cut(apiVersion, "/")
	if !ok {
		group, version = "", apiVersion
	}
	runtime := f.use("k8s.io/apimachinery/pkg/runtime")
	schema := f.use("k8s.io/apimachinery/pkg/runtime/schema")
	metav1 := f.use("k8s.io/apimachinery/pkg/apis/meta/v1")
	f.p("// SchemeGroupVersion is the group version of this package's object dies.")
	f.p("var SchemeGroupVersion = %s.GroupVersion{Group: %q, Version: %q}", schema, group, version)
	f.p("")
	f.p("// SchemeBuilder registers this package's objects and lists, of each")
	f.p("// category: their Go types, their immutable dies and their mutable dies,")
	f.p("// each as the type of its kind. Its AddToComposite registers each in its")
	f.p("// scheme of a composite scheme.")
	f.p("var SchemeBuilder = %s.NewBuilder(addKnownTypes)", schemes)
	f.p("")
	f.p("// The default composite scheme has this package's kinds, as it's imported.")
	f.p("var _ = %s.Register(SchemeBuilder)", schemes)
	f.p("")
	f.p("// AddToScheme registers this package's mutable dies, and lists of them,")
	f.p("// with a scheme, as the Go types of their kinds, in place of the upstream")
	f.p("// types, for clients to decode into. SchemeBuilder.AddToSchemeAs registers")
	f.p("// another category.")
	f.p("var AddToScheme = SchemeBuilder.AddToScheme")
	f.p("")
	f.p("func addKnownTypes(scheme *%s.Scheme, c %s.Category) error {", runtime, schemes)
	f.p("	switch c {")
	for _, c := range []struct {
		name string
		of   func(known) string
	}{
		{"Types", func(k known) string { return k.typ }},
		{"Dies", func(k known) string { return k.die }},
		{"DieMuts", func(k known) string { return k.dieMut }},
	} {
		f.p("	case %s.%s:", schemes, c.name)
		for _, k := range kinds {
			if t := c.of(k); t != "" {
				f.p("		scheme.AddKnownTypeWithName(SchemeGroupVersion.WithKind(%q), &%s{})", k.kind, t)
			}
		}
	}
	f.p("	default:")
	f.p("		return %s.CheckCategory(c)", schemes)
	f.p("	}")
	f.p("	%s.AddToGroupVersion(scheme, SchemeGroupVersion)", metav1)
	f.p("	return nil")
	f.p("}")
	f.p("")
	if len(resources) > 0 {
		f.p("// How the API server serves this package's kinds: by which names, in")
		f.p("// namespaces or of the cluster, and with which subresources, for a")
		f.p("// composite scheme to say.")
		f.p("var _ = %s.RegisterResources(SchemeGroupVersion, map[string]%s.Resource{", schemes, schemes)
		for _, r := range resources {
			// the names are stated, as the markers say or else guessed, so
			// that the registration is canonical, and needn't guess
			plural, singular := apimeta.UnsafeGuessKindToResource(apischema.GroupVersionKind{Kind: r.kind})
			p, sg := plural.Resource, singular.Resource
			if r.spec != nil && r.spec.plural != "" {
				p = r.spec.plural
			}
			if r.spec != nil && r.spec.singular != "" {
				sg = r.spec.singular
			}
			args := []string{fmt.Sprintf("Plural: %q", p), fmt.Sprintf("Singular: %q", sg)}
			if r.spec == nil || r.spec.scope != "Cluster" {
				args = append(args, "Namespaced: true")
			}
			if r.spec != nil && len(r.spec.subresources) > 0 {
				subs := make([]string, len(r.spec.subresources))
				for i, s := range r.spec.subresources {
					subs[i] = strconv.Quote(s)
				}
				args = append(args, "Subresources: []string{"+strings.Join(subs, ", ")+"}")
			}
			if r.spec != nil && r.spec.scale != nil {
				sc := r.spec.scale
				args = append(args, fmt.Sprintf("Scale: &%s.Scale{SpecReplicasPath: %q, StatusReplicasPath: %q, LabelSelectorPath: %q}", schemes, sc.specReplicasPath, sc.statusReplicasPath, sc.labelSelectorPath))
			}
			f.p("	%q: {%s},", r.kind, strings.Join(args, ", "))
		}
		f.p("})")
		f.p("")
	}
	return nil
}

// isObject reports whether a type's pointer is a runtime.Object, which a
// scheme registers: it has the DeepCopyObject and GetObjectKind methods.
func isObject(n *types.Named) bool {
	ms := types.NewMethodSet(types.NewPointer(n))
	return ms.Lookup(nil, "DeepCopyObject") != nil && ms.Lookup(nil, "GetObjectKind") != nil
}

// listItem returns the die of a list's items, for an object with list
// metadata and items that have dies.
func (pg *pkgGen) listItem(tg *target) (string, bool) {
	items, ok := pg.listItemType(tg)
	if !ok {
		return "", false
	}
	return pg.dieMutExpr(items), true
}

// listItemType returns the type of a list's items, for an object with list
// metadata and items that have dies.
func (pg *pkgGen) listItemType(tg *target) (types.Type, bool) {
	if _, ok := findDieMarker(tg.doc, "die:object"); !ok {
		return nil, false
	}
	var listMeta bool
	var items types.Type
	for _, wf := range pg.g.directFields(tg.st) {
		switch wf.wire {
		case "metadata":
			n, ok := types.Unalias(wf.v.Type()).(*types.Named)
			listMeta = ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "k8s.io/apimachinery/pkg/apis/meta/v1" && n.Obj().Name() == "ListMeta"
		case "items":
			if sl, ok := types.Unalias(wf.v.Type()).(*types.Slice); ok {
				items = sl.Elem()
			}
		}
	}
	if !listMeta || items == nil || !pg.hasDie(items) {
		return nil, false
	}
	return items, true
}

// emitList emits a list's names: aliases of the list of its item's immutable
// dies and of its mutable dies, and their constructors. A list is a plain
// list of items, as a Kubernetes list is, which libraries that reflect on a
// list's Items fill and read, and not a die of its own.
func (pg *pkgGen) emitList(tg *target, items types.Type) error {
	f := pg.f
	name := tg.name()
	m, _ := findDieMarker(tg.doc, "die:object")
	for _, v := range []struct{ alias, item, as string }{
		{dieTypeName(name), pg.dieExpr(items), "immutable dies"},
		{mutName(dieTypeName(name)), pg.dieMutExpr(items), "mutable dies"},
	} {
		ctor := newName(v.alias)
		if obj := pg.p.Types.Scope().Lookup(ctor); obj != nil && filepath.Base(pg.p.Fset.File(obj.Pos()).Name()) != diesFile {
			return fmt.Errorf("%s: generated constructor %s collides with a declared name", pg.p.PkgPath, ctor)
		}
		f.doc(docText(tg.doc))
		f.p("//")
		f.p("// %s is the %s of %s, %s.", v.alias, name, v.as, strings.TrimPrefix(v.item, "*"))
		f.p("type %s = %s.List[%s]", v.alias, f.use(diePackage+"/lists"), v.item)
		f.p("")
		f.p("// %s returns a list with items.", ctor)
		f.p("func %s(items ...%s) *%s {", ctor, v.item, v.alias)
		f.p("	l := die.NewList(%q, %q, items...)", m.arg("apiVersion"), m.arg("kind"))
		f.p("	return &l")
		f.p("}")
		f.p("")
	}
	return nil
}

// typeMeta reports whether a struct embeds metav1.TypeMeta.
func typeMeta(st *types.Struct) bool {
	for i := range st.NumFields() {
		v := st.Field(i)
		n, ok := types.Unalias(v.Type()).(*types.Named)
		if v.Embedded() && ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "k8s.io/apimachinery/pkg/apis/meta/v1" && n.Obj().Name() == "TypeMeta" {
			return true
		}
	}
	return false
}

// dieKind is whether a die has type metadata, and object metadata, and the
// interfaces of its kind it and its mutable die are checked against.
type dieKind struct {
	typed, object   bool
	check, mutCheck string
}

// objectKind returns the kind of a die: an object die implements
// runtime.Object, metav1.Object by its metadata, and DieObjectOf; a typed die
// runtime.Object and DieTypedOf; and any other die DieOf. The mutable die has
// the mutable counterparts.
func (pg *pkgGen) objectKind(tg *target) dieKind {
	if _, ok := findDieMarker(tg.doc, "die:object"); !ok {
		return dieKind{false, false, "die.DieOf", "die.DieMutOf"}
	}
	for _, wf := range pg.g.directFields(tg.st) {
		n, ok := types.Unalias(wf.v.Type()).(*types.Named)
		if wf.wire != "metadata" || !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != "k8s.io/apimachinery/pkg/apis/meta/v1" {
			continue
		}
		if n.Obj().Name() == "ObjectMeta" {
			return dieKind{true, true, "die.DieObjectOf", "die.DieObjectMutOf"}
		}
	}
	return dieKind{true, false, "die.DieTypedOf", "die.DieTypedMutOf"}
}

// dieMethods writes the methods of a die and its mutable die that name their
// types, over functions that take any die. The bases don't have them, as a
// method of a base is compiled for each die too, and can't name its types. A method the
// package declares by hand is the die's instead.
func (pg *pkgGen) dieMethods(name, dname, mname string, kind dieKind) {
	f := pg.f
	method := func(on, sig, doc string, body ...string) {
		if pg.byHand[on+"."+sig[:strings.IndexAny(sig, "[(")]] {
			return
		}
		f.p("// %s", doc)
		if len(body) == 1 {
			f.p("func (d *%s) %s { %s }", on, sig, body[0])
		} else {
			f.p("func (d *%s) %s {", on, sig)
			for _, l := range body {
				f.p("\t%s", l)
			}
			f.p("}")
		}
		f.p("")
	}
	common := func(on, unmarshal string) {
		method(on, "Equal(o *"+on+") bool", "Equal reports whether two dies have the same value and intent.",
			"return die.Equal(d, o)")
		method(on, "MarshalJSON() ([]byte, error)", "MarshalJSON encodes the current value as its presence says.",
			"return die.Marshal(d)")
		method(on, "UnmarshalJSON(data []byte) error", "UnmarshalJSON "+unmarshal,
			"return die.Unmarshal(d, data)")
		if kind.typed {
			method(on, "GetObjectKind() "+f.use("k8s.io/apimachinery/pkg/runtime/schema")+".ObjectKind", "GetObjectKind returns the die's apiVersion and kind.",
				"return die.ObjectKindOf(d)")
			method(on, "DeepCopyObject() "+f.use("k8s.io/apimachinery/pkg/runtime")+".Object", "DeepCopyObject returns a copy of the die.",
				"return die.DeepCopy(d)")
		}
		if kind.object {
			pg.objectMethods(on)
			method(on, "DieRelease() *"+name, "DieRelease returns a pointer to a copy of the die's current value.",
				fmt.Sprintf("r := new(%s)", name), "die.ReleaseTo(d, r)", "return r")
		}
		f.p("// DieValue marks the die as a location of its value. It does nothing.")
		f.p("func (*%s) DieValue(*%s) {}", on, name)
		f.p("")
	}
	method(dname, fmt.Sprintf("DieStamp(fn func(m *%s)) *%s", mname, dname), "DieStamp passes a mutable copy of the die to fn, and returns an immutable\n// die of the copy, as fn left it.",
		fmt.Sprintf("m, out := new(%s), new(%s)", mname, dname), "s := die.Stamp(d, m)", "fn(m)", "s.To(out)", "return out")
	// generic, so that they are compiled only where they are called. The type
	// parameter is only there for that: see die.StampFunc
	method(dname, fmt.Sprintf("DieStampE[T struct{}](fn die.StampFunc[*%s, T]) (*%s, error)", mname, dname), "DieStampE is DieStamp for a fn that can fail, such as a client reading into\n// the die: it returns the die as fn left it, with fn's error.",
		"return die.StampE(d, fn)")
	method(dname, fmt.Sprintf("DieStampAtomic[T struct{}](fns ...die.StampFunc[*%s, T]) (*%s, error)", mname, dname), "DieStampAtomic is DieStamp of several fns, with each fn's writes one change to\n// observers. If a fn returns an error, it returns the die, unchanged, with the\n// error.",
		"return die.StampAtomic(d, die.StampFuncs(fns)...)")
	method(dname, "DieMutable() *"+mname, "DieMutable returns a mutable copy of the die.",
		fmt.Sprintf("m := new(%s)", mname), "die.CopyTo(d, m)", "return m")
	method(dname, "DieTypes() (value, other any)", "DieTypes returns nil pointers of the types of the die's value and of its\n// mutable die.",
		fmt.Sprintf("return (*%s)(nil), (*%s)(nil)", name, mname))
	common(dname, "fails with ErrImmutable: decode into the mutable die.")
	method(mname, fmt.Sprintf("DieStamp(fn func(m *%s)) *%s", mname, mname), "DieStamp passes the die itself to fn, and returns it, as fn left it.",
		"s := die.StampMut(d)", "fn(d)", "s.Done()", "return d")
	method(mname, fmt.Sprintf("DieStampE[T struct{}](fn die.StampFunc[*%s, T]) (*%s, error)", mname, mname), "DieStampE is DieStamp for a fn that can fail, such as a client reading into\n// the die: it returns the die as fn left it, with fn's error.",
		"return die.StampMutE(d, fn)")
	method(mname, fmt.Sprintf("DieStampAtomic[T struct{}](fns ...die.StampFunc[*%s, T]) (*%s, error)", mname, mname), "DieStampAtomic is DieStamp of several fns, with each fn's writes one change to\n// observers. If a fn returns an error, or panics, the die is rolled back to what\n// it was before the stamp.",
		"return die.StampMutAtomic(d, die.StampFuncs(fns)...)")
	method(mname, fmt.Sprintf("DieObserve[T struct{}](fn die.ObserveFunc[*%s, *%s, T])", mname, dname), "DieObserve observes the die: after each mutation that changes it, fn is called\n// with it and the change.",
		"die.ObserveMut(d, fn)")
	method(mname, "DieObserveAt[L interface{ die.Located; DieReadOnly() LI }, LI any](target L, fn func(l L, c die.Change[LI]))", "DieObserveAt observes the die at target, a location within it, such as a\n// field's or a list map's handle: after each mutation that changes the target,\n// fn is called with it and the change.",
		"die.ObserveAt(d, target, fn)")
	method(mname, "DieImmutable() *"+dname, "DieImmutable returns an immutable copy of the die.",
		fmt.Sprintf("out := new(%s)", dname), "die.CopyTo(d, out)", "return out")
	method(mname, "DieReadOnly() *"+dname, "DieReadOnly returns an immutable die that shares this die's state.",
		fmt.Sprintf("out := new(%s)", dname), "die.ShareTo(d, out)", "return out")
	method(mname, "DieTypes() (value, other any)", "DieTypes returns nil pointers of the types of the die's value and of its\n// immutable die.",
		fmt.Sprintf("return (*%s)(nil), (*%s)(nil)", name, dname))
	if kind.object {
		method(mname, "DieFeed(r *"+name+")", "DieFeed replaces the die's value with a copy of what r points to, or the zero\n// value for nil, discarding the intent. It panics if the die can't hold the\n// value, such as one of an element past the end of its list.",
			"die.FeedFrom(d, r)")
	}
	common(mname, "replaces the value, discarding the intent.")
}

// metadataFields are the fields of object metadata that metav1.Object has
// methods to get and set, and their types.
var metadataFields = []struct{ name, typ string }{
	{"Namespace", "string"},
	{"Name", "string"},
	{"GenerateName", "string"},
	{"UID", "types.UID"},
	{"ResourceVersion", "string"},
	{"Generation", "int64"},
	{"SelfLink", "string"},
	{"CreationTimestamp", "metav1.Time"},
	{"DeletionTimestamp", "*metav1.Time"},
	{"DeletionGracePeriodSeconds", "*int64"},
	{"Labels", "map[string]string"},
	{"Annotations", "map[string]string"},
	{"Finalizers", "[]string"},
	{"OwnerReferences", "[]metav1.OwnerReference"},
	{"ManagedFields", "[]metav1.ManagedFieldsEntry"},
}

// objectMethods writes the methods of a die as a metav1.Object.
func (pg *pkgGen) objectMethods(on string) {
	f := pg.f
	metav1 := f.use("k8s.io/apimachinery/pkg/apis/meta/v1")
	qualify := strings.NewReplacer("metav1.", metav1+".", "types.", f.use("k8s.io/apimachinery/pkg/types")+".")
	f.p("// The methods of [%s.Object], of the die's metadata.", metav1)
	f.p("")
	method := func(name, sig, body string) {
		if !pg.byHand[on+"."+name] {
			f.p("func (d *%s) %s%s { %s }", on, name, sig, body)
		}
	}
	method("GetObjectMeta", "() "+metav1+".Object", "return d")
	for _, m := range metadataFields {
		typ := qualify.Replace(m.typ)
		method("Get"+m.name, "() "+typ, "return die.MetadataOf(d).Get"+m.name+"()")
		method("Set"+m.name, "(v "+typ+")", "die.MetadataOf(d).Set"+m.name+"(v)")
	}
	f.p("")
}

// emitPackage registers the package with the runtime: the packages declaring
// its types, their annotations, and how to build its field tables. The
// annotations and tables are registered apart, as each table refers to the
// annotations, to be initialized after them.
func (pg *pkgGen) emitPackage(tables, annotations []string) {
	f := pg.f
	var paths []string
	for _, tg := range pg.targets {
		pkg := tg.named.Obj().Pkg()
		ps := []string{pkg.Path()}
		if pkg.Name() == "main" {
			// a command's types are of the package main as it runs, and of
			// its import path as its tests do
			ps = append(ps, "main")
		}
		for _, p := range ps {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	slices.Sort(paths)
	types := func() {
		f.p("\tTypes: []string{")
		for _, p := range paths {
			f.p("\t\t%q,", p)
		}
		f.p("\t},")
	}
	if len(annotations) > 0 {
		f.p("var %s = die.Register(die.Package{", annotatedName)
		types()
		f.p("\tAnnotate: func() {")
		for _, l := range annotations {
			f.p("%s", l)
		}
		f.p("\t},")
		f.p("})")
		f.p("")
	}
	if len(tables) > 0 {
		f.p("var _ = die.Register(die.Package{")
		types()
		f.p("\tTables: func() {")
		for _, t := range tables {
			f.p("\t\t%s.Build()", t)
		}
		f.p("\t},")
		f.p("})")
		f.p("")
	}
}

// annotations are the die tags of the package's types, for die.Annotate,
// and the identity of its objects, for die.Object.
func (pg *pkgGen) annotations() []string {
	var lines []string
	for _, tg := range pg.targets {
		var ann []string
		// the type's own options, under no field's name
		if tg.spec.rules != "" {
			ann = append(ann, fmt.Sprintf("\t\t%q: %q,", "", "rules="+tg.spec.rules))
		}
		for _, wf := range pg.g.directFields(tg.st) {
			wf.spec = tg.spec.fields[wf.wire]
			if d := dieTag(tg, wf); d != "" {
				ann = append(ann, fmt.Sprintf("\t\t%q: %q,", wf.v.Name(), d))
			}
		}
		// nor is the identity of an object without a kind, which is not the
		// identity of the resources it's applied to
		if m, ok := findDieMarker(tg.doc, "die:object"); ok && m.arg("kind") != "" {
			lines = append(lines, fmt.Sprintf("\tdie.Object(%s.TypeFor[%s](), %q, %q)", pg.f.use("reflect"), tg.name(), m.arg("apiVersion"), m.arg("kind")))
		}
		if len(ann) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("\tdie.Annotate(%s.TypeFor[%s](), map[string]string{", pg.f.use("reflect"), tg.name()))
		lines = append(lines, ann...)
		lines = append(lines, "\t})")
	}
	return lines
}

// reservedObject are the methods of metav1.Object and metav1.ListInterface,
// which an object or list die's accessors cannot use.
var reservedObject = []string{
	"GetObjectMeta",
	"GetNamespace", "SetNamespace", "GetName", "SetName", "GetGenerateName", "SetGenerateName",
	"GetUID", "SetUID", "GetResourceVersion", "SetResourceVersion", "GetGeneration", "SetGeneration",
	"GetSelfLink", "SetSelfLink", "GetCreationTimestamp", "SetCreationTimestamp",
	"GetDeletionTimestamp", "SetDeletionTimestamp", "GetDeletionGracePeriodSeconds", "SetDeletionGracePeriodSeconds",
	"GetLabels", "SetLabels", "GetAnnotations", "SetAnnotations", "GetFinalizers", "SetFinalizers",
	"GetOwnerReferences", "SetOwnerReferences", "GetManagedFields", "SetManagedFields",
	"GetContinue", "SetContinue", "GetRemainingItemCount", "SetRemainingItemCount",
}

// checkAccessors rejects accessor names that collide, saying how to rename
// them.
func (pg *pkgGen) checkAccessors(tg *target, fields []wfield) error {
	typed := pg.objectKind(tg).typed
	rename := func(wf wfield, why string) error {
		how := "on the type"
		if tg.obj.IsAlias() {
			how = fmt.Sprintf("with metadata, type _ = %s", pg.typeExpr(tg.named))
		}
		return fmt.Errorf("%s.%s: the accessor for field %s %s; rename it %s:\n\t// +die:field:name=%s,accessor=<name>", pg.p.PkgPath, tg.name(), wf.wire, why, how, wf.wire)
	}
	seen := map[string]bool{}
	for _, wf := range fields {
		a := wf.accessor
		switch {
		case !token.IsIdentifier(a) || !token.IsExported(a):
			return rename(wf, fmt.Sprintf("is %q, which is not an exported Go name", a))
		case strings.HasPrefix(a, "Die") || slices.Contains(reserved, a):
			return rename(wf, fmt.Sprintf("is %s, which collides with a die method", a))
		case typed && slices.Contains(reservedObject, a):
			return rename(wf, fmt.Sprintf("is %s, which collides with a metav1 object method", a))
		case seen[a]:
			return rename(wf, fmt.Sprintf("is %s, which another field's accessor already is", a))
		}
		seen[a] = true
	}
	return nil
}

// fieldDecl returns the declaration of a field in its die's field table, of
// constants.
func (pg *pkgGen) fieldDecl(wf wfield) string {
	ft := types.Unalias(wf.v.Type())
	null := func(t string) string {
		if strings.HasPrefix(t, "*") {
			return "(" + t + ")(nil)"
		}
		return "(*" + t + ")(nil)"
	}
	dies := func(t types.Type) string {
		return fmt.Sprintf("Die: %s, DieMut: %s", null(pg.dieExpr(t)), null(pg.dieMutExpr(t)))
	}
	if wf.inline {
		return fmt.Sprintf("{Kind: die.Inline, %s}", dies(deref(ft)))
	}
	switch pg.kind(wf) {
	case fChild:
		return fmt.Sprintf("{Wire: %q, Kind: die.Struct, %s}", wf.wire, dies(deref(ft)))
	case fListMap:
		elem := ft.Underlying().(*types.Slice).Elem()
		return fmt.Sprintf("{Wire: %q, Kind: die.KeyedBy, Type: (*%s)(nil), %s}", wf.wire, pg.typeExpr(elem), dies(elem))
	case fMap:
		m := ft.Underlying().(*types.Map)
		return fmt.Sprintf("{Wire: %q, Kind: die.Entries, Type: (*map[%s]%s)(nil)}", wf.wire, pg.typeExpr(m.Key()), pg.typeExpr(m.Elem()))
	case fList:
		elem := ft.Underlying().(*types.Slice).Elem()
		if pg.hasDie(elem) {
			return fmt.Sprintf("{Wire: %q, Kind: die.Items, Type: (*%s)(nil), %s}", wf.wire, pg.typeExpr(elem), dies(elem))
		}
		return fmt.Sprintf("{Wire: %q, Kind: die.Items, Type: (*%s)(nil)}", wf.wire, pg.typeExpr(elem))
	}
	return fmt.Sprintf("{Wire: %q, Type: (*%s)(nil)}", wf.wire, pg.typeExpr(ft))
}

// diePackage is the die API's package, which declares the types that dies'
// methods name.
const diePackage = "reconciler.io/dies/v2/die"

// listMapKey returns the key type of a list map, the arguments that are the
// values of its key fields, of a key k, and the key of elems[i], an element. A
// single key uses the key field's type; several keys use a key struct,
// generated in this package.
func (pg *pkgGen) listMapKey(listMap string, elem types.Type, keys []string) (key, vals, keyOf string) {
	en, est, _ := structOf(elem)
	fields := pg.flatten(en, est)
	var kfs []wfield
	for _, k := range keys {
		i := slices.IndexFunc(fields, func(wf wfield) bool { return wf.wire == k })
		if i < 0 {
			panic(fmt.Sprintf("diegen: %s has no list-map key %q", elem, k))
		}
		kfs = append(kfs, fields[i])
	}
	if len(kfs) == 1 {
		return pg.typeExpr(kfs[0].v.Type()), "k", "elems[i]." + kfs[0].v.Name()
	}
	key = keyType(listMap)
	pg.keys[key] = kfs
	var args, inits []string
	for _, kf := range kfs {
		args = append(args, "k."+kf.v.Name())
		inits = append(inits, fmt.Sprintf("%s: elems[i].%s", kf.v.Name(), kf.v.Name()))
	}
	return key, strings.Join(args, ", "), fmt.Sprintf("%s{%s}", key, strings.Join(inits, ", "))
}

func (pg *pkgGen) accessor(dname, table string, wf wfield) {
	f := pg.f
	ft := types.Unalias(wf.v.Type())
	f.doc(wf.doc)
	switch pg.kind(wf) {
	case fChild:
		f.p("func (d *%s) %s() %s { return die.Child(d, %s).(%s) }", dname, wf.accessor, pg.dieExpr(deref(ft)), table, pg.dieExpr(deref(ft)))
	case fListMap:
		l := pg.listType(ft.Underlying().(*types.Slice).Elem(), wf.spec.listMapKey)
		f.p("func (d *%s) %s() *%s {\n\tl := new(%s)\n\tdie.LocateListMap((*die.ListMapBase)(l), d, %s)\n\treturn l\n}", dname, wf.accessor, l, l, table)
	case fMap:
		m := ft.Underlying().(*types.Map)
		l := pg.mapType(m.Key(), m.Elem())
		f.p("func (d *%s) %s() *%s {\n\tm := new(%s)\n\tdie.LocateMap((*die.MapBase)(m), d, %s)\n\treturn m\n}", dname, wf.accessor, l, l, table)
	case fList:
		l := pg.listType(ft.Underlying().(*types.Slice).Elem(), nil)
		f.p("func (d *%s) %s() *%s {\n\tl := new(%s)\n\tdie.LocateList((*die.ListBase)(l), d, %s)\n\treturn l\n}", dname, wf.accessor, l, l, table)
	case fOptional:
		l := pg.leafType(deref(ft), true)
		f.p("func (d *%s) %s() *%s {\n\tv := new(%s)\n\tdie.LocateField((*die.ValueBase)(v), d, %s)\n\treturn v\n}", dname, wf.accessor, l, l, table)
	default:
		l := pg.leafType(ft, false)
		f.p("func (d *%s) %s() *%s {\n\tv := new(%s)\n\tdie.LocateField((*die.ValueBase)(v), d, %s)\n\treturn v\n}", dname, wf.accessor, l, l, table)
	}
	f.p("")
}

// accessorMut emits a mutable die's accessor for a field, which writes it.
func (pg *pkgGen) accessorMut(mname, table string, wf wfield) {
	f := pg.f
	ft := types.Unalias(wf.v.Type())
	f.doc(wf.doc)
	switch pg.kind(wf) {
	case fChild:
		f.p("func (d *%s) %s() %s { return die.ChildMut(d, %s).(%s) }", mname, wf.accessor, pg.dieMutExpr(deref(ft)), table, pg.dieMutExpr(deref(ft)))
	case fListMap:
		l := pg.listType(ft.Underlying().(*types.Slice).Elem(), wf.spec.listMapKey)
		f.p("func (d *%s) %s() *%sMut {\n\tl := new(%sMut)\n\tdie.LocateListMapMut((*die.ListMapMutBase)(l), d, %s)\n\treturn l\n}", mname, wf.accessor, l, l, table)
	case fMap:
		m := ft.Underlying().(*types.Map)
		l := pg.mapType(m.Key(), m.Elem())
		f.p("func (d *%s) %s() *%sMut {\n\tm := new(%sMut)\n\tdie.LocateMapMut((*die.MapMutBase)(m), d, %s)\n\treturn m\n}", mname, wf.accessor, l, l, table)
	case fList:
		l := pg.listType(ft.Underlying().(*types.Slice).Elem(), nil)
		f.p("func (d *%s) %s() *%sMut {\n\tl := new(%sMut)\n\tdie.LocateListMut((*die.ListMutBase)(l), d, %s)\n\treturn l\n}", mname, wf.accessor, l, l, table)
	case fOptional:
		l := pg.leafType(deref(ft), true)
		f.p("func (d *%s) %s() *%sMut {\n\tv := new(%sMut)\n\tdie.LocateOptionalMut((*die.OptionalMutBase)(v), d, %s)\n\treturn v\n}", mname, wf.accessor, l, l, table)
	default:
		l := pg.leafType(ft, false)
		f.p("func (d *%s) %s() *%sMut {\n\tv := new(%sMut)\n\tdie.LocateFieldMut((*die.ValueMutBase)(v), d, %s)\n\treturn v\n}", mname, wf.accessor, l, l, table)
	}
	f.p("")
}
