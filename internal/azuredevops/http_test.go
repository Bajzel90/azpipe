package azuredevops

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSharedHTTPRequest(t *testing.T) {
	c := &Client{Org: "org", Project: "project", Token: "test-token", HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected request: %s %v", r.Method, r.Header)
		}
		b, _ := io.ReadAll(r.Body)
		if string(b) != "{\"value\":1}" {
			t.Fatalf("body=%q", b)
		}
		return &http.Response{StatusCode: 201, Header: http.Header{"X-Ms-Continuationtoken": []string{"next"}}, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})}}
	body, header, status, err := c.doRequest(context.Background(), "POST", "build/builds", map[string]int{"value": 1})
	if err != nil || status != 201 || string(body) != "ok" || header.Get("X-Ms-Continuationtoken") != "next" {
		t.Fatalf("result: %q %v %d %v", body, header, status, err)
	}
}
