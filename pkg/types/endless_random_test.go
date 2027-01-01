package types

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// expansionGen writes random members of one of the declarations, which mention
// it and the earlier ones, as Les declarations can. The declarations are left
// without members, so that Substitute only shows which instances are mentioned.
type expansionGen struct {
	r     *rand.Rand
	decls []Type
	arity []int
	// Forms that the check does not follow: see expansionCheck.
	bare, shadow bool
}

func (g *expansionGen) params(n int) []Type {
	params := make([]Type, n)
	for i := range params {
		params[i] = &TypeParamType{Name: fmt.Sprintf("T%d", i)}
	}
	return params
}

func (g *expansionGen) typ(depth int) Type {
	self := len(g.decls) - 1
	if depth == 0 || g.r.Intn(3) == 0 {
		switch k := g.r.Intn(12); {
		case k < 8:
			return g.params(3)[g.r.Intn(g.arity[self])]
		case k == 8 && g.r.Intn(2) == 0:
			// A declaration written without arguments, or Self in a struct.
			d := g.r.Intn(len(g.decls))
			g.bare = g.bare || d != self
			return g.decls[d]
		}
		return []Type{TypeInt, TypeString, TypeBool}[g.r.Intn(3)]
	}
	sub := func() Type { return g.typ(depth - 1) }
	switch g.r.Intn(9) {
	case 0:
		return &TupleType{Elems: []Type{sub(), sub()}}
	case 1:
		return &TupleType{Elems: []Type{sub()}, IsVariadic: true}
	case 2:
		return NewUnionType(sub(), sub())
	case 3:
		return &DictType{Key: sub(), Value: sub()}
	case 4:
		return &FuncType{Arg: &TupleType{Elems: []Type{sub()}}, Ret: sub()}
	}
	// Mostly the declaration itself, the only one that can make it endless.
	d := self
	if g.r.Intn(3) == 0 {
		d = g.r.Intn(len(g.decls))
	}
	args := make([]Type, g.arity[d])
	for i := range args {
		args[i] = sub()
	}
	if st, ok := g.decls[d].(*StructType); ok {
		return InstantiateStruct(st, args)
	}
	return InstantiateInterface(g.decls[d].(*InterfaceType), args)
}

// method writes the signature of an interface method, which may have a block
// parameter and type parameters with a constraint or a default.
func (g *expansionGen) method() Type {
	f := &FuncType{Arg: &TupleType{Elems: []Type{g.typ(1)}, IsVariadic: g.r.Intn(4) == 0}, Ret: g.typ(3)}
	if g.r.Intn(4) == 0 {
		f.BlockParam = &FuncType{Arg: &TupleType{Elems: []Type{g.typ(2)}}, Ret: g.typ(1)}
	}
	if g.r.Intn(4) == 0 {
		name := []string{"U", "T0", "T1"}[g.r.Intn(3)]
		g.shadow = g.shadow || name != "U"
		tp := TypeParamDef{Name: name}
		if g.r.Intn(2) == 0 {
			tp.Constraint = g.typ(2)
		} else {
			tp.Default = g.typ(2)
		}
		f.TypeParams = []TypeParamDef{tp}
	}
	return f
}

// closes reports whether the instances of the last declaration that Substitute
// reaches from its members are finite in number. One that is larger than
// maxSize, or more than limit of them, count as endless.
func (g *expansionGen) closes(members []Type, maxSize float64, limit int) bool {
	self := len(g.decls) - 1
	start := make([]Type, g.arity[self])
	for i := range start {
		start[i] = PrimType("Arg" + strconv.Itoa(i))
	}
	seen := map[string]bool{instCacheKey(start): true}
	queue := [][]Type{start}
	tooLarge := false
	var visit func(Type)
	visit = func(t Type) {
		if decl, args := genericUse(t); decl == g.decls[self] {
			if typeArgsSize(args) > maxSize {
				tooLarge = true
				return
			}
			if k := instCacheKey(args); !seen[k] {
				seen[k] = true
				queue = append(queue, args)
			}
		}
		for _, part := range writtenParts(t) {
			visit(part)
		}
	}
	for len(queue) > 0 && !tooLarge && len(seen) <= limit {
		bindings := make(map[string]Type)
		for i, arg := range queue[0] {
			bindings[fmt.Sprintf("T%d", i)] = arg
		}
		queue = queue[1:]
		for _, m := range members {
			visit(Substitute(m, bindings))
		}
	}
	return !tooLarge && len(seen) <= limit
}

// The check agrees with listing the instances that Substitute produces, on
// random declarations. It may accept an endless one only for the forms that it
// does not follow, and never rejects a finite one.
func TestExpansionCheckRandom(t *testing.T) {
	seed, rounds := int64(1), 500
	if s := os.Getenv("LES_TEST_SEED"); s != "" {
		seed, _ = strconv.ParseInt(s, 10, 64)
		rounds = 30000
	}
	r := rand.New(rand.NewSource(seed))
	finite, endless, missed := 0, 0, 0
	for round := 0; round < rounds; round++ {
		g := &expansionGen{r: r}
		for i, n := 0, 1+r.Intn(3); i < n; i++ {
			g.arity = append(g.arity, 1+r.Intn(3))
			var params []TypeParamDef
			for _, p := range g.params(g.arity[i]) {
				params = append(params, TypeParamDef{Name: p.String()})
			}
			name := fmt.Sprintf("D%d", i)
			iface := r.Intn(3) == 0
			if iface {
				g.decls = append(g.decls, &InterfaceType{Name: name, TypeParams: params})
			} else {
				g.decls = append(g.decls, &StructType{Name: name, TypeParams: params})
			}
			g.bare, g.shadow = false, false
			check := newExpansionCheck(g.decls[i], params)
			var members []Type
			rejected := false
			for k, count := 0, 1+r.Intn(3); k < count && !rejected; k++ {
				var m Type
				if iface {
					m = g.method()
				} else {
					m = g.typ(1 + r.Intn(3))
				}
				members = append(members, m)
				rejected = check.add(m) != nil
			}
			isFinite := g.closes(members, 60, 500)
			if !isFinite && !rejected && !g.bare && !g.shadow {
				// Unions of several parameters make large finite sets.
				isFinite = g.closes(members, 200, 50000)
			}
			switch {
			case isFinite && !rejected:
				finite++
				continue
			case !isFinite && rejected:
				endless++
			case !isFinite && (g.bare || g.shadow):
				missed++
			default:
				written := make([]string, len(members))
				for k, m := range members {
					written[k] = m.String()
				}
				slices.Sort(written)
				t.Fatalf("seed %d round %d: D%d%v finite=%v, rejected=%v: %s", seed, round, i, g.arity, isFinite, rejected, strings.Join(written, "; "))
			}
			break // later declarations would have to cope with this one
		}
	}
	t.Logf("%d finite, %d endless, %d endless and accepted", finite, endless, missed)
	if finite < rounds/2 || endless < rounds/10 {
		t.Fatalf("too few of one kind")
	}
}
