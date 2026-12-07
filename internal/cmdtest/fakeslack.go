// Package cmdtest holds test helpers that command packages share.
package cmdtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
)

// Call is one request the fake Slack API received.
type Call struct {
	Method string
	Path   string
	Query  map[string]string
	Body   map[string]interface{}
}

// FakeSlack serves wire fixtures from dir. fixtures maps an API path, such
// as "/pins.add", to the file that answers it; users.info answers with
// users-info-<user>.json. It records every request, and a request to any
// other path fails the test.
func FakeSlack(t *testing.T, dir string, fixtures map[string]string) (*client.Client, *[]Call) {
	t.Helper()
	var calls []Call
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := Call{Method: r.Method, Path: r.URL.Path, Query: map[string]string{}}
		for k := range r.URL.Query() {
			call.Query[k] = r.URL.Query().Get(k)
		}
		if r.Method == http.MethodPost {
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&call.Body))
		}
		calls = append(calls, call)

		fixture, ok := fixtures[r.URL.Path]
		if r.URL.Path == "/users.info" {
			fixture, ok = "users-info-"+call.Query["user"]+".json", true
		}
		if !assert.True(t, ok, "unexpected call to %s", r.URL.Path) {
			http.Error(w, "unexpected call", http.StatusInternalServerError)
			return
		}
		b, err := os.ReadFile(filepath.Join(dir, fixture))
		if !assert.NoError(t, err) {
			http.Error(w, "missing fixture", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(server.Close)
	return client.NewWithConfig(server.URL, "test-token", nil), &calls
}
