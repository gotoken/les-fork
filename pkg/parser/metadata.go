package parser

import (
	"les/pkg/lexer"
	"les/pkg/source"
)

// metadata is the token information from which node ranges are computed.
type metadata struct {
	File   *source.File
	Tokens []lexer.TokenSpan
}
