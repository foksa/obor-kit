package web

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
)

// gzipHandler compresses a response when the client accepts gzip: the page, its assets and the JSON of every route.
// The agent stream and the list feed pass through (they flush per event and are never buffered or compressed), so does
// the terminal view's WebSocket (its connection is taken over), the shown image route (its bytes are already
// compressed, or small), and a range read, which wants the stored bytes.
func gzipHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == streamPath || r.URL.Path == feedStreamPath || r.URL.Path == termPath ||
			r.URL.Path == shownImagePath || r.Header.Get("Range") != "" || !acceptsGzip(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		gw := &gzipWriter{ResponseWriter: w, gz: gzip.NewWriter(w)}
		defer gw.Close()
		next.ServeHTTP(gw, r)
	})
}

// acceptsGzip is whether the request's Accept-Encoding takes gzip (a gzip entry with a q above zero, or a wildcard one
// when gzip names no q of its own).
func acceptsGzip(r *http.Request) bool {
	wildcard := false
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		fields := strings.Split(part, ";")
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		q := 1.0
		for _, f := range fields[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(f), "=")
			if ok && strings.EqualFold(k, "q") {
				q, _ = strconv.ParseFloat(v, 64)
			}
		}
		switch name {
		case "gzip":
			return q > 0
		case "*":
			wildcard = q > 0
		}
	}
	return wildcard
}

// gzipWriter compresses the body of a response whose status has one: 1xx, 204 and 304 keep no body and no encoding.
type gzipWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	compress    bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	g.compress = code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified
	if g.compress {
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if !g.compress {
		return g.ResponseWriter.Write(b)
	}
	return g.gz.Write(b)
}

// Flush flushes the compressed bytes, then the response: a handler that flushes still reaches its client.
func (g *gzipWriter) Flush() {
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		_ = g.gz.Flush()
		f.Flush()
	}
}

// Close finishes the gzip stream; a response with no body wrote no stream at all.
func (g *gzipWriter) Close() error {
	if !g.compress {
		return nil
	}
	return g.gz.Close()
}
