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
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

type generator struct {
	typeDocs  map[*types.TypeName][]string
	fieldDocs map[*types.Var][]string
	indexed   map[*packages.Package]bool
	// meta is the metadata of every die package read, by import path
	meta map[string]*pkgMeta
	// ignored counts type errors outside die metadata
	ignored int
	// exists records whether die packages referred to exist
	exists map[string]bool
	// acs has the apply configurations of each die package
	// kubebuilder has the packages of custom resources, by import path
	kubebuilder map[string]*kubebuilderPackage
	// listMaps has the list maps each die package names, by import path
	listMaps map[string]map[string]*listMapNames
	// leaves has the leaf handle types each die package declares for its own
	// types, by import path
	leaves map[string]map[string]bool
}

func newGenerator() *generator {
	return &generator{
		typeDocs:  map[*types.TypeName][]string{},
		fieldDocs: map[*types.Var][]string{},
		indexed:   map[*packages.Package]bool{},
		meta:      map[string]*pkgMeta{},
		exists:    map[string]bool{},

		kubebuilder: map[string]*kubebuilderPackage{},
		listMaps:    map[string]map[string]*listMapNames{},
		leaves:      map[string]map[string]bool{},
	}
}

// index records the doc comments, and so the markers, of every type and
// struct field in a package and its dependencies.
func (g *generator) index(p *packages.Package) {
	if g.indexed[p] {
		return
	}
	g.indexed[p] = true
	for _, imp := range p.Imports {
		g.index(imp)
	}
	if p.TypesInfo == nil {
		return
	}
	g.indexKubebuilder(p)
	for _, f := range p.Syntax {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, spec := range gd.Specs {
				ts := spec.(*ast.TypeSpec)
				obj, ok := p.TypesInfo.Defs[ts.Name].(*types.TypeName)
				if !ok {
					continue
				}
				g.typeDocs[obj], _ = typeDoc(f, gd, ts)
				sty, ok := ts.Type.(*ast.StructType)
				if !ok || ts.Assign.IsValid() {
					continue
				}
				st := obj.Type().Underlying().(*types.Struct)
				i := 0
				for _, f := range sty.Fields.List {
					for range max(len(f.Names), 1) {
						g.fieldDocs[st.Field(i)] = commentLines(f.Doc)
						i++
					}
				}
			}
		}
	}
}

// typeDoc returns the doc lines of a type: a comment of markers only that is
// separated from the type's doc comment, or from the declaration if it has
// none, by a blank line, followed by the doc comment. Markers there are kept
// out of the godoc, as they are for a package. As for controller-gen, no
// other comment is read; those between the type and what precedes it are
// returned as unread.
func typeDoc(f *ast.File, gd *ast.GenDecl, ts *ast.TypeSpec) (lines []string, unread []*ast.CommentGroup) {
	doc := ts.Doc
	if doc == nil && len(gd.Specs) == 1 {
		doc = gd.Doc
	}
	// the declaration's start, or within parentheses the spec's, and the end
	// of what precedes it
	var start, prev token.Pos
	if gd.Lparen.IsValid() {
		start, prev = ts.Pos(), gd.Lparen
		if i := slices.Index(gd.Specs, ast.Spec(ts)); i > 0 {
			prev = gd.Specs[i-1].End()
		}
	} else {
		start, prev = gd.Pos(), f.Name.End()
		if i := slices.Index(f.Decls, ast.Decl(gd)); i > 0 {
			prev = f.Decls[i-1].End()
		}
	}
	if doc != nil && doc.Pos() < start {
		start = doc.Pos()
	}
	for _, cg := range f.Comments {
		if cg.End() >= start {
			break
		}
		if cg.Pos() > prev && cg != doc {
			unread = append(unread, cg)
		}
	}
	lines = commentLines(doc)
	if n := len(unread); n > 0 {
		if ml := commentLines(unread[n-1]); !slices.ContainsFunc(ml, func(l string) bool { return !strings.HasPrefix(l, "+") }) {
			lines = append(ml, lines...)
			unread = unread[:n-1]
		}
	}
	return lines, unread
}

func commentLines(cg *ast.CommentGroup) []string {
	if cg == nil {
		return nil
	}
	var lines []string
	for _, c := range cg.List {
		l := strings.TrimPrefix(c.Text, "//")
		lines = append(lines, strings.TrimPrefix(l, " "))
	}
	return lines
}

// markers returns the upstream +markers in doc lines. The plain and k8s:
// forms of a marker are equivalent, and upstream often states both. Markers
// gated on a stability level, such as +k8s:alpha(since: "1.37")=..., are
// validation only and are ignored.
func markers(lines []string) map[string][]string {
	m := map[string][]string{}
	for _, l := range lines {
		if !strings.HasPrefix(l, "+") {
			continue
		}
		k, v, _ := strings.Cut(l[1:], "=")
		k = strings.TrimPrefix(k, "k8s:")
		if strings.Contains(k, "(") || slices.Contains(m[k], v) {
			continue
		}
		m[k] = append(m[k], v)
	}
	return m
}

// dieMarker is a +die marker: +die, or +die:<name>:<key>=<value>,<key>=<value>.
// A value of {a,b} is a list.
type dieMarker struct {
	name string
	args map[string][]string
}

// arg returns the first value of an argument.
func (m dieMarker) arg(key string) string {
	if v := m.args[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func dieMarkers(lines []string) []dieMarker {
	var out []dieMarker
	for _, l := range lines {
		if l != "+die" && !strings.HasPrefix(l, "+die:") {
			continue
		}
		rest := l[1:]
		m := dieMarker{name: rest, args: map[string][]string{}}
		if i := strings.Index(rest, "="); i >= 0 {
			head := rest[:i]
			j := strings.LastIndex(head, ":")
			m.name = head[:j]
			for _, kv := range splitTop(rest[j+1:]) {
				k, v, _ := strings.Cut(kv, "=")
				// a default is JSON, whose objects are not lists
				if k != "default" && strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}") {
					m.args[k] = append(m.args[k], splitTop(v[1:len(v)-1])...)
				} else {
					m.args[k] = append(m.args[k], v)
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// splitTop splits on commas that are not within braces, brackets or quotes,
// so values such as default="a,b" and {x,y} stay whole.
func splitTop(s string) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// fieldSpec is what a die needs to know about a field beyond its Go type.
type fieldSpec struct {
	listType   string
	listMapKey []string
	mapType    string
	structType string
	def        string
	union      string
	// nullable is set for a field whose schema accepts null, which a custom
	// resource's validation otherwise rejects in an apply
	nullable bool
	// accessor renames the field's die method, such as to avoid a collision
	accessor string
	// required is how validation requires the field: "present", as an
	// OpenAPI schema does, "nonzero", as +k8s:required does, or not at all
	required string
	// oneOf is set for a member of a union of which exactly one must be set
	oneOf bool
	// discriminator is set for the field that says which member of a union
	// is set: the union's name
	discriminator string
	// discriminated is a discriminated union member's discriminator value,
	// by default its Go field name, as for upstream's +union
	discriminated string
	// checks are the die tag options of the checks of the field's value
	checks []string
	// rules and itemRules are the CEL rules of the field's value, and of its
	// items, as JSON
	rules, itemRules string
}

func (f *fieldSpec) atomic() bool {
	return f != nil && (f.listType == "atomic" || f.listType == "set" || f.mapType == "atomic" || f.structType == "atomic")
}

func (f *fieldSpec) listMap() bool { return f != nil && f.listType == "map" }

// typeSpec is the structural semantics of a type: the markers that change a
// die's API or its patches. Validation markers are not part of it.
type typeSpec struct {
	fields       map[string]*fieldSpec
	subresources []string
	// scope is the scope of the resource of an object's kind, Cluster, or
	// Namespaced, the default, as ""
	scope string
	// plural and singular are the names of the resource of an object's
	// kind, if its markers say: otherwise, they are guessed from its kind
	plural, singular string
	// scale is where the values of a scale subresource are, if its markers
	// say
	scale *scaleSpec
	// rules are the CEL rules of the type's values, as JSON
	rules string
}

// scaleSpec is where the values of a scale subresource are in an object, as
// JSON paths.
type scaleSpec struct {
	specReplicasPath, statusReplicasPath, labelSelectorPath string
}

func newTypeSpec() *typeSpec { return &typeSpec{fields: map[string]*fieldSpec{}} }

func (s *typeSpec) field(wire string) *fieldSpec {
	if s.fields[wire] == nil {
		s.fields[wire] = &fieldSpec{}
	}
	return s.fields[wire]
}

func (s *typeSpec) subresource(name string) {
	if !slices.Contains(s.subresources, name) {
		s.subresources = append(s.subresources, name)
		slices.Sort(s.subresources)
	}
}

// upstreamSpec normalizes the upstream markers of a type: the plain, k8s:
// and kubebuilder: forms.
func (g *generator) upstreamSpec(n *types.Named, st *types.Struct) *typeSpec {
	s := newTypeSpec()
	for _, wf := range g.directFields(st) {
		m := markers(g.fieldDocs[wf.v])
		fs := fieldSpec{listType: first(m["listType"]), listMapKey: m["listMapKey"], mapType: first(m["mapType"]), structType: first(m["structType"])}
		// a marker on the field's type, such as +structType=atomic on
		// ObjectReference, holds for every field of that type, unless the
		// field says otherwise
		if tm := g.typeMarkers(wf.v.Type()); tm != nil {
			if fs.listType == "" {
				fs.listType = first(tm["listType"])
			}
			if fs.listType == "map" && len(fs.listMapKey) == 0 {
				fs.listMapKey = tm["listMapKey"]
			}
			if fs.mapType == "" {
				fs.mapType = first(tm["mapType"])
			}
			if fs.structType == "" {
				fs.structType = first(tm["structType"])
			}
		}
		fs.def = defaultOf(m, wf.v.Type(), wf.v.Pkg())
		if _, ok := m["nullable"]; ok {
			fs.nullable = true
		}
		fs.required = g.required(n, wf, m)
		fs.union, fs.oneOf = unionOf(m)
		fs.checks = g.valueChecks(g.fieldDocs[wf.v], wf.v.Type())
		fs.rules = rulesOf(g.fieldDocs[wf.v], "+kubebuilder:validation:XValidation:")
		fs.itemRules = rulesOf(g.fieldDocs[wf.v], "+kubebuilder:validation:items:XValidation:")
		if fs.listType == "set" {
			fs.checks = setCheck(fs.checks, "unique", "unique")
		}
		if !reflect.ValueOf(fs).IsZero() {
			*s.field(wf.wire) = fs
		}
	}
	s.rules = rulesOf(g.typeDocs[n.Obj()], "+kubebuilder:validation:XValidation:")
	tm := markers(g.typeDocs[n.Obj()])
	if _, ok := tm["union"]; ok {
		g.upstreamUnion(st, s)
	}
	for _, v := range tm["supportsSubresource"] {
		s.subresource(strings.Trim(v, `"/`))
	}
	if _, ok := tm["kubebuilder:subresource:status"]; ok {
		s.subresource("status")
	}
	s.scope, s.plural, s.singular = upstreamResource(g.typeDocs[n.Obj()])
	if sc := upstreamScale(g.typeDocs[n.Obj()]); sc != nil {
		s.subresource("scale")
		s.scale = sc
	}
	return s
}

// upstreamUnion reads upstream's +union, of a struct whose fields are a
// union, and +unionDiscriminator, of the field that says which member is
// set: every other field is a member, whose discriminator value is its Go
// field name (see checkDiscriminators). A union without a discriminator is
// one of at most one member.
func (g *generator) upstreamUnion(st *types.Struct, s *typeSpec) {
	disc := ""
	fields := g.directFields(st)
	for _, wf := range fields {
		if _, ok := markers(g.fieldDocs[wf.v])["unionDiscriminator"]; ok {
			disc = wf.wire
		}
	}
	for _, wf := range fields {
		if wf.wire == disc || wf.wire == "" || wf.wire == "-" {
			continue
		}
		// a discriminated member's value is its Go field name, given once
		// any metadata that declares otherwise is applied
		s.field(wf.wire).union = "union"
	}
	if disc != "" {
		s.field(disc).discriminator = "union"
	}
}

// upstreamScale returns where the values of a kind's scale subresource are,
// as kubebuilder's +kubebuilder:subresource:scale says, or nil.
func upstreamScale(doc []string) *scaleSpec {
	for _, l := range doc {
		rest, ok := strings.CutPrefix(l, "+kubebuilder:subresource:scale:")
		if !ok {
			continue
		}
		sc := &scaleSpec{}
		for _, kv := range splitTop(rest) {
			switch k, v, _ := strings.Cut(kv, "="); k {
			case "specpath":
				sc.specReplicasPath = v
			case "statuspath":
				sc.statusReplicasPath = v
			case "selectorpath":
				sc.labelSelectorPath = v
			}
		}
		return sc
	}
	return nil
}

// upstreamResource returns the scope and names of a kind's resource, as its
// type's upstream markers say: client-gen's +genclient:nonNamespaced, or
// kubebuilder's +kubebuilder:resource:scope=Cluster, for a kind of the
// cluster, or "", namespaced; and kubebuilder's path and singular, or "".
func upstreamResource(doc []string) (scope, plural, singular string) {
	for _, l := range doc {
		if l == "+genclient:nonNamespaced" {
			scope = "Cluster"
		}
		if rest, ok := strings.CutPrefix(l, "+kubebuilder:resource:"); ok {
			for _, kv := range splitTop(rest) {
				switch k, v, _ := strings.Cut(kv, "="); k {
				case "scope":
					scope = canonicalScope(v)
				case "path":
					plural = v
				case "singular":
					singular = v
				}
			}
		}
	}
	return scope, plural, singular
}

// canonicalScope returns a scope as a spec holds it: Cluster, or "" for
// Namespaced.
func canonicalScope(v string) string {
	if v == "Cluster" {
		return v
	}
	return ""
}

// typeMarkers returns the markers of a field's named type, through a
// pointer, if it has a declaration that was indexed.
func (g *generator) typeMarkers(t types.Type) map[string][]string {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, ok := t.(*types.Named)
	if !ok {
		return nil
	}
	doc, ok := g.typeDocs[n.Obj()]
	if !ok {
		return nil
	}
	return markers(doc)
}

// dieSpec reads the canonical +die markers of a type, over a base spec.
func dieSpec(base *typeSpec, doc []string) *typeSpec {
	s := newTypeSpec()
	if base != nil {
		for k, v := range base.fields {
			c := *v
			s.fields[k] = &c
		}
		s.subresources = slices.Clone(base.subresources)
		s.scope, s.plural, s.singular = base.scope, base.plural, base.singular
		s.rules = base.rules
		if base.scale != nil {
			sc := *base.scale
			s.scale = &sc
		}
	}
	for _, m := range dieMarkers(doc) {
		switch m.name {
		case "die:field":
			fs := s.field(m.arg("name"))
			for k, v := range m.args {
				switch k {
				case "listType":
					fs.listType = v[0]
				case "listMapKey":
					fs.listMapKey = v
				case "mapType":
					fs.mapType = v[0]
				case "structType":
					fs.structType = v[0]
				case "default":
					fs.def = v[0]
				case "accessor":
					fs.accessor = v[0]
				case "nullable":
					fs.nullable = v[0] != "false"
				case "required":
					switch v[0] {
					case "true", "present":
						fs.required = "present"
					case "nonzero":
						fs.required = "nonzero"
					default:
						fs.required = ""
					}
				default:
					if checkKey(k) {
						opt := k
						if v[0] != "true" {
							// a list, such as update={NoSet,NoUnset}, is
							// written as one
							opt += "=" + strings.Join(v, ",")
						}
						fs.checks = setCheck(fs.checks, k, opt)
					}
				}
			}
		case "die:union":
			values := m.args["values"]
			for i, member := range m.args["members"] {
				fs := s.field(member)
				fs.union = m.arg("name")
				fs.oneOf = m.arg("oneOf") == "true"
				if i < len(values) {
					fs.discriminated = values[i]
				}
			}
			if d := m.arg("discriminator"); d != "" {
				s.field(d).discriminator = m.arg("name")
			}
		case "die:subresource":
			s.subresource(m.arg("name"))
			if m.arg("name") == "scale" && (m.arg("specReplicasPath") != "" || m.arg("statusReplicasPath") != "" || m.arg("labelSelectorPath") != "") {
				s.scale = &scaleSpec{specReplicasPath: m.arg("specReplicasPath"), statusReplicasPath: m.arg("statusReplicasPath"), labelSelectorPath: m.arg("labelSelectorPath")}
			}
		case "die:resource":
			if v := m.arg("scope"); v != "" {
				s.scope = canonicalScope(v)
			}
			if v := m.arg("plural"); v != "" {
				s.plural = v
			}
			if v := m.arg("singular"); v != "" {
				s.singular = v
			}
		}
	}
	return s
}

// render writes a spec as canonical +die markers, with fields in declaration
// order: the markers that shape a die, not those that only validate it.
func (s *typeSpec) render(order []string) []string {
	var lines []string
	unions := map[string][]string{}
	var unionNames []string
	for _, wire := range order {
		fs := s.fields[wire]
		if fs == nil {
			continue
		}
		var args []string
		if fs.listType != "" {
			args = append(args, "listType="+fs.listType)
		}
		if len(fs.listMapKey) == 1 {
			args = append(args, "listMapKey="+fs.listMapKey[0])
		} else if len(fs.listMapKey) > 1 {
			args = append(args, "listMapKey={"+strings.Join(fs.listMapKey, ",")+"}")
		}
		if fs.mapType != "" {
			args = append(args, "mapType="+fs.mapType)
		}
		if fs.structType != "" {
			args = append(args, "structType="+fs.structType)
		}
		if fs.def != "" {
			args = append(args, "default="+fs.def)
		}
		if fs.accessor != "" {
			args = append(args, "accessor="+fs.accessor)
		}
		if fs.nullable {
			args = append(args, "nullable=true")
		}
		if len(args) > 0 {
			lines = append(lines, "+die:field:name="+wire+","+strings.Join(args, ","))
		}
		if fs.union != "" {
			if unions[fs.union] == nil {
				unionNames = append(unionNames, fs.union)
			}
			unions[fs.union] = append(unions[fs.union], wire)
		}
	}
	discriminators := map[string]string{}
	for _, wire := range order {
		if fs := s.fields[wire]; fs != nil && fs.discriminator != "" {
			discriminators[fs.discriminator] = wire
		}
	}
	for _, u := range unionNames {
		l := "+die:union:name=" + u + ",members={" + strings.Join(unions[u], ",") + "}"
		if s.fields[unions[u][0]].oneOf {
			l += ",oneOf=true"
		}
		if d, ok := discriminators[u]; ok {
			l += ",discriminator=" + d
			// values are rendered when declared: otherwise, they are the
			// members' Go field names
			values := make([]string, len(unions[u]))
			for i, m := range unions[u] {
				values[i] = s.fields[m].discriminated
			}
			if !slices.Contains(values, "") {
				l += ",values={" + strings.Join(values, ",") + "}"
			}
		}
		lines = append(lines, l)
	}
	var resource []string
	if s.scope != "" {
		resource = append(resource, "scope="+s.scope)
	}
	if s.plural != "" {
		resource = append(resource, "plural="+s.plural)
	}
	if s.singular != "" {
		resource = append(resource, "singular="+s.singular)
	}
	if len(resource) > 0 {
		lines = append(lines, "+die:resource:"+strings.Join(resource, ","))
	}
	for _, sub := range s.subresources {
		l := "+die:subresource:name=" + sub
		if sub == "scale" && s.scale != nil {
			for _, kv := range [][2]string{{"specReplicasPath", s.scale.specReplicasPath}, {"statusReplicasPath", s.scale.statusReplicasPath}, {"labelSelectorPath", s.scale.labelSelectorPath}} {
				if kv[1] != "" {
					l += "," + kv[0] + "=" + kv[1]
				}
			}
		}
		lines = append(lines, l)
	}
	return lines
}

func first(v []string) string {
	if len(v) > 0 {
		return v[0]
	}
	return ""
}

func findDieMarker(lines []string, name string) (dieMarker, bool) {
	for _, m := range dieMarkers(lines) {
		if m.name == name {
			return m, true
		}
	}
	return dieMarker{}, false
}

// typesMarker returns a die package's +die:types marker, which says where
// the types its dies are for come from and how they're brought in: aliased,
// the default, or cloned.
func typesMarker(lines []string) (m dieMarker, mode string, ok bool, err error) {
	m, ok = findDieMarker(lines, "die:types")
	if !ok {
		return m, "", false, nil
	}
	switch mode = m.arg("mode"); mode {
	case "":
		mode = "alias"
	case "alias", "clone":
	default:
		return m, "", true, fmt.Errorf("+die:types: unknown mode %q, want alias or clone", mode)
	}
	return m, mode, true, nil
}

// docText is the doc without markers, lint directives or trailing blank
// lines. A directive, such as upstream's nolint:kubeapilinter on a field, is
// of the code it's on, not of the die's that copies its doc.
func docText(lines []string) []string {
	var out []string
	for _, l := range lines {
		if !strings.HasPrefix(l, "+") && !lintDirective.MatchString(l) {
			out = append(out, l)
		}
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return out
}

// lintDirective matches a doc line that is a linter's directive, as
// golangci-lint's nolint and staticcheck's lint:ignore are.
var lintDirective = regexp.MustCompile(`^(nolint|lint:)`)

// packageDoc returns the comments above the package clause of the first of
// a package's files that has markers there. Markers may be in the package
// doc, or, to keep them out of the godoc, in a comment of their own
// separated from it by a blank line.
func packageDoc(p *packages.Package) []string {
	for _, f := range p.Syntax {
		var lines []string
		for _, cg := range f.Comments {
			if cg.End() >= f.Package {
				break
			}
			lines = append(lines, commentLines(cg)...)
		}
		for _, l := range lines {
			if strings.HasPrefix(l, "+") {
				return lines
			}
		}
	}
	return nil
}

func customJSON(n *types.Named) bool {
	ms := types.NewMethodSet(types.NewPointer(n))
	return ms.Lookup(nil, "MarshalJSON") != nil || ms.Lookup(nil, "UnmarshalJSON") != nil
}

// structOf returns the named struct behind t, if it is one that a die can
// be generated for: a struct without custom JSON encoding.
func structOf(t types.Type) (*types.Named, *types.Struct, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, nil, false
	}
	st, ok := n.Underlying().(*types.Struct)
	if !ok || customJSON(n) {
		return nil, nil, false
	}
	return n, st, true
}

func deref(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func cutPrefix(s, prefix string) (string, bool) { return strings.CutPrefix(s, prefix) }

func lowerFirst(s string) string { return strings.ToLower(s[:1]) + s[1:] }
