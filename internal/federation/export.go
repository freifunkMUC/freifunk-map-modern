package federation

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/freifunkMUC/freifunk-map-modern/internal/store"
)

// ExportVersion is the format version of /api/federation/export.
const ExportVersion = 1

// Coarse error classes exported per source (never URLs or raw errors).
const (
	errTimeout  = "timeout"
	errConnect  = "connect"
	errParse    = "parse"
	errTooLarge = "too_large"
	errOther    = "other"
)

// fetchError carries a coarse class alongside the detailed error.
type fetchError struct {
	class string
	err   error
}

func (e *fetchError) Error() string { return e.err.Error() }
func (e *fetchError) Unwrap() error { return e.err }

func newFetchError(class string, err error) error { return &fetchError{class: class, err: err} }

func errorClass(err error) string {
	var fe *fetchError
	if errors.As(err, &fe) {
		return fe.class
	}
	return errOther
}

// classifyTransport maps a client.Get error to timeout or connect.
func classifyTransport(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errTimeout
	}
	return errConnect
}

// sourceStatus is the per-source health kept across refreshes.
type sourceStatus struct {
	LastAttempt   time.Time `json:"last_attempt"`
	LastSuccess   time.Time `json:"last_success,omitempty"`
	DataTimestamp time.Time `json:"data_timestamp,omitempty"`
	OK            bool      `json:"ok"`
	Error         string    `json:"error,omitempty"`
	Nodes         int       `json:"nodes"`
}

type exportSource struct {
	ID            string   `json:"id"`
	Community     string   `json:"community"`
	Keys          []string `json:"keys"`
	Name          string   `json:"name"`
	DataType      string   `json:"data_type"`
	OK            bool     `json:"ok"`
	LastAttempt   string   `json:"last_attempt"`
	LastSuccess   *string  `json:"last_success"`
	DataTimestamp *string  `json:"data_timestamp"`
	Nodes         int      `json:"nodes"`
	Error         string   `json:"error"`
}

// ExportNode is the minimal per-node record of the export.
type ExportNode struct {
	NodeID   string `json:"node_id"`
	Hostname string `json:"hostname"`
	Domain   string `json:"domain"`
	Lastseen string `json:"lastseen"`
	Source   string `json:"source"`
}

type exportDoc struct {
	Version     int            `json:"version"`
	GeneratedAt string         `json:"generated_at"`
	Sources     []exportSource `json:"sources"`
	Nodes       []ExportNode   `json:"nodes"`
}

// SourceID returns the stable id of a source: the community key, or
// key-<8 hex of sha256(DataURL)> if the community has several sources.
func SourceID(src CommunitySource, all []CommunitySource) string {
	n := 0
	for _, s := range all {
		if s.CommunityKey == src.CommunityKey {
			n++
		}
	}
	if n <= 1 {
		return src.CommunityKey
	}
	sum := sha256.Sum256([]byte(src.DataURL))
	return src.CommunityKey + "-" + hex.EncodeToString(sum[:])[:8]
}

// parseDataTimestamp parses the timestamp of a fetched document into UTC.
func parseDataTimestamp(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func optTime(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := fmtTime(t)
	return &s
}

// buildExport encodes the export document (plain and gzipped).
// Caller passes data it owns; nothing here touches shared state.
func buildExport(generated time.Time, sources []CommunitySource, names map[string]string,
	status map[string]sourceStatus, nodes []ExportNode) (plain, gz []byte, err error) {

	doc := exportDoc{Version: ExportVersion, GeneratedAt: fmtTime(generated),
		Sources: make([]exportSource, 0, len(sources)), Nodes: nodes}
	for _, src := range sources {
		id := SourceID(src, sources)
		st := status[id]
		keys := src.CommunityKeys
		if len(keys) == 0 {
			keys = []string{src.CommunityKey}
		}
		name := names[src.CommunityKey]
		if name == "" {
			name = src.CommunityKey
		}
		doc.Sources = append(doc.Sources, exportSource{
			ID: id, Community: src.CommunityKey, Keys: keys, Name: name,
			DataType: src.DataType, OK: st.OK, LastAttempt: fmtTime(st.LastAttempt),
			LastSuccess: optTime(st.LastSuccess), DataTimestamp: optTime(st.DataTimestamp),
			Nodes: st.Nodes, Error: st.Error,
		})
	}
	sort.SliceStable(doc.Sources, func(i, j int) bool { return doc.Sources[i].ID < doc.Sources[j].ID })
	if doc.Nodes == nil {
		doc.Nodes = []ExportNode{}
	}
	sort.SliceStable(doc.Nodes, func(i, j int) bool { return doc.Nodes[i].NodeID < doc.Nodes[j].NodeID })

	plain, err = json.Marshal(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("encoding export: %w", err)
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err = zw.Write(plain); err == nil {
		err = zw.Close()
	}
	if err != nil {
		return nil, nil, fmt.Errorf("gzip export: %w", err)
	}
	return plain, buf.Bytes(), nil
}

// ExportJSON returns the pre-encoded export of the last refresh round
// (plain, gzipped, quoted sha256 ETag of the plain bytes). ok is false until a refresh has completed.
func (fs *Store) ExportJSON() (plain, gz []byte, etag string, ok bool) {
	fs.fedMu.RLock()
	defer fs.fedMu.RUnlock()
	return fs.exportPlain, fs.exportGzip, fs.exportETag, fs.exportPlain != nil
}

func exportNodeFrom(n store.RawNode, source string) ExportNode {
	return ExportNode{NodeID: n.NodeID, Hostname: n.Hostname, Domain: n.Domain, Lastseen: n.Lastseen, Source: source}
}

// SetSources replaces the communities and data sources (used by tests).
func (fs *Store) SetSources(communities []Community, sources []CommunitySource) {
	fs.fedMu.Lock()
	defer fs.fedMu.Unlock()
	fs.communities = communities
	fs.sources = sources
}

// SetHTTPClient replaces the HTTP client used for fetching (used by tests).
func (fs *Store) SetHTTPClient(c *http.Client) { fs.client = c }
