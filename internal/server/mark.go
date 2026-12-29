package server

import (
	"net/http"
	"strconv"

	"github.com/meros/fyr/internal/stream"
)

// V0.live-copy-own-write: a front answers reads of this host's state from its
// own copy, which the stream feeds. The answer to a write can overtake the
// write's frames, so it carries a mark that the stream carries after them.

// markWrites puts a mark on the answer to every write.
func (s *Server) markWrites(next http.Handler) http.Handler {
	if s.Engine == nil { // tests only
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w = &markWriter{ResponseWriter: w, mark: s.Engine.Hub.Mark}
		}
		next.ServeHTTP(w, r)
	})
}

// markWriter takes the mark when the answer begins: the write is done then, and
// its frames are sent.
type markWriter struct {
	http.ResponseWriter
	mark  func() int64
	begun bool
}

func (w *markWriter) begin() {
	if !w.begun {
		w.begun = true
		w.Header().Set(stream.MarkHeader, strconv.FormatInt(w.mark(), 10))
	}
}

func (w *markWriter) WriteHeader(code int) {
	w.begin()
	w.ResponseWriter.WriteHeader(code)
}

func (w *markWriter) Write(b []byte) (int, error) {
	w.begin()
	return w.ResponseWriter.Write(b)
}

func (w *markWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
