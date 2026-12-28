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

package base_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
	"k8s.io/client-go/applyconfigurations"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/structured-merge-diff/v7/typed"

	diecorev1 "reconciler.io/dies/apis/v2/core/v1"
	jigsv1 "reconciler.io/dies/examples/jigs/v1"
	"reconciler.io/dies/v2/die"
	"reconciler.io/dies/v2/die/jigs"
	dietesting "reconciler.io/dies/v2/die/testing"
	dieunstructured "reconciler.io/dies/v2/die/unstructured"
)

// Random writes to pods find what tests of one write at a time don't: how what
// was cleared, removed, moved and replaced before changes what a write does.
// What they give is compared with what the same writes give of plain Go values,
// and what the API server's merges give of their patches.

// seeds is how many random pods each test is of: a failure names its seed.
const seeds = 2000

// run is one of a test's random runs.
type run struct {
	t    *testing.T
	r    *rand.Rand
	seed int
	base []byte
	// writes are what was written, to tell of a failure
	writes []string
}

// random runs a test of each seed, until several fail.
func random(t *testing.T, fn func(x *run)) {
	failed := 0
	for seed := range seeds {
		x := &run{t: t, r: rand.New(rand.NewSource(int64(seed))), seed: seed}
		if ok := x.do(fn); !ok {
			if failed++; failed == 3 {
				t.FailNow()
			}
		}
	}
}

type failure struct{ msg string }

func (x *run) do(fn func(x *run)) (ok bool) {
	defer func() {
		if e := recover(); e != nil {
			msg := fmt.Sprint("panic: ", e)
			if f, is := e.(failure); is {
				msg = f.msg
			}
			x.t.Errorf("seed %d of\n%s\nwritten\n  %s\n%s", x.seed, x.base, strings.Join(x.writes, "\n  "), msg)
		}
	}()
	fn(x)
	return true
}

// same fails the run unless what it got is what it wants.
func (x *run) same(what, got, want string, about ...any) {
	if got != want {
		panic(failure{fmt.Sprintf("%s\ngot  %s\nwant %s\n%s", what, got, want, fmt.Sprint(about...))})
	}
}

func (x *run) noError(what string, err error) {
	if err != nil {
		panic(failure{what + ": " + err.Error()})
	}
}

// model is a pod as plain Go, written as the die is.
type model struct{ p corev1.Pod }

// container is the container of a name, added if there is none.
func (m *model) container(name string) *corev1.Container {
	for i := range m.p.Spec.Containers {
		if m.p.Spec.Containers[i].Name == name {
			return &m.p.Spec.Containers[i]
		}
	}
	m.p.Spec.Containers = append(m.p.Spec.Containers, corev1.Container{Name: name})
	return &m.p.Spec.Containers[len(m.p.Spec.Containers)-1]
}

// randContainer is a container of a name, of which some fields are set.
func randContainer(r *rand.Rand, name string) corev1.Container {
	c := corev1.Container{Name: name}
	if r.Intn(2) == 0 {
		c.Image = pick(r, "i:1", "i:2")
	}
	if r.Intn(3) == 0 {
		c.TTY = true
	}
	for _, e := range []string{"A", "B", "C"} {
		if r.Intn(3) == 0 {
			c.Env = append(c.Env, corev1.EnvVar{Name: e, Value: pick(r, "", "1", "2")})
		}
	}
	r.Shuffle(len(c.Env), func(i, j int) { c.Env[i], c.Env[j] = c.Env[j], c.Env[i] })
	for _, p := range []int32{53, 80} {
		for _, pr := range []corev1.Protocol{corev1.ProtocolTCP, corev1.ProtocolUDP} {
			if r.Intn(4) == 0 {
				c.Ports = append(c.Ports, corev1.ContainerPort{ContainerPort: p, Protocol: pr, Name: pick(r, "", "x", "y")})
			}
		}
	}
	if r.Intn(3) == 0 {
		u := int64(r.Intn(2))
		c.SecurityContext = &corev1.SecurityContext{RunAsUser: &u}
	}
	if r.Intn(3) == 0 {
		c.Args = []string{"x"}
	}
	return c
}

// pick is one of several values.
func pick[T any](r *rand.Rand, v ...T) T { return v[r.Intn(len(v))] }

func randPod(r *rand.Rand) corev1.Pod {
	p := corev1.Pod{}
	p.APIVersion, p.Kind, p.Name = "v1", "Pod", "web"
	for _, n := range r.Perm(3)[:r.Intn(4)] {
		p.Spec.Containers = append(p.Spec.Containers, randContainer(r, string(rune('a'+n))))
	}
	if r.Intn(2) == 0 {
		p.Spec.NodeSelector = map[string]string{"k": "v"}
	}
	if r.Intn(2) == 0 {
		p.Labels = map[string]string{"l": "1", "m": "2"}
	}
	if r.Intn(3) == 0 {
		p.Spec.Tolerations = []corev1.Toleration{{Key: "t"}}
	}
	return p
}

func removeBy[T any](l []T, f func(T) bool) []T { return slices.DeleteFunc(slices.Clone(l), f) }

// op makes one random write to the die and the model, and says which.
func op(r *rand.Rand, d *diecorev1.PodDieMut, m *model) string {
	n := pick(r, "a", "b", "c")
	cs := d.Spec().Containers()
	switch k := r.Intn(26); k {
	case 0:
		v := pick(r, "i:1", "i:2", "i:3")
		cs.At(n).Image().Set(v)
		m.container(n).Image = v
		return "image " + n + v
	case 1:
		if !cs.Has(n) {
			return "-"
		}
		cs.At(n).Image().Clear()
		m.container(n).Image = ""
		return "clear image " + n
	case 2, 3:
		e, v := pick(r, "A", "B", "C"), pick(r, "", "1", "2")
		cs.At(n).Env().At(e).Value().Set(v)
		c := m.container(n)
		i := slices.IndexFunc(c.Env, func(x corev1.EnvVar) bool { return x.Name == e })
		if i < 0 {
			c.Env = append(c.Env, corev1.EnvVar{Name: e})
			i = len(c.Env) - 1
		}
		c.Env[i].Value = v
		return fmt.Sprintf("env %s %s=%s", n, e, v)
	case 4:
		if !cs.Has(n) {
			return "-"
		}
		e := pick(r, "A", "B", "C")
		cs.At(n).Env().Remove(e)
		c := m.container(n)
		c.Env = removeBy(c.Env, func(x corev1.EnvVar) bool { return x.Name == e })
		return "remove env " + n + e
	case 5, 6:
		p, pr, v := pick[int32](r, 53, 80), pick(r, corev1.ProtocolTCP, corev1.ProtocolUDP), pick(r, "x", "y")
		cs.At(n).Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: p, Protocol: pr}).Name().Set(v)
		c := m.container(n)
		i := slices.IndexFunc(c.Ports, func(x corev1.ContainerPort) bool { return x.ContainerPort == p && x.Protocol == pr })
		if i < 0 {
			c.Ports = append(c.Ports, corev1.ContainerPort{ContainerPort: p, Protocol: pr})
			i = len(c.Ports) - 1
		}
		c.Ports[i].Name = v
		return fmt.Sprintf("port %s %d/%s=%s", n, p, pr, v)
	case 7:
		if !cs.Has(n) {
			return "-"
		}
		p, pr := pick[int32](r, 53, 80), pick(r, corev1.ProtocolTCP, corev1.ProtocolUDP)
		cs.At(n).Ports().Remove(diecorev1.ContainerPortDieKey{ContainerPort: p, Protocol: pr})
		c := m.container(n)
		c.Ports = removeBy(c.Ports, func(x corev1.ContainerPort) bool { return x.ContainerPort == p && x.Protocol == pr })
		return fmt.Sprintf("remove port %s %d/%s", n, p, pr)
	case 8, 9:
		cs.Remove(n)
		m.p.Spec.Containers = removeBy(m.p.Spec.Containers, func(x corev1.Container) bool { return x.Name == n })
		return "remove " + n
	case 10:
		c := randContainer(r, n)
		cs.SetValue(c)
		*m.container(n) = *c.DeepCopy()
		return fmt.Sprintf("setvalue %+v", js(c))
	case 11:
		to := pick(r, "a", "b", "c", "d")
		if !cs.Has(n) || cs.Has(to) {
			return "-"
		}
		c := cs.Remove(n)
		c.Name().Set(to)
		cs.Set(c)
		v := *m.container(n)
		m.p.Spec.Containers = removeBy(m.p.Spec.Containers, func(x corev1.Container) bool { return x.Name == n })
		v.Name = to
		m.p.Spec.Containers = append(m.p.Spec.Containers, v)
		return "rename " + n + to
	case 12:
		u := int64(r.Intn(3))
		cs.At(n).SecurityContext().RunAsUser().Set(u)
		c := m.container(n)
		if c.SecurityContext == nil {
			c.SecurityContext = &corev1.SecurityContext{}
		}
		c.SecurityContext.RunAsUser = &u
		return fmt.Sprint("runasuser ", n, u)
	case 13:
		if !cs.Has(n) {
			return "-"
		}
		die.Clear(cs.At(n).SecurityContext())
		m.container(n).SecurityContext = nil
		return "clear sc " + n
	case 14:
		if !cs.Has(n) {
			return "-"
		}
		cs.At(n).Env().Clear()
		m.container(n).Env = nil
		return "clear env " + n
	case 15:
		cs.At(n).Args().SetValue("p", "q")
		m.container(n).Args = []string{"p", "q"}
		return "args " + n
	case 16:
		p := randPod(r)
		cs.Replace(diecorev1.PodDieBlank.DieStamp(func(d *diecorev1.PodDieMut) { die.Feed(d, p.DeepCopy()) }).Spec().Containers())
		m.p.Spec.Containers = p.DeepCopy().Spec.Containers
		return "replace containers " + js(p.Spec.Containers)
	case 17:
		p := randPod(r)
		die.StampValue(d.Spec(), func(s *corev1.PodSpec) { *s = *p.Spec.DeepCopy() })
		m.p.Spec = *p.Spec.DeepCopy()
		return "stamp spec " + js(p.Spec)
	case 18:
		k, v := pick(r, "l", "m", "n"), pick(r, "1", "2")
		d.Metadata().Labels().Set(k, v)
		if m.p.Labels == nil {
			m.p.Labels = map[string]string{}
		}
		m.p.Labels[k] = v
		return "label " + k + v
	case 19:
		k := pick(r, "l", "m", "n")
		d.Metadata().Labels().Remove(k)
		delete(m.p.Labels, k)
		return "unlabel " + k
	case 20:
		d.Spec().NodeSelector().Clear()
		m.p.Spec.NodeSelector = nil
		return "clear nodeselector"
	case 21:
		cs.Clear()
		m.p.Spec.Containers = nil
		return "clear containers"
	case 22:
		if !cs.Has(n) {
			return "-"
		}
		die.StampValue(cs.At(n), func(c *corev1.Container) { slices.Reverse(c.Env); c.TTY = !c.TTY })
		c := m.container(n)
		slices.Reverse(c.Env)
		c.TTY = !c.TTY
		return "stamp " + n
	case 23:
		if !cs.Has(n) {
			return "-"
		}
		c := cs.Remove(n)
		cs.Set(c)
		return "take/put " + n
	case 24:
		c := randContainer(r, n)
		cs.At(n).Env().Replace(diecorev1.ContainerDieBlank.DieStamp(func(d *diecorev1.ContainerDieMut) { die.Feed(d, c.DeepCopy()) }).Env())
		mc := (*corev1.Container)(nil)
		if len(c.Env) > 0 || slices.ContainsFunc(m.p.Spec.Containers, func(x corev1.Container) bool { return x.Name == n }) {
			mc = m.container(n)
			mc.Env = c.DeepCopy().Env
		}
		return "replace env " + n + js(c.Env)
	case 25:
		c := randContainer(r, n)
		cs.Set(diecorev1.ContainerDieBlank.DieStamp(func(d *diecorev1.ContainerDieMut) { die.Feed(d, c.DeepCopy()) }))
		*m.container(n) = *c.DeepCopy()
		return "set die " + js(c)
	}
	return "?"
}

func js(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// canon is a pod's JSON as its Go type has it, and with its list maps sorted
// if sorted.
func canon(t *testing.T, data []byte, sorted bool) string {
	t.Helper()
	var p corev1.Pod
	if err := json.Unmarshal(data, &p); err != nil {
		t.Fatalf("%v: %s", err, data)
	}
	if sorted {
		sortPod(&p)
	}
	return js(p)
}

// sortPod sorts a pod's list maps by their keys.
func sortPod(p *corev1.Pod) {
	slices.SortFunc(p.Spec.Containers, func(a, b corev1.Container) int { return strings.Compare(a.Name, b.Name) })
	for i := range p.Spec.Containers {
		c := &p.Spec.Containers[i]
		slices.SortFunc(c.Env, func(a, b corev1.EnvVar) int { return strings.Compare(a.Name, b.Name) })
		slices.SortFunc(c.Ports, func(a, b corev1.ContainerPort) int { return strings.Compare(js(a), js(b)) })
	}
}

// emptied is a pod's JSON with its empty lists as absent ones, as an element that
// was added and removed leaves a list that was absent.
func emptied(s string) string { return strings.ReplaceAll(s, "[]", "null") }

// write is a write that doesn't depend on what is there.
type write struct {
	name string
	do   func(d *diecorev1.PodDieMut)
}

// randWrite is a random write, which only adds or sets if adds.
func randWrite(r *rand.Rand, adds bool) write {
	n := pick(r, "a", "b", "c")
	max := 16
	if adds {
		max = 9
	}
	switch r.Intn(max) {
	case 0:
		v := pick(r, "i:1", "i:2", "i:3")
		return write{"image " + n + v, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Image().Set(v) }}
	case 1:
		e, v := pick(r, "A", "B", "C"), pick(r, "", "1", "2")
		return write{"env " + n + e + v, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Env().At(e).Value().Set(v) }}
	case 2:
		p, pr, v := pick[int32](r, 53, 80), pick(r, corev1.ProtocolTCP, corev1.ProtocolUDP), pick(r, "x", "y")
		return write{fmt.Sprint("port ", n, p, pr, v), func(d *diecorev1.PodDieMut) {
			d.Spec().Containers().At(n).Ports().At(diecorev1.ContainerPortDieKey{ContainerPort: p, Protocol: pr}).Name().Set(v)
		}}
	case 3:
		u := int64(r.Intn(3))
		return write{fmt.Sprint("user ", n, u), func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).SecurityContext().RunAsUser().Set(u) }}
	case 4:
		return write{"args " + n, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Args().SetValue("p", "q") }}
	case 5:
		k, v := pick(r, "l", "m", "n"), pick(r, "", "1", "2")
		return write{"label " + k + v, func(d *diecorev1.PodDieMut) { d.Metadata().Labels().Set(k, v) }}
	case 6:
		k, v := pick(r, "k", "j"), pick(r, "", "1", "2")
		return write{"selector " + k + v, func(d *diecorev1.PodDieMut) { d.Spec().NodeSelector().Set(map[string]string{k: v}) }}
	case 7:
		b := r.Intn(2) == 0
		return write{fmt.Sprint("tty ", n, b), func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).TTY().Set(b) }}
	case 8:
		e := pick(r, "A", "B")
		return write{"secret " + n + e, func(d *diecorev1.PodDieMut) {
			d.Spec().Containers().At(n).Env().At(e).ValueFrom().SecretKeyRef().Key().Set("k")
		}}
	case 9:
		return write{"remove " + n, func(d *diecorev1.PodDieMut) { d.Spec().Containers().Remove(n) }}
	case 10:
		e := pick(r, "A", "B", "C")
		return write{"remove env " + n + e, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Env().Remove(e) }}
	case 11:
		return write{"clear image " + n, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Image().Clear() }}
	case 12:
		k := pick(r, "l", "m", "n")
		return write{"unlabel " + k, func(d *diecorev1.PodDieMut) { d.Metadata().Labels().Remove(k) }}
	case 13:
		return write{"clear sc " + n, func(d *diecorev1.PodDieMut) { die.Clear(d.Spec().Containers().At(n).SecurityContext()) }}
	case 14:
		return write{"clear env " + n, func(d *diecorev1.PodDieMut) { d.Spec().Containers().At(n).Env().Clear() }}
	default:
		return write{"clear selector", func(d *diecorev1.PodDieMut) { d.Spec().NodeSelector().Clear() }}
	}
}

func podOf(t *testing.T, data []byte) *corev1.Pod {
	t.Helper()
	p := &corev1.Pod{}
	dietesting.NoError(t, json.Unmarshal(data, p))
	return p
}

// podFed is a pod die fed what a server holds.
func podFed(t *testing.T, data []byte) *diecorev1.PodDieMut {
	t.Helper()
	d := diecorev1.PodDieBlank.DieMutable()
	dietesting.NoError(t, die.FeedJSON(d, data))
	return d
}

// Writes to a die give what they give of a Go value, and its patches turn what
// it was fed into that, whether it's typed, or a jig of an unstructured one.
func TestRandomWrites(t *testing.T) {
	for name, hold := range map[string]func(base []byte) (die.MutableDie, *diecorev1.PodDieMut){
		"typed": func(base []byte) (die.MutableDie, *diecorev1.PodDieMut) {
			d := podFed(t, base)
			return d, d
		},
		"unstructured": func(base []byte) (die.MutableDie, *diecorev1.PodDieMut) {
			u := dieunstructured.BlankFor("v1", "Pod").DieMutable()
			dietesting.NoError(t, die.FeedJSON(u, base))
			return u, dieunstructured.JigAsMut[*diecorev1.PodDieMut](u)
		},
	} {
		t.Run(name, func(t *testing.T) {
			random(t, func(x *run) {
				m := &model{p: randPod(x.r)}
				x.base = []byte(js(m.p))
				d, pod := hold(x.base)
				for range 1 + x.r.Intn(5) {
					wrote := op(x.r, pod, m)
					x.writes = append(x.writes, wrote)
					got, want := canon(t, die.MustReleaseJSON(d), false), canon(t, []byte(js(m.p)), false)
					x.same("the die", emptied(canon(t, []byte(got), true)), emptied(canon(t, []byte(want), true)))
					if strings.HasPrefix(wrote, "stamp") || strings.HasPrefix(wrote, "replace containers") {
						x.same("the die, given a list whole", emptied(got), emptied(want))
					}
					// an element put back is where it was, rather than last
					m.p = *podOf(t, []byte(got))
				}
				want := canon(t, die.MustReleaseJSON(d), false)

				patch := die.MustReleaseMergePatch(d)
				merged, err := jsonpatch.MergePatch(x.base, patch)
				x.noError("the merge patch", err)
				x.same("the merge patch gives", canon(t, merged, false), want, string(patch))
				again, _ := hold(x.base)
				x.noError("feeding the merge patch", die.FeedMergePatch(again, patch))
				x.same("the merge patch, fed, gives", canon(t, die.MustReleaseJSON(again), false), want, string(patch))
				if d, ok := d.(*diecorev1.PodDieMut); ok {
					patch := die.MustReleaseStrategicMergePatch(d)
					merged, err := strategicpatch.StrategicMergePatch(x.base, patch, corev1.Pod{})
					x.noError("the strategic merge patch", err)
					// in any order, as the server's merge moves ports of one number together
					x.same("the strategic merge patch gives", canon(t, merged, true), canon(t, []byte(want), true), string(patch))
				}

				x.same("the base", canon(t, die.MustReleaseJSON(die.Base(d)), false), canon(t, x.base, false))
				tared := die.Tare(die.DeepCopy(d))
				x.same("the die tared", canon(t, die.MustReleaseJSON(tared), false), want)
				x.same("the intent of the die tared", string(die.MustReleaseMergePatch(tared)), "{}")
				for _, name := range []string{"a", "b", "c", "d"} {
					i := slices.IndexFunc(m.p.Spec.Containers, func(c corev1.Container) bool { return c.Name == name })
					x.same("has "+name, fmt.Sprint(pod.Spec().Containers().Has(name)), fmt.Sprint(i >= 0))
					if i >= 0 {
						x.same("container "+name, js(die.Release(pod.Spec().Containers().At(name))), js(m.p.Spec.Containers[i]))
					}
				}
			})
		})
	}
}

// What a die writes to an object is what it writes to it as others changed it
// since, when it's rebased on that, and its apply gives what it is, as the
// server merges it: of a typed die, and of unstructured ones, with a mold and
// without.
func TestRandomWritesOverOthers(t *testing.T) {
	types := applyconfigurations.NewTypeConverter(scheme.Scheme)
	serverApply := func(x *run, live, patch []byte) string {
		lv, err := types.ObjectToTyped(podOf(t, live), typed.AllowDuplicates)
		x.noError("the live pod", err)
		u := &unstructured.Unstructured{}
		x.noError("the apply", u.UnmarshalJSON(patch))
		pv, err := types.ObjectToTyped(u)
		x.noError("the apply", err)
		mv, err := lv.Merge(pv)
		x.noError("the apply", err)
		return canon(t, []byte(js(mv.AsValue().Unstructured())), true)
	}
	molded, err := dieunstructured.NewMolds(dieunstructured.StaticSpecs{{Version: "v1"}: []byte(podSchema)}).Blank(schema.GroupVersionKind{Version: "v1", Kind: "Pod"})
	dietesting.NoError(t, err)
	fedTo := func(blank *dieunstructured.Object, data []byte) *dieunstructured.ObjectMut {
		u := blank.DieMutable()
		dietesting.NoError(t, die.FeedJSON(u, data))
		return u
	}

	random(t, func(x *run) {
		p := randPod(x.r)
		if x.r.Intn(4) == 0 {
			// a server may hold a key twice
			for i := range p.Spec.Containers {
				if c := &p.Spec.Containers[i]; len(c.Env) > 0 && x.r.Intn(2) == 0 {
					c.Env = append(c.Env, corev1.EnvVar{Name: c.Env[0].Name, Value: "again"})
				}
			}
		}
		x.base = []byte(js(p))
		adds := x.r.Intn(2) == 0
		var writes []write
		for range 1 + x.r.Intn(4) {
			w := randWrite(x.r, adds)
			writes, x.writes = append(writes, w), append(x.writes, w.name)
		}
		others := podFed(t, x.base)
		for range x.r.Intn(4) {
			w := randWrite(x.r, false)
			x.writes = append(x.writes, "another's "+w.name)
			w.do(others)
		}
		live := die.MustReleaseJSON(others)
		write := func(d *diecorev1.PodDieMut) {
			for _, w := range writes {
				w.do(d)
			}
		}

		d := podFed(t, x.base)
		write(d)
		value, apply := die.MustReleaseJSON(d), die.MustReleaseApplyPatch(d)
		again := podFed(t, x.base)
		x.noError("feeding the apply", die.FeedApplyPatch(again, apply))
		x.same("the apply, fed and released", canon(t, die.MustReleaseApplyPatch(again), true), canon(t, apply, true))
		if adds {
			// an apply doesn't remove what another manager owns
			x.same("the apply gives", serverApply(x, x.base, apply), canon(t, value, true), string(apply))
			x.same("the apply, fed, gives", canon(t, die.MustReleaseJSON(again), true), canon(t, value, true), string(apply))
		}

		written := podFed(t, live)
		write(written)
		rebased := die.DeepCopy(d)
		x.noError("rebasing", die.Rebase(rebased, podOf(t, live)))
		over := canon(t, die.MustReleaseJSON(rebased), true)
		x.same("the die, rebased", over, canon(t, die.MustReleaseJSON(written), true), string(live))
		if adds {
			x.same("the rebased die's apply gives", serverApply(x, live, die.MustReleaseApplyPatch(rebased)), over, string(live))
		}

		for name, blank := range map[string]*dieunstructured.Object{"molded": molded, "without a mold": dieunstructured.BlankFor("v1", "Pod")} {
			u := fedTo(blank, x.base)
			write(dieunstructured.JigAsMut[*diecorev1.PodDieMut](u))
			x.same("the unstructured die "+name, canon(t, die.MustReleaseJSON(u), false), canon(t, value, false))
			if blank == molded {
				var got, want any
				dietesting.NoError(t, json.Unmarshal(die.MustReleaseApplyPatch(u), &got))
				dietesting.NoError(t, json.Unmarshal(apply, &want))
				x.same("the unstructured die's apply", js(got), js(want))
			}
			x.noError("rebasing the unstructured die", die.Rebase(u, die.Release(fedTo(blank, live))))
			x.same("the unstructured die, rebased, "+name, canon(t, die.MustReleaseJSON(u), true), over, string(live))
		}
	})
}

// A jig of all the elements of two lists writes each where it is from, in the
// order it's given.
func TestRandomWritesOfCombinedLists(t *testing.T) {
	spec := diecorev1.PodDieBlank.Spec()
	containers := jigsv1.WorkloadDieBlank.Containers()
	jig := jigs.NewJig(jigsv1.WorkloadDieBlank).
		MustClamp(diecorev1.PodDieBlank, jigs.BindAll(containers, jigs.Each(spec.InitContainers()), jigs.Each(spec.Containers()))).
		MustClampUnknownKinds(jigs.BindAll(containers, jigs.All[corev1.Container](".spec.initContainers[*]"), jigs.All[corev1.Container](".spec.containers[*]")))
	for name, blank := range map[string]func() die.MutableDie{
		"typed":        func() die.MutableDie { return diecorev1.PodDieBlank.DieMutable() },
		"unstructured": func() die.MutableDie { return dieunstructured.BlankFor("v1", "Pod").DieMutable() },
	} {
		t.Run(name, func(t *testing.T) {
			random(t, func(x *run) {
				r := x.r
				p := corev1.Pod{}
				p.APIVersion, p.Kind, p.Name = "v1", "Pod", "web"
				// a and b are init containers, and c and d containers
				for _, i := range r.Perm(2)[:r.Intn(3)] {
					p.Spec.InitContainers = append(p.Spec.InitContainers, randContainer(r, string(rune('a'+i))))
				}
				for _, i := range r.Perm(2) {
					p.Spec.Containers = append(p.Spec.Containers, randContainer(r, string(rune('c'+i))))
				}
				x.base = []byte(js(p))
				src := blank()
				dietesting.NoError(t, die.FeedJSON(src, x.base))
				w, _ := jig.MustHoldMut(src)
				list := slices.Concat(p.DeepCopy().Spec.InitContainers, p.DeepCopy().Spec.Containers)
				for range 1 + r.Intn(4) {
					if len(list) == 0 {
						return
					}
					i := r.Intn(len(list))
					n := list[i].Name
					whole := false
					switch r.Intn(4) {
					case 0:
						x.writes = append(x.writes, "image "+n)
						w.Containers().At(n).Image().Set("i:9")
						list[i].Image = "i:9"
					case 1:
						x.writes = append(x.writes, "remove "+n)
						w.Containers().Remove(n)
						list = slices.Delete(list, i, i+1)
					case 2:
						r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
						list = list[r.Intn(2):]
						x.writes = append(x.writes, "stamp "+js(list))
						die.StampValue(w, func(w *jigsv1.Workload) { w.Containers = slices.Clone(list) })
						whole = true
					case 3:
						r.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
						x.writes = append(x.writes, "replace "+js(list))
						w.Containers().Replace(jigsv1.WorkloadDieBlank.DieStamp(func(d *jigsv1.WorkloadDieMut) {
							die.StampValue(d, func(w *jigsv1.Workload) { w.Containers = slices.Clone(list) })
						}).Containers())
						whole = true
					}
					// each is in its own list still, in the order given
					var want corev1.Pod
					for _, c := range list {
						if c.Name < "c" {
							want.Spec.InitContainers = append(want.Spec.InitContainers, c)
						} else {
							want.Spec.Containers = append(want.Spec.Containers, c)
						}
					}
					got := podOf(t, die.MustReleaseJSON(src))
					x.same(fmt.Sprintf("the pod, given whole %t", whole), emptied(js([][]corev1.Container{got.Spec.InitContainers, got.Spec.Containers})),
						emptied(js([][]corev1.Container{want.Spec.InitContainers, want.Spec.Containers})))
					list = slices.Concat(want.Spec.InitContainers, want.Spec.Containers)
				}
			})
		})
	}
}

// podSchema is what a server publishes of the fields of a pod that the writes are
// of.
const podSchema = `{"components": {"schemas": {
	"io.k8s.api.core.v1.Pod": {
		"type": "object",
		"x-kubernetes-group-version-kind": [{"group": "", "version": "v1", "kind": "Pod"}],
		"properties": {
			"apiVersion": {"type": "string"}, "kind": {"type": "string"},
			"metadata": {"allOf": [{"$ref": "#/components/schemas/M"}]},
			"spec": {"allOf": [{"$ref": "#/components/schemas/S"}]},
			"status": {"type": "object", "properties": {"phase": {"type": "string"}}}
		}
	},
	"M": {"type": "object", "properties": {
		"name": {"type": "string"}, "namespace": {"type": "string"},
		"labels": {"type": "object", "additionalProperties": {"type": "string"}}}},
	"S": {"type": "object", "properties": {
		"nodeSelector": {"type": "object", "additionalProperties": {"type": "string"}, "x-kubernetes-map-type": "atomic"},
		"tolerations": {"type": "array", "x-kubernetes-list-type": "atomic", "items": {"type": "object", "properties": {"key": {"type": "string"}}}},
		"containers": {"type": "array", "x-kubernetes-list-type": "map", "x-kubernetes-list-map-keys": ["name"], "items": {"allOf": [{"$ref": "#/components/schemas/C"}]}}}},
	"C": {"type": "object", "properties": {
		"name": {"type": "string"}, "image": {"type": "string"}, "tty": {"type": "boolean"},
		"args": {"type": "array", "x-kubernetes-list-type": "atomic", "items": {"type": "string"}},
		"resources": {"type": "object", "properties": {}},
		"securityContext": {"type": "object", "properties": {"runAsUser": {"type": "integer"}}},
		"env": {"type": "array", "x-kubernetes-list-type": "map", "x-kubernetes-list-map-keys": ["name"], "items": {"type": "object", "properties": {
			"name": {"type": "string"}, "value": {"type": "string"}, "valueFrom": {"type": "object", "properties": {
				"secretKeyRef": {"type": "object", "x-kubernetes-map-type": "atomic", "properties": {"name": {"type": "string"}, "key": {"type": "string"}}}}}}}},
		"ports": {"type": "array", "x-kubernetes-list-type": "map", "x-kubernetes-list-map-keys": ["containerPort", "protocol"], "items": {"type": "object", "properties": {
			"name": {"type": "string"}, "containerPort": {"type": "integer"}, "protocol": {"type": "string", "default": "TCP"}}}}}}
}}}`
