package types

import (
	"fmt"
	"strings"
)

// expansionCheck looks for type arguments of the generic struct or interface
// decl that grow without end. It is given the types of its fields, including
// embedded structs, or of its methods. It reports them if the type parameters
// of decl flow back to themselves through the instances of decl written in
// those types, and grow on the way. (See Kennedy and Pierce, "On Decidability
// of Nominal Subtyping with Variance", 2007.) Other declarations can be left
// out: they are declared before decl, so they cannot mention it. The methods of
// a struct can be left out too: their types are expanded when used.
//
// Substitute also binds the names that another generic type written without
// arguments, or a method's own type parameter, happen to share with decl. The
// check does not follow these, so it accepts a few declarations that need
// endlessly many instances: programs that only declare them run.
type expansionCheck struct {
	decl   Type
	params []TypeParamDef
	// flows[i][j]: parameter i reaches the argument for parameter j.
	flows   [][]bool
	grows   []growth
	visited map[Type]bool
	// hidden names the type parameters of the methods being visited.
	hidden map[string]int
}

// A growth is an instance used whose argument for parameter to holds parameter
// from inside a larger type.
type growth struct {
	from, to int
	used     Type
}

func newExpansionCheck(decl Type, params []TypeParamDef) *expansionCheck {
	c := &expansionCheck{decl: decl, params: params, flows: make([][]bool, len(params)), visited: make(map[Type]bool), hidden: make(map[string]int)}
	for i := range c.flows {
		c.flows[i] = make([]bool, len(params))
	}
	return c
}

// add takes the type of one more member. Once the members added so far need
// endlessly many instances of the declaration, it returns an instance that
// takes part.
func (c *expansionCheck) add(member Type) (used Type) {
	if len(c.params) == 0 {
		return nil
	}
	c.visit(member)
	for k := range c.flows {
		for i := range c.flows {
			for j := range c.flows {
				c.flows[i][j] = c.flows[i][j] || c.flows[i][k] && c.flows[k][j]
			}
		}
	}
	for _, g := range c.grows {
		if g.from == g.to || c.flows[g.to][g.from] {
			return g.used
		}
	}
	return nil
}

func (c *expansionCheck) visit(t Type) {
	if t == nil || c.visited[t] {
		return
	}
	c.visited[t] = true
	if decl, args := genericUse(t); decl == c.decl {
		// Substitute leaves self as it is unless all its parameters are bound.
		self := c.decl
		for _, tp := range c.params {
			if c.hidden[tp.Name] > 0 {
				self = nil
			}
		}
		for j, arg := range args {
			for i, tp := range c.params {
				if c.hidden[tp.Name] > 0 {
					continue
				}
				found, inside := findParam(arg, tp.Name, self)
				if !found {
					continue
				}
				c.flows[i][j] = true
				if inside {
					c.grows = append(c.grows, growth{i, j, t})
				}
			}
		}
	}
	// A method's own type parameter hides one of the declaration. What is seen
	// under it is visited again elsewhere.
	if fn, ok := t.(*FuncType); ok && len(fn.TypeParams) > 0 {
		outer := c.visited
		c.visited = make(map[Type]bool)
		defer func() { c.visited = outer }()
		for _, tp := range fn.TypeParams {
			c.hidden[tp.Name]++
			defer func() { c.hidden[tp.Name]-- }()
		}
	}
	for _, part := range writtenParts(t) {
		c.visit(part)
	}
}

// genericUse returns the declaration and the type arguments of t, a generic
// struct or interface. Without arguments the declaration's own parameters
// stand for them, as in Substitute.
func genericUse(t Type) (Type, []Type) {
	var decl Type
	var params []TypeParamDef
	var args []Type
	switch typ := t.(type) {
	case *StructType:
		decl, params, args = typ, typ.TypeParams, typ.TypeArgs
		if typ.GenericOrigin != nil {
			decl = typ.GenericOrigin
		}
	case *InterfaceType:
		decl, params, args = typ, typ.TypeParams, typ.TypeArgs
		if typ.GenericOrigin != nil {
			decl = typ.GenericOrigin
		}
	}
	if len(args) == 0 {
		for _, tp := range params {
			args = append(args, &TypeParamType{Name: tp.Name})
		}
	}
	return decl, args
}

// findParam reports whether t contains the type parameter name, and whether it
// does so inside a larger type. A union does not count as larger, because equal
// members are merged. The declaration self written without arguments contains
// its own parameters; another one contains none.
func findParam(t Type, name string, self Type) (found, inside bool) {
	visited := make(map[Type]bool)
	var visit func(t Type, nested bool)
	visit = func(t Type, nested bool) {
		if t == nil || inside || visited[t] {
			return
		}
		if tp, ok := t.(*TypeParamType); ok {
			if tp.Name == name {
				found, inside = true, nested
			}
			return
		}
		visited[t] = true
		parts := writtenParts(t)
		if decl, args := genericUse(t); len(args) > 0 && decl == self {
			parts = args
		}
		_, isUnion := t.(*UnionType)
		for _, part := range parts {
			visit(part, nested || !isUnion)
		}
	}
	visit(t, false)
	return found, inside
}

// endlessMessage describes what expansionCheck found in the declaration name.
func endlessMessage(kind, name string, params []TypeParamDef, memberKind, member string, used Type) string {
	names := make([]string, len(params))
	for i, tp := range params {
		names[i] = tp.Name
	}
	return fmt.Sprintf("type arguments of %s '%s[%s]' grow without end: %s '%s' uses '%s'",
		kind, name, strings.Join(names, ", "), memberKind, member, used)
}
