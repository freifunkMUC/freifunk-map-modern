package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/freifunkMUC/freifunk-map-modern/internal/config"
	"github.com/freifunkMUC/freifunk-map-modern/internal/federation"
)

type rt struct{ target *url.URL }

func (r rt) RoundTrip(q *http.Request) (*http.Response, error) {
	q2 := q.Clone(q.Context())
	q2.URL.Scheme, q2.URL.Host = r.target.Scheme, r.target.Host
	return http.DefaultTransport.RoundTrip(q2)
}

func TestExportEndpoint(t *testing.T) {
	t.Chdir(t.TempDir()) // SaveState writes into the working directory
	// single mode: route not registered -> 404
	mux := http.NewServeMux()
	mux.Handle("/", http.NotFoundHandler())
	rec := httptest.NewRecorder()
	GzipHandler(mux).ServeHTTP(rec, httptest.NewRequest("GET", "/api/federation/export", nil))
	if rec.Code != 404 {
		t.Fatalf("single mode: %d", rec.Code)
	}

	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"timestamp":"2026-01-01T00:00:00Z","nodes":[{"node_id":"n","hostname":"h"}]}`))
	}))
	defer src.Close()
	u, _ := url.Parse(src.URL)
	fs := federation.NewStore(&config.Config{})
	fs.SetHTTPClient(&http.Client{Transport: rt{u}})
	fs.SetSources([]federation.Community{{Key: "a", Name: "A"}},
		[]federation.CommunitySource{{CommunityKey: "a", DataURL: "https://a.example/d.json", DataType: "meshviewer"}})

	mux = http.NewServeMux()
	RegisterFederationHandlers(mux, &config.Config{}, fs)
	h := GzipHandler(mux)

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/federation/export", nil))
	if rec.Code != 503 {
		t.Fatalf("before refresh: %d", rec.Code)
	}
	if err := fs.RefreshAllSources(); err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/federation/export", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(rec.Body.String(), `"version":1`) {
		t.Fatalf("plain: %d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}

	req := httptest.NewRequest("GET", "/api/federation/export", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("no gzip: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	if !strings.Contains(string(b), `"node_id":"n"`) {
		t.Errorf("body: %s", b)
	}
}
