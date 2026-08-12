package middleware

import (
	"compress/gzip"
	"net/http"
	"strings"
)

type responseCompressedWriter struct {
	http.ResponseWriter
	gw      *gzip.Writer
	checked bool
	enabled bool
}

func (w *responseCompressedWriter) init() {
	if w.checked {
		return
	}
	w.checked = true
	w.gw = gzip.NewWriter(w.ResponseWriter)
	w.Header().Set("Content-Encoding", "gzip")
}

func (w *responseCompressedWriter) WriteHeader(status int) {
	w.init()
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseCompressedWriter) Write(b []byte) (int, error) {
	w.init()
	return w.gw.Write(b)
}

// CompressMiddleware returns HTTP middleware that transparently
// decompresses a gzip-encoded request body (when Content-Encoding: gzip
// is set) and compresses the response body with gzip when the client
// advertises support via Accept-Encoding: gzip.
func CompressMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				cEnc := r.Header.Get("Content-Encoding")
				aEnc := r.Header.Get("Accept-Encoding")
				if strings.Contains(cEnc, "gzip") {
					gr, err := gzip.NewReader(r.Body)
					if err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					defer gr.Close()
					r.Body = gr
				}
				if strings.Contains(aEnc, "gzip") {
					cw := &responseCompressedWriter{ResponseWriter: w}
					defer func() {
						if cw.gw != nil {
							cw.gw.Close()
						}
					}()
					next.ServeHTTP(cw, r)
					return
				}
				next.ServeHTTP(w, r)
			},
		)
	}
}
