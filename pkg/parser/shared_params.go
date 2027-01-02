package parser

import (
	"slices"
	"strings"

	"les/pkg/ast"
	"les/pkg/lexer"
)

// sharedParams finds the type parameters that a generic struct or interface
// written without type arguments can take from the scope. It does so by name,
// so these parameters cannot get another name in the type checker.
type sharedParams struct {
	// uses holds the names in the program that no type arguments follow.
	uses    []string
	types   []*genericDecl
	lists   []paramList
	imports int
}

// genericDecl is a struct or interface; its source has the names uses[from:to].
type genericDecl struct {
	name     string
	params   []ast.TypeParam
	from, to int
	own      bool // its name is written without arguments in there
}

// paramList is a type parameter list; len(uses) was at when it ended.
type paramList struct {
	params []ast.TypeParam
	at     int
}

// see notes the token tok, which follows prev and comes before next.
func (s *sharedParams) see(prev, tok, next lexer.Token) {
	if tok.Type != lexer.TokenIdent {
		return
	}
	switch next.Type {
	case lexer.TokenLBracket, lexer.TokenLParen, lexer.TokenColonColon:
		return
	}
	name := tok.Literal
	if prev.Type == lexer.TokenColonColon {
		name = "::" + name
	}
	s.uses = append(s.uses, name)
}

// open notes the start of a struct or interface and returns what notes its end.
func (s *sharedParams) open(name string, params []ast.TypeParam) func() {
	d := &genericDecl{name: name, params: params, from: len(s.uses)}
	if n := len(s.lists); len(params) > 0 && n > 0 {
		d.from = s.lists[n-1].at
	}
	s.types = append(s.types, d)
	n := len(s.types)
	return func() {
		// A type declared in here can take this one out of its declaration, as
		// a value of it. Its own name then counts as it does anywhere else.
		if d.to = len(s.uses); len(s.types) > n {
			d.to = d.from
		}
	}
}

// constraint notes a constraint. For a built-in interface the type checker sees to
// it that it takes no other parameter.
func (s *sharedParams) constraint(name string) {
	if n := len(s.uses); n > 0 && s.uses[n-1] == name && ast.ComparesWithSelf(name) {
		s.uses = s.uses[:n-1]
	}
}

// mark shares the type parameters of prog that a generic type without arguments
// can take. It can take those of the same name in the whole program, since types
// spread from one declaration to others. Where it is named inside its own
// declaration, only the parameters declared there count: elsewhere it has got
// arguments.
func (s *sharedParams) mark(prog *ast.Program) {
	types := map[string][]*genericDecl{"Indexable": {{params: []ast.TypeParam{{Name: "K"}, {Name: "V"}}}}}
	for _, d := range s.types {
		types[d.name] = append(types[d.name], d)
	}
	for _, l := range s.lists {
		prog.ParamLists = append(prog.ParamLists, l.params)
	}
	share := func(params []ast.TypeParam) {
		for _, tp := range params {
			prog.Share(tp.Name)
		}
	}
	for at, name := range s.uses {
		if strings.HasPrefix(name, "::") {
			prog.BareImports = append(prog.BareImports, name[2:])
		}
		if ast.ComparesWithSelf(name) {
			prog.Share("T")
		}
		for _, d := range types[name] {
			if d.from <= at && at < d.to {
				d.own = true
			} else {
				share(d.params)
			}
		}
	}
	// The checker learns what a module shares when it gets to its import. After
	// an import inside a block that can be too late, as parameters have their
	// names by then, so such a program has no renamed parameter at all.
	topImports := 0
	for _, stmt := range prog.Body {
		if _, ok := stmt.(*ast.ImportStmt); ok {
			topImports++
		}
	}
	if s.imports > topImports {
		for _, l := range s.lists {
			share(l.params)
		}
	}
	for _, d := range s.types {
		if !d.own || len(d.params) == 0 {
			continue
		}
		for _, l := range s.lists {
			inside := d.from <= l.at && l.at < d.to && len(l.params) > 0 && &l.params[0] != &d.params[0]
			if inside && slices.ContainsFunc(l.params, func(tp ast.TypeParam) bool {
				return slices.ContainsFunc(d.params, func(own ast.TypeParam) bool { return own.Name == tp.Name })
			}) {
				share(l.params)
			}
		}
	}
}
