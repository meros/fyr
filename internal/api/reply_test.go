package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Fail and Error write the bytes the routes wrote as maps: the web client and
// the fyr CLI read them.
func TestFailAndErrorBytes(t *testing.T) {
	for _, c := range []struct {
		write func(http.ResponseWriter)
		code  int
		body  string
	}{
		{func(w http.ResponseWriter) { Fail(w, 409, "no") }, 409, `{"error":"no","ok":false}` + "\n"},
		{func(w http.ResponseWriter) { Error(w, 404, "no such thread") }, 404, `{"error":"no such thread"}` + "\n"},
		{func(w http.ResponseWriter) { ShapeFail.Write(w, 400, "x") }, 400, `{"error":"x","ok":false}` + "\n"},
		{func(w http.ResponseWriter) { ShapeError.Write(w, 400, "x") }, 400, `{"error":"x"}` + "\n"},
	} {
		w := httptest.NewRecorder()
		c.write(w)
		if w.Code != c.code || w.Body.String() != c.body || w.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%d %q %q, want %d %q", w.Code, w.Header().Get("Content-Type"), w.Body, c.code, c.body)
		}
	}
}

func TestStatusOf(t *testing.T) {
	base := errors.New("busy")
	for _, c := range []struct {
		err  error
		want int
	}{
		{base, 500},
		{WithStatus(429, base), 429},
		{fmt.Errorf("search: %w", WithStatus(429, base)), 429},
		{Errorf(400, "bad %s", "x"), 400},
	} {
		if got := StatusOf(c.err); got != c.want {
			t.Errorf("%v: %d, want %d", c.err, got, c.want)
		}
	}
	if WithStatus(400, nil) != nil {
		t.Error("WithStatus(nil) must stay nil")
	}
	if !errors.Is(WithStatus(429, base), base) {
		t.Error("a StatusError unwraps to its error")
	}
}

func TestHandle(t *testing.T) {
	type req struct{ N int }
	h := Handle(64, ShapeFail, func(r *http.Request, q req) (map[string]int, error) {
		if q.N < 0 {
			return nil, Errorf(400, "n is negative")
		}
		if q.N == 0 {
			return nil, errors.New("boom")
		}
		return map[string]int{"n": q.N}, nil
	})
	for _, c := range []struct {
		body string
		code int
		want string
	}{
		{`{"N":2}`, 200, `{"n":2}`},
		{`{"N":-1}`, 400, `{"error":"n is negative","ok":false}`},
		{`{"N":0}`, 500, `{"error":"boom","ok":false}`},
		{`{`, 400, `{"ok":false,"error":"bad JSON: unexpected EOF"}`},
		{`{"N":"` + strings.Repeat("a", 100) + `"}`, 413, `{"ok":false,"error":"request body too large"}`},
	} {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/", strings.NewReader(c.body)))
		if w.Code != c.code || w.Body.String() != c.want+"\n" {
			t.Errorf("%q: %d %s, want %d %s", c.body, w.Code, w.Body, c.code, c.want)
		}
	}
}
