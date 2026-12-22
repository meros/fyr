package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// Typed declares a tool whose arguments are the struct A: the input schema
// is derived from A's fields and the arguments are decoded into an A with
// encoding/json before fn runs.
//
// A field's tags say what the schema holds:
//
//	json:"name,omitempty"  the property's name ("-" leaves the field out)
//	desc:"..."             its description
//	enum:"a|b|c"           the values it takes (or the Enum option)
//	                       (desc may also come from the Describe option)
//	minItems:"1"           an array's bounds
//	maxItems:"4"
//	mcp:"required"         listed in required, in field order
//	mcp:"hidden"           decoded but not listed: a key the tool refuses with a hint
//	mcp:"raw"              a top-level string kept as sent (others are trimmed)
//
// Go types map to JSON Schema types: string, bool (boolean), int (integer),
// float64 (number), a slice (array with items), a struct (object with its
// own properties), and map[string]any, json.RawMessage or any (an object
// with no properties). A pointer is its element, nil when the key is absent.
//
// Decoding is lenient as the hand-read arguments were: a value of the wrong
// type leaves its field zero instead of failing the call.
func Typed[A any](name, desc string, fn func(ctx context.Context, thread string, a A) (string, error), opts ...Option) Tool {
	var o options
	for _, f := range opts {
		f(&o)
	}
	var zero A
	t := reflect.TypeOf(zero)
	if t.Kind() != reflect.Struct {
		panic("mcp.Typed " + name + ": arguments must be a struct")
	}
	schema := objectSchema(name, t, "", &o)
	for p := range o.enums {
		if !o.used[p] {
			panic(fmt.Sprintf("mcp.Typed %s: Enum names no property %q", name, p))
		}
	}
	for p := range o.descs {
		if !o.used[p] {
			panic(fmt.Sprintf("mcp.Typed %s: Describe names no property %q", name, p))
		}
	}
	return Tool{Name: name, Description: desc, Schema: schema,
		Call: func(ctx context.Context, thread string, args map[string]any) (string, error) {
			a, err := Decode[A](args)
			if err != nil {
				return "", err
			}
			return fn(ctx, thread, a)
		}}
}

// Option sets what a struct tag cannot hold.
type Option func(*options)

type options struct {
	enums map[string][]string
	descs map[string]string
	used  map[string]bool
}

// Describe gives the property at path its description, for words a struct
// tag cannot hold well (quotes, backquotes, a constant).
func Describe(path, text string) Option {
	return func(o *options) {
		if o.descs == nil {
			o.descs = map[string]string{}
		}
		o.descs[path] = text
	}
}

// Enum gives the property at path (dotted property names, arrays
// transparent: "brief.risk", "conditions.status") the values it takes, for
// values a program computes.
func Enum[S ~string](path string, values ...S) Option {
	return func(o *options) {
		if o.enums == nil {
			o.enums = map[string][]string{}
		}
		vs := make([]string, len(values))
		for i, v := range values {
			vs[i] = string(v)
		}
		o.enums[path] = vs
	}
}

// Decode reads args into an A as Typed does: top-level strings trimmed
// unless tagged raw, a value of the wrong type left zero.
func Decode[A any](args map[string]any) (A, error) {
	var a A
	b, err := json.Marshal(args)
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(b, &a); err != nil {
		var te *json.UnmarshalTypeError
		if !errors.As(err, &te) {
			return a, err
		}
	}
	v := reflect.ValueOf(&a).Elem()
	trimStrings(v)
	return a, nil
}

func trimStrings(v reflect.Value) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() || hasFlag(f, "raw") {
			continue
		}
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			trimStrings(v.Field(i))
			continue
		}
		fv := v.Field(i)
		if fv.Kind() == reflect.Pointer && !fv.IsNil() {
			fv = fv.Elem()
		}
		if fv.Kind() == reflect.String {
			fv.SetString(strings.TrimSpace(fv.String()))
		}
	}
}

func hasFlag(f reflect.StructField, flag string) bool {
	for _, x := range strings.Split(f.Tag.Get("mcp"), ",") {
		if x == flag {
			return true
		}
	}
	return false
}

var (
	rawMessage = reflect.TypeOf(json.RawMessage{})
	anyType    = reflect.TypeOf((*any)(nil)).Elem()
)

// objectSchema is the object schema of struct t. "required" is left out
// when empty: null is not valid JSON Schema, and the CLI drops every tool
// of a server when one schema is invalid.
func objectSchema(tool string, t reflect.Type, prefix string, o *options) map[string]any {
	props := map[string]any{}
	var required []string
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			jn, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if jn == "-" || hasFlag(f, "hidden") {
				continue
			}
			if f.Anonymous && jn == "" && f.Type.Kind() == reflect.Struct {
				walk(f.Type)
				continue
			}
			if jn == "" {
				jn = f.Name
			}
			path := prefix + jn
			p := typeSchema(tool, f.Type, path, o)
			if d, ok := f.Tag.Lookup("desc"); ok {
				p["description"] = d
			}
			if e := f.Tag.Get("enum"); e != "" {
				p["enum"] = strings.Split(e, "|")
			}
			if o.used == nil {
				o.used = map[string]bool{}
			}
			if e, ok := o.enums[path]; ok {
				p["enum"] = e
				o.used[path] = true
			}
			if d, ok := o.descs[path]; ok {
				p["description"] = d
				o.used[path] = true
			}
			for _, k := range []string{"minItems", "maxItems"} {
				if s := f.Tag.Get(k); s != "" {
					n, err := strconv.Atoi(s)
					if err != nil {
						panic(fmt.Sprintf("mcp.Typed %s: %s of %s: %v", tool, k, path, err))
					}
					p[k] = n
				}
			}
			props[jn] = p
			if hasFlag(f, "required") {
				required = append(required, jn)
			}
		}
	}
	walk(t)
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func typeSchema(tool string, t reflect.Type, path string, o *options) map[string]any {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == rawMessage || t == anyType {
		return map[string]any{"type": "object"}
	}
	switch t.Kind() {
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64, reflect.Int32:
		return map[string]any{"type": "integer"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": typeSchema(tool, t.Elem(), path, o)}
	case reflect.Map:
		return map[string]any{"type": "object"}
	case reflect.Struct:
		return objectSchema(tool, t, path+".", o)
	}
	panic(fmt.Sprintf("mcp.Typed %s: %s has type %s, which has no schema", tool, path, t))
}
