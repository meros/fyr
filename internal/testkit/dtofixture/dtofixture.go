// Package dtofixture writes the JSON the host sends for one endpoint to
// web/test/fixtures/dto/<name>.json, for the web contract tests
// (V0.dto-contract-fixtures).
//
// A fixture holds two values of the Go type the handler writes: "full", with
// every field filled (so every key the host can send is there), and "zero",
// the type's zero value (so a nil Go slice that arrives as null is there too).
// The web side checks at typecheck time that every key its TypeScript type
// reads is in "full", and at run time that its screen functions survive "zero"
// and "full" with any optional field removed.
//
// Write fails the test when the file on disk differs from what it wrote: a Go
// DTO change then fails CI until its fixture (and the web code that reads it)
// is committed with it.
package dtofixture

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// When is the time every time field holds.
var When = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Full returns a T with every exported field filled: strings "x", numbers 1,
// true, one element in each slice and map, every pointer set, and an any
// field {"key": "x"}. A type met again inside itself (a tree node that holds
// its children) stays zero there.
func Full[T any]() T {
	var v T
	fill(reflect.ValueOf(&v).Elem(), map[reflect.Type]bool{})
	return v
}

var (
	timeType = reflect.TypeOf(time.Time{})
	rawType  = reflect.TypeOf(json.RawMessage(nil))
)

func fill(v reflect.Value, open map[reflect.Type]bool) {
	if !v.CanSet() || open[v.Type()] {
		return
	}
	switch v.Type() {
	case timeType:
		v.Set(reflect.ValueOf(When))
		return
	case rawType:
		v.SetBytes([]byte(`{}`))
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fill(p.Elem(), open)
		v.Set(p)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fill(s.Index(0), open)
		v.Set(s)
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			fill(v.Index(i), open)
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k := reflect.New(v.Type().Key()).Elem()
		if k.Kind() == reflect.String {
			k.SetString("key")
		} else {
			fill(k, open)
		}
		e := reflect.New(v.Type().Elem()).Elem()
		fill(e, open)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Interface:
		if v.NumMethod() == 0 {
			v.Set(reflect.ValueOf(map[string]any{"key": "x"}))
		}
	case reflect.Struct:
		open[v.Type()] = true
		defer delete(open, v.Type())
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fill(v.Field(i), open)
			}
		}
	}
}

// Write writes web/test/fixtures/dto/<name>.json and fails the test when the
// committed file was different (it is rewritten: commit it). The file holds
// full and zero, and the paths in zero's type that Go may leave out
// ("optional": omitempty) or send as null ("nullable": a slice, map or
// pointer without omitempty). A path is the keys from the top joined by ".",
// with "[]" for a list's items and "*" for a map's values.
func Write(t *testing.T, name string, full, zero any) {
	t.Helper()
	sh := shape{Optional: []string{}, Nullable: []string{}}
	sh.walk(reflect.TypeOf(zero), "", map[reflect.Type]bool{})
	b, err := json.MarshalIndent(map[string]any{"full": full, "zero": zero, "optional": sh.Optional, "nullable": sh.Nullable}, "", "  ")
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	Check(t, filepath.Join(Dir(t), name+".json"), append(b, '\n'))
}

type shape struct{ Optional, Nullable []string }

var marshaler = reflect.TypeOf((*json.Marshaler)(nil)).Elem()

// walk lists the optional and nullable paths of a type, as encoding/json
// sends it.
func (sh *shape) walk(t reflect.Type, path string, open map[reflect.Type]bool) {
	if t == timeType || t == rawType || open[t] || (t.Kind() != reflect.Pointer && t.Implements(marshaler)) {
		return
	}
	switch t.Kind() {
	case reflect.Pointer:
		sh.walk(t.Elem(), path, open)
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() != reflect.Uint8 { // []byte is a base64 string
			sh.walk(t.Elem(), path+"[]", open)
		}
	case reflect.Map:
		sh.walk(t.Elem(), path+".*", open)
	case reflect.Struct:
		open[t] = true
		defer delete(open, t)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() && !f.Anonymous {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			ft := f.Type
			if f.Anonymous && name == "" { // an embedded struct's fields are the outer one's
				if ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					sh.walk(ft, path, open)
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			p := path + "." + name
			omit := strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,")
			switch {
			case omit:
				sh.Optional = append(sh.Optional, p)
			case ft.Kind() == reflect.Slice || ft.Kind() == reflect.Map || ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Interface:
				sh.Nullable = append(sh.Nullable, p)
			}
			sh.walk(ft, p, open)
		}
	}
}

// Check writes b to path and fails the test when the file held something else.
func Check(t *testing.T, path string, b []byte) {
	t.Helper()
	old, _ := os.ReadFile(path)
	if bytes.Equal(old, b) {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Errorf("%s was stale and is rewritten: commit it, and fix the web code its contract test then flags (V0.dto-contract-fixtures)", path)
}

// Dir is web/test/fixtures/dto in this checkout: from the test's folder up
// to the one with go.mod (a build with -trimpath has no source paths).
func Dir(t *testing.T) string {
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return filepath.Join(d, "web", "test", "fixtures", "dto")
		}
		up := filepath.Dir(d)
		if up == d {
			t.Fatal("no go.mod above the test's folder")
		}
		d = up
	}
}
