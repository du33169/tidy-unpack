package update

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func serve(t *testing.T, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	old := LatestURL
	LatestURL = srv.URL
	t.Cleanup(func() { LatestURL = old })
}

func release(tag string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "no UA", http.StatusForbidden)
			return
		}
		w.Write([]byte(`{"tag_name":"` + tag + `","html_url":"https://example.com/r/` + tag + `"}`))
	}
}

func TestCheckCompare(t *testing.T) {
	cases := []struct {
		current, tag      string
		newer, comparable bool
	}{
		{"1.2.3", "v1.3.0", true, true},
		{"1.2.3", "v1.2.3", false, true},
		{"1.3.0", "v1.2.3", false, true},
		{"1.2.3", "v1.2.10", true, true},
		// pseudo-version of a commit after v1.2.3
		{"1.2.4-0.20261101120000-abcdef123456", "v1.2.3", false, true},
		{"1.2.4-0.20261101120000-abcdef123456", "v1.2.4", true, true},
		{"1.3.0-rc.1", "v1.3.0", true, true},
		{"dev", "v1.0.0", false, false},
	}
	for _, c := range cases {
		serve(t, release(c.tag))
		r, err := Check(context.Background(), c.current)
		if err != nil {
			t.Fatalf("%s vs %s: %v", c.current, c.tag, err)
		}
		if r.Newer != c.newer || r.Comparable != c.comparable || r.Tag != c.tag || r.URL == "" {
			t.Errorf("%s vs %s: got %+v", c.current, c.tag, r)
		}
	}
}

func TestCheckErrors(t *testing.T) {
	cases := []struct {
		name string
		h    http.HandlerFunc
		want error
	}{
		{"not found", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, ErrNoRelease},
		{"rate limited", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		}, ErrRateLimited},
		{"too many", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }, ErrRateLimited},
		{"server error", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) }, nil},
		{"bad json", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{")) }, nil},
		{"bad tag", release("latest"), nil},
	}
	for _, c := range cases {
		serve(t, c.h)
		_, err := Check(context.Background(), "1.0.0")
		if err == nil {
			t.Errorf("%s: no error", c.name)
		} else if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestCheckCanceled(t *testing.T) {
	serve(t, release("v1.0.0"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Check(ctx, "1.0.0"); err == nil {
		t.Error("no error on canceled context")
	}
}
