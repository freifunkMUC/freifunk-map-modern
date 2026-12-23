package httpclient

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestUserAgentSent(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
	}))
	defer srv.Close()

	resp, err := New(time.Second, nil).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got != UserAgent {
		t.Fatalf("User-Agent = %q, want %q", got, UserAgent)
	}
}

// The check happens on dial, so it also applies to redirect targets.
func TestPublicClientRefusesLocalAddress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request reached a loopback server")
	}))
	defer srv.Close()

	resp, err := NewPublic(time.Second, nil).Get(srv.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("no error")
	}
}

func TestPublicClientKeepsHTTP2(t *testing.T) {
	c := NewPublic(time.Second, &http.Transport{})
	if !c.Transport.(uaTransport).base.(*http.Transport).ForceAttemptHTTP2 {
		t.Fatal("HTTP/2 not forced")
	}
}
