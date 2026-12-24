package eval

// The property tests must be able to fail: with any one exclusion rule removed,
// or with the Les == operator as key equality, some check has to notice.

import (
	"math"
	"testing"
)

func TestDictSharingSensitivity(t *testing.T) {
	programs := func(mode int) []string {
		var broken []string
		for _, name := range []string{"cyclic", "embed", "generic", "init"} {
			useKeyMode(t, dictKeyString, 0)
			want, err := runLesWithVars(nil, shareDriftPrograms[name])
			if err != nil {
				t.Fatal(err)
			}
			dictKeyMode = mode
			if got, err := runLesWithVars(nil, shareDriftPrograms[name]); err != nil || got != want {
				broken = append(broken, name)
			}
		}
		return broken
	}
	ring := func(mode int) bool {
		useKeyMode(t, mode, 0)
		x, y := shareRing(func(v Value) Value { return v })
		for _, v := range []Value{x, y} {
			k := mustKey(t, v)
			dictKeyMode = dictKeyString
			want := MakeDictKey(v)
			dictKeyMode = mode
			if keyText(k) != want.Key {
				return true
			}
		}
		return false
	}
	nan := func(mode int) bool {
		useKeyMode(t, mode, 0)
		mk := func() Value { return &TupleValue{Elements: []Value{FloatValue(math.NaN())}} }
		a, b := mustKey(t, mk()), mustKey(t, mk())
		return !equalKeys(a.Key, a.node, b.Key, b.node)
	}
	twice := func(mode int) []string {
		var broken []string
		for _, name := range []string{"cycle", "generic", "init"} {
			useKeyMode(t, dictKeyString, 0)
			want := MakeDictKey(shareTwice[name]())
			dictKeyMode = mode
			if keyText(mustKey(t, shareTwice[name]())) != want.Key {
				broken = append(broken, name)
			}
		}
		return broken
	}
	for _, knob := range []struct {
		name string
		flag *bool
	}{
		{"cycle markers", &dictKeyShareCyclic},
		{"generic structs", &dictKeyShareGeneric},
		{"structs in init", &dictKeyShareInitializing},
		{"== comparison", &dictKeyCompareByValue},
	} {
		for _, m := range shareModes[1:] {
			*knob.flag = true
			t.Cleanup(func() { *knob.flag = false })
			p, w, r, n := programs(m.mode), twice(m.mode), ring(m.mode), nan(m.mode)
			*knob.flag = false
			t.Logf("%s, %s: programs=%v twice=%v ring=%v nan=%v", knob.name, m.name, p, w, r, n)
			if len(p) == 0 && len(w) == 0 && !r && !n {
				t.Errorf("removing %q goes unnoticed in %s mode", knob.name, m.name)
			}
		}
	}
}
