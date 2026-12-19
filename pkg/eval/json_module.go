package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"les/pkg/types"
)

const maxJSONDepth = 1024

// initJsonModule registers the built-in json module.
func (ev *Evaluator) initJsonModule() {
	modType := types.NewBuiltinModuleType("json")
	exports := make(map[string]Value)

	exports["Parse"] = &BuiltinFunc{
		Name:     "Parse",
		FuncType: modType.Exports["Parse"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Parse expects 1 argument, got %d", len(args))
			}
			s, err := expectStringArg(args, 0, "Parse")
			if err != nil {
				return nil, err
			}
			dec := json.NewDecoder(strings.NewReader(s))
			dec.UseNumber()
			val, err := decodeJSONValue(dec, 0)
			if err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			if tok, err := dec.Token(); err != io.EOF {
				if err != nil {
					return ev.newErrorValue(fmt.Sprintf("invalid trailing JSON content: %v", err)), nil
				}
				return ev.newErrorValue(fmt.Sprintf("unexpected trailing JSON token: %v", tok)), nil
			}
			return val, nil
		},
	}

	exports["Stringify"] = &BuiltinFunc{
		Name:     "Stringify",
		FuncType: modType.Exports["Stringify"].(*types.FuncType),
		Fn: func(args []Value) (Value, error) {
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("Stringify expects 1 or 2 arguments, got %d", len(args))
			}
			indent := ""
			if len(args) == 2 {
				iv := Force(args[1])
				switch x := iv.(type) {
				case StringValue:
					s := string(x)
					if len(s) > 64 {
						return ev.newErrorValue(fmt.Sprintf("Stringify indent length exceeds maximum (64): %d", len(s))), nil
					}
					for i := 0; i < len(s); i++ {
						if s[i] != ' ' && s[i] != '\t' {
							return ev.newErrorValue(fmt.Sprintf("Stringify indent string must contain only spaces or tabs, got %q", s)), nil
						}
					}
					indent = s
				case IntValue:
					n, ok := x.ToInt()
					if !ok || n < 0 || n > 64 {
						return ev.newErrorValue(fmt.Sprintf("Stringify indent count out of range (0..64): %s", x.String())), nil
					}
					indent = strings.Repeat(" ", n)
				default:
					return nil, fmt.Errorf("Stringify indent argument must be String or Int, got %s", typeNameOf(iv))
				}
			}
			var buf bytes.Buffer
			if err := encodeJSONValue(&buf, Force(args[0]), indent, 0, make(map[any]bool)); err != nil {
				return ev.newErrorValue(err.Error()), nil
			}
			return StringValue(buf.String()), nil
		},
	}

	ev.builtinsEnv.RegisterModule(&ModuleValue{
		Name:    "json",
		Exports: exports,
	})
}

func decodeJSONValue(dec *json.Decoder, depth int) (Value, error) {
	if depth > maxJSONDepth {
		return nil, fmt.Errorf("JSON nesting depth exceeded (%d)", maxJSONDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return decodeJSONToken(dec, tok, depth)
}

func decodeJSONToken(dec *json.Decoder, tok json.Token, depth int) (Value, error) {
	if tok == nil {
		return NilValue{}, nil
	}
	switch v := tok.(type) {
	case bool:
		return BoolValue(v), nil
	case string:
		return StringValue(v), nil
	case json.Number:
		raw := string(v)
		if strings.ContainsAny(raw, ".eE") {
			f, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, fmt.Errorf("invalid JSON number %q", raw)
			}
			return FloatValue(f), nil
		}
		iv, err := parseStrictInt(raw, 10)
		if err != nil {
			return nil, fmt.Errorf("invalid JSON integer %q: %w", raw, err)
		}
		return iv, nil
	case json.Delim:
		switch v {
		case '[':
			var elems []Value
			for dec.More() {
				elem, err := decodeJSONValue(dec, depth+1)
				if err != nil {
					return nil, err
				}
				elems = append(elems, elem)
			}
			endTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if endDelim, ok := endTok.(json.Delim); !ok || endDelim != ']' {
				return nil, fmt.Errorf("expected ']', got %v", endTok)
			}
			if elems == nil {
				elems = []Value{}
			}
			return &TupleValue{Elements: elems}, nil
		case '{':
			entries := make(map[DictKey]Value)
			kv := make(map[DictKey]Value)
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				keyStr, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("expected string key in JSON object, got %v", keyTok)
				}
				val, err := decodeJSONValue(dec, depth+1)
				if err != nil {
					return nil, err
				}
				kVal := StringValue(keyStr)
				dk := MakeDictKey(kVal)
				entries[dk] = val
				kv[dk] = kVal
			}
			endTok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if endDelim, ok := endTok.(json.Delim); !ok || endDelim != '}' {
				return nil, fmt.Errorf("expected '}', got %v", endTok)
			}
			return NewDictValue(entries, kv), nil
		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %q", v)
		}
	default:
		return nil, fmt.Errorf("unexpected JSON token %v", tok)
	}
}

func writeJSONString(buf *bytes.Buffer, s string) error {
	var tmp bytes.Buffer
	enc := json.NewEncoder(&tmp)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return err
	}
	b := tmp.Bytes()
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	buf.Write(b)
	return nil
}

func writeJSONIndent(buf *bytes.Buffer, indent string, depth int) {
	buf.WriteByte('\n')
	for i := 0; i < depth; i++ {
		buf.WriteString(indent)
	}
}

func encodeJSONValue(buf *bytes.Buffer, val Value, indent string, depth int, visited map[any]bool) error {
	if depth > maxJSONDepth {
		return fmt.Errorf("JSON nesting depth exceeded (%d)", maxJSONDepth)
	}
	switch v := val.(type) {
	case NilValue:
		buf.WriteString("null")
		return nil
	case BoolValue:
		if v {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case IntValue:
		buf.WriteString(v.String())
		return nil
	case FloatValue:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("cannot encode non-finite float %v as JSON", f)
		}
		buf.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
		return nil
	case StringValue:
		return writeJSONString(buf, string(v))
	case *TupleValue:
		if v.IsVariadic {
			return fmt.Errorf("cannot encode infinite tuple as JSON")
		}
		if visited[v] {
			return fmt.Errorf("cannot encode cyclic tuple as JSON")
		}
		visited[v] = true
		defer delete(visited, v)
		buf.WriteByte('[')
		for i, el := range v.Elements {
			if i > 0 {
				buf.WriteByte(',')
			}
			if indent != "" {
				writeJSONIndent(buf, indent, depth+1)
			}
			if err := encodeJSONValue(buf, Force(el), indent, depth+1, visited); err != nil {
				return err
			}
		}
		if indent != "" && len(v.Elements) > 0 {
			writeJSONIndent(buf, indent, depth)
		}
		buf.WriteByte(']')
		return nil
	case *DictValue:
		if visited[v] {
			return fmt.Errorf("cannot encode cyclic dict as JSON")
		}
		visited[v] = true
		defer delete(visited, v)
		keys := sortedDictKeys(v.Entries)
		buf.WriteByte('{')
		for i, dk := range keys {
			if dk.Type != "String" {
				return fmt.Errorf("JSON object keys must be String, got %s", dk.Type)
			}
			if i > 0 {
				buf.WriteByte(',')
			}
			if indent != "" {
				writeJSONIndent(buf, indent, depth+1)
			}
			keyStr := dk.Key
			if origK, ok := v.KeyValues[dk]; ok {
				if sk, ok := origK.(StringValue); ok {
					keyStr = string(sk)
				}
			}
			if err := writeJSONString(buf, keyStr); err != nil {
				return err
			}
			buf.WriteByte(':')
			if indent != "" {
				buf.WriteByte(' ')
			}
			if err := encodeJSONValue(buf, Force(v.Entries[dk]), indent, depth+1, visited); err != nil {
				return err
			}
		}
		if indent != "" && len(keys) > 0 {
			writeJSONIndent(buf, indent, depth)
		}
		buf.WriteByte('}')
		return nil
	default:
		return fmt.Errorf("cannot encode value of type %s as JSON", typeNameOf(val))
	}
}
