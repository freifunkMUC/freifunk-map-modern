package api

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/freifunkMUC/freifunk-map-modern/internal/config"
)

func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(&config.Config{}, http.NotFoundHandler())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") {
		t.Fatalf("CSP = %q", csp)
	}
	if strings.Contains(csp, "http:;") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", w.Header())
	}
}

// The policy forbids inline scripts, so the front end must not contain any.
func TestNoInlineScripts(t *testing.T) {
	web := os.DirFS("../../web")
	files, err := fs.Glob(web, "*.*")
	if err != nil || len(files) == 0 {
		t.Fatal("no front-end files", err)
	}
	inline := regexp.MustCompile(`<script>|[\s"']on[a-z]+=["']`)
	for _, f := range files {
		b, err := fs.ReadFile(web, f)
		if err != nil {
			t.Fatal(err)
		}
		if m := inline.Find(b); m != nil {
			t.Errorf("%s contains inline script %q", f, m)
		}
	}
}
