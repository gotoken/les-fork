package parser

import (
	"les/pkg/ast"
	"les/pkg/lexer"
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

	status Status
}

// Status reports the status determined by ParseFile.
func (f *File) Status() Status { return f.status }

// ParseFile parses src. name is used in error messages.
//
// A string literal that is not closed is accepted, as the lexer accepts it, so
// such an input is reported as Complete.
func ParseFile(name, src string) *File {
	p := NewParser(lexer.NewLexer(src))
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
