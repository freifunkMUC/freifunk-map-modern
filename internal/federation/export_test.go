package federation

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/freifunkMUC/freifunk-map-modern/internal/config"
)

// redirectTransport sends every request to the test server, keeping the path.
type redirectTransport struct{ target *url.URL }

func (rt redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme = rt.target.Scheme
	r2.URL.Host = rt.target.Host
	r2.Header.Set("X-Orig-Host", r.URL.Host)
	return http.DefaultTransport.RoundTrip(r2)
}

func newTestStore(t *testing.T, h http.Handler, sources []CommunitySource) *Store {
	t.Helper()
	t.Chdir(t.TempDir()) // SaveState writes into the working directory
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	fs := NewStore(&config.Config{})
	fs.SetHTTPClient(&http.Client{Transport: redirectTransport{u}})
	comms := []Community{{Key: "a", Name: "Alpha"}, {Key: "b", Name: "Beta"}}
	fs.SetSources(comms, sources)
	return fs
}

func decodeExport(t *testing.T, fs *Store) exportDoc {
	t.Helper()
	plain, gz, _, ok := fs.ExportJSON()
	if !ok || len(gz) == 0 {
		t.Fatal("export not built")
	}
	var doc exportDoc
	if err := json.Unmarshal(plain, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

const mvA = `{"timestamp":"2026-01-02T03:04:05+0100","nodes":[
 {"node_id":"n1","hostname":"h1","domain":"","lastseen":"2026-01-02T03:00:00","owner":"secret@example.org","location":{"latitude":1,"longitude":2}},
 {"node_id":"gw1","hostname":"gw","is_gateway":true},
 {"node_id":"dup","hostname":"da","domain":"d1"}]}`

func TestExportStatusTransitions(t *testing.T) {
	var fail atomic.Bool
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "boom", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(mvA))
	})
	fs := newTestStore(t, h, []CommunitySource{
		{CommunityKey: "a", DataURL: "https://a.example/data.json", DataType: "meshviewer"}})

	if err := fs.RefreshAllSources(); err != nil {
		t.Fatal(err)
	}
	doc := decodeExport(t, fs)
	s := doc.Sources[0]
	if !s.OK || s.ID != "a" || s.Name != "Alpha" || s.Nodes != 2 || s.LastSuccess == nil || s.DataTimestamp == nil {
		t.Fatalf("unexpected source after success: %+v", s)
	}
	if *s.DataTimestamp != "2026-01-02T02:04:05Z" {
		t.Errorf("data_timestamp = %s", *s.DataTimestamp)
	}
	// original IDs, gateways omitted, original (empty) domain kept
	if len(doc.Nodes) != 2 || doc.Nodes[0].NodeID != "dup" || doc.Nodes[1].NodeID != "n1" || doc.Nodes[1].Domain != "" {
		t.Fatalf("nodes: %+v", doc.Nodes)
	}
	plain, _, _, _ := fs.ExportJSON()
	for _, bad := range []string{"secret@example.org", "gw1", "latitude", "owner"} {
		if strings.Contains(string(plain), bad) {
			t.Errorf("export leaks %q", bad)
		}
	}
	firstSuccess, firstTS := *s.LastSuccess, *s.DataTimestamp

	fail.Store(true)
	if err := fs.RefreshAllSources(); err != nil {
		t.Fatal(err)
	}
	doc = decodeExport(t, fs)
	s = doc.Sources[0]
	if s.OK || s.Error != "status_503" || s.Nodes != 0 || len(doc.Nodes) != 0 {
		t.Fatalf("after failure: %+v nodes=%d", s, len(doc.Nodes))
	}
	if s.LastSuccess == nil || *s.LastSuccess != firstSuccess || *s.DataTimestamp != firstTS {
		t.Errorf("last_success/data_timestamp not kept: %+v", s)
	}

	fail.Store(false)
	if err := fs.RefreshAllSources(); err != nil {
		t.Fatal(err)
	}
	doc = decodeExport(t, fs)
	if s = doc.Sources[0]; !s.OK || s.Error != "" || s.Nodes != 2 || len(doc.Nodes) != 2 {
		t.Fatalf("after recovery: %+v", s)
	}
}

func TestExportErrorClasses(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("not json"))
	})
	fs := newTestStore(t, h, []CommunitySource{
		{CommunityKey: "a", DataURL: "https://a.example/x.json", DataType: "meshviewer"}})
	_ = fs.RefreshAllSources()
	if s := decodeExport(t, fs).Sources[0]; s.OK || s.Error != "parse" {
		t.Errorf("want parse, got %+v", s)
	}
	if got := errorClass(newFetchError(classifyTransport(http.ErrHandlerTimeout), nil)); got != errConnect && got != errTimeout {
		t.Errorf("class %q", got)
	}
}

func TestExportMultiSourceIDsAndDedupe(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/b.json":
			_, _ = w.Write([]byte(`{"timestamp":"2026-01-01T00:00:00Z","nodes":[{"node_id":"w","hostname":"w"},{"node_id":"z","hostname":"dupe"}]}`))
		case "/one.json":
			_, _ = w.Write([]byte(`{"timestamp":"2026-01-01T00:00:00Z","nodes":[{"node_id":"z","hostname":"z"},{"node_id":"gw","is_gateway":true}]}`))
		default:
			_, _ = w.Write([]byte(`{"timestamp":"2026-01-01T00:00:00Z","nodes":[{"node_id":"y","hostname":"y"},{"node_id":"gw","is_gateway":true}]}`))
		}
	})
	srcs := []CommunitySource{
		{CommunityKey: "a", DataURL: "https://a.example/one.json", DataType: "meshviewer"},
		{CommunityKey: "a", DataURL: "https://a.example/two.json", DataType: "meshviewer"},
		{CommunityKey: "b", CommunityKeys: []string{"b", "c"}, DataURL: "https://b.example/b.json", DataType: "meshviewer"},
	}
	fs := newTestStore(t, h, srcs)
	if err := fs.RefreshAllSources(); err != nil {
		t.Fatal(err)
	}
	doc := decodeExport(t, fs)
	if len(doc.Sources) != 3 {
		t.Fatalf("sources: %+v", doc.Sources)
	}
	ids := []string{}
	for _, s := range doc.Sources {
		ids = append(ids, s.ID)
	}
	if ids[2] != "b" || !strings.HasPrefix(ids[0], "a-") || len(ids[0]) != 10 || ids[0] >= ids[1] {
		t.Errorf("ids: %v", ids)
	}
	if id := SourceID(srcs[0], srcs); id != SourceID(srcs[0], srcs) || id == SourceID(srcs[1], srcs) {
		t.Errorf("id not stable/unique: %s", id)
	}
	if got := doc.Sources[2].Keys; len(got) != 2 {
		t.Errorf("keys %v", got)
	}
	if len(doc.Nodes) != 3 || doc.Nodes[0].NodeID != "w" || doc.Nodes[1].NodeID != "y" || doc.Nodes[2].NodeID != "z" {
		t.Errorf("nodes not sorted/complete: %+v", doc.Nodes)
	}
}

func TestExportAttributionDeterministic(t *testing.T) {
	for _, slowFirst := range []bool{true, false} {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if (r.URL.Path == "/a.json") == slowFirst {
				time.Sleep(60 * time.Millisecond)
			}
			w.Header().Set("Content-Type", "application/json")
			host := "from-" + strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".json")
			_, _ = w.Write([]byte(`{"timestamp":"2026-01-01T00:00:00Z","nodes":[{"node_id":"shared","hostname":"` + host + `"}]}`))
		})
		fs := newTestStore(t, h, []CommunitySource{
			{CommunityKey: "b", DataURL: "https://x.example/b.json", DataType: "meshviewer"},
			{CommunityKey: "a", DataURL: "https://x.example/a.json", DataType: "meshviewer"}})
		if err := fs.RefreshAllSources(); err != nil {
			t.Fatal(err)
		}
		doc := decodeExport(t, fs)
		if len(doc.Nodes) != 1 || doc.Nodes[0].Source != "a" || doc.Nodes[0].Hostname != "from-a" {
			t.Fatalf("slowFirst=%v: %+v", slowFirst, doc.Nodes)
		}
		if doc.Sources[0].Nodes != 1 || doc.Sources[1].Nodes != 0 {
			t.Errorf("counts: %+v", doc.Sources)
		}
	}
}
