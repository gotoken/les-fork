package parser

import (
	"les/pkg/ast"
	"les/pkg/lexer"
	"les/pkg/source"
)

// Status says whether a parsed source is ready to be evaluated.
type Status uint8

const (
	Complete   Status = iota // no errors, nothing left open
	Open                     // no errors, but the input ends inside a block that may be continued
	Incomplete               // more input is needed
	Invalid                  // syntax errors that more input cannot fix
)

// File is one parsed source.
type File struct {
	Name, Source string
	Program      *ast.Program
	Diagnostics  []Diagnostic // empty if there are no syntax errors
	Ranges       *Ranges      // nil unless parsed by ParseFileRanges

	status Status
}

// Status reports the status determined by ParseFile.
func (f *File) Status() Status { return f.status }

// ParseFile parses src. name is used in error messages.
//
// A string literal that is not closed is accepted, as the lexer accepts it, so
// such an input is reported as Complete.
func ParseFile(name, src string) *File {
	return parseFile(NewParser(lexer.NewLexer(src)), name, src)
}

// ParseFileRanges is ParseFile that also records the source extent of nodes.
func ParseFileRanges(name, src string) *File {
	l := lexer.NewLexerWithOptions(src, lexer.Options{Tokens: true})
	p := &Parser{l: l, rt: newRangeTracker(), curIdx: -2}
	p.nextToken()
	p.nextToken()
	f := parseFile(p, name, src)
	f.Ranges = p.rt.finish(f.Program, &metadata{File: source.NewFile(name, src), Tokens: l.Metadata().Tokens})
	return f
}

func parseFile(p *Parser, name, src string) *File {
	p.SetFilename(name)
	f := &File{Name: name, Source: src, Program: p.ParseProgram(), Diagnostics: p.Diagnostics()}
	switch {
	case p.Incomplete():
		f.status = Incomplete
	case len(f.Diagnostics) > 0:
		f.status = Invalid
	case p.OpenBlock():
		f.status = Open
	}
	return f
}
