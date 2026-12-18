package search

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/open-cli-collective/slack-chat-api/internal/client"
	"github.com/open-cli-collective/slack-chat-api/internal/output"
)

// Helper to create a test client with a mock server
func newTestClient(handler http.HandlerFunc) (*client.Client, *httptest.Server) {
	server := httptest.NewServer(handler)
	c := client.NewWithConfig(server.URL, "xoxp-test-token", nil)
	return c, server
}

func TestRunSearchMessages_Success(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 2,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 2,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C123",
						"name": "general",
					},
					"user":      "U123",
					"username":  "alice",
					"text":      "Test message about deployment",
					"ts":        "1704067200.000000",
					"permalink": "https://slack.com/archives/C123/p1704067200000000",
				},
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C456",
						"name": "engineering",
					},
					"user":      "U456",
					"username":  "bob",
					"text":      "Another deployment message",
					"ts":        "1704067300.000000",
					"permalink": "https://slack.com/archives/C456/p1704067300000000",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search.messages" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("query") != "deployment" {
			t.Errorf("unexpected query: %s", r.URL.Query().Get("query"))
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("deployment", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchMessages_NoResults(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 0,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 0,
				"page":  1,
				"pages": 0,
			},
			"matches": []map[string]interface{}{},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("nonexistent", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchMessages_APIError(t *testing.T) {
	response := map[string]interface{}{
		"ok":    false,
		"error": "not_authed",
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("test", opts, c)
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestRunSearchMessages_InvalidCount(t *testing.T) {
	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not make API call with invalid options")
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   101, // Invalid: > 100
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("test", opts, c)
	if err == nil {
		t.Error("expected error for invalid count")
	}
}

func TestRunSearchMessages_InvalidPage(t *testing.T) {
	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not make API call with invalid options")
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    101, // Invalid: > 100
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("test", opts, c)
	if err == nil {
		t.Error("expected error for invalid page")
	}
}

func TestRunSearchMessages_InvalidSort(t *testing.T) {
	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not make API call with invalid options")
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "invalid",
		sortDir: "desc",
	}

	err := runSearchMessages("test", opts, c)
	if err == nil {
		t.Error("expected error for invalid sort")
	}
}

func TestRunSearchMessages_InvalidSortDir(t *testing.T) {
	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		t.Error("should not make API call with invalid options")
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "invalid",
	}

	err := runSearchMessages("test", opts, c)
	if err == nil {
		t.Error("expected error for invalid sort-dir")
	}
}

func TestRunSearchFiles_Success(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"files": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"id":        "F123",
					"name":      "report.pdf",
					"title":     "Quarterly Report",
					"filetype":  "pdf",
					"user":      "U123",
					"created":   1704067200,
					"permalink": "https://slack.com/files/U123/F123/report.pdf",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search.files" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &filesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchFiles("report", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchFiles_NoResults(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"files": map[string]interface{}{
			"total": 0,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 0,
				"page":  1,
				"pages": 0,
			},
			"matches": []map[string]interface{}{},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &filesOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchFiles("nonexistent", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchAll_Success(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C123",
						"name": "general",
					},
					"user":      "U123",
					"username":  "alice",
					"text":      "Project proposal discussion",
					"ts":        "1704067200.000000",
					"permalink": "https://slack.com/archives/C123/p1704067200000000",
				},
			},
		},
		"files": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"id":        "F123",
					"name":      "proposal.pdf",
					"title":     "Project Proposal",
					"filetype":  "pdf",
					"user":      "U456",
					"created":   1704067200,
					"permalink": "https://slack.com/files/U456/F123/proposal.pdf",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search.all" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &allOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchAll("proposal", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchAll_NoResults(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
		"files": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &allOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchAll("nonexistent", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchAll_OnlyMessages(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C123",
						"name": "general",
					},
					"user":      "U123",
					"username":  "alice",
					"text":      "Test message",
					"ts":        "1704067200.000000",
					"permalink": "https://slack.com/archives/C123/p1704067200000000",
				},
			},
		},
		"files": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &allOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchAll("test", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestRunSearchAll_OnlyFiles(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
		"files": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"id":        "F123",
					"name":      "test.pdf",
					"title":     "Test File",
					"filetype":  "pdf",
					"user":      "U123",
					"created":   1704067200,
					"permalink": "https://slack.com/files/U123/F123/test.pdf",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &allOptions{
		count:   20,
		page:    1,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchAll("test", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateSearchOptions(t *testing.T) {
	tests := []struct {
		name      string
		count     int
		page      int
		sort      string
		sortDir   string
		wantError bool
	}{
		{"valid defaults", 20, 1, "score", "desc", false},
		{"valid timestamp sort", 50, 5, "timestamp", "asc", false},
		{"count too low", 0, 1, "score", "desc", true},
		{"count too high", 101, 1, "score", "desc", true},
		{"page too low", 20, 0, "score", "desc", true},
		{"page too high", 20, 101, "score", "desc", true},
		{"invalid sort", 20, 1, "invalid", "desc", true},
		{"invalid sort-dir", 20, 1, "score", "invalid", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSearchOptions(tt.count, tt.page, tt.sort, tt.sortDir)
			if (err != nil) != tt.wantError {
				t.Errorf("validateSearchOptions() error = %v, wantError %v", err, tt.wantError)
			}
		})
	}
}

func TestTruncateText(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		maxLen int
		want   string
	}{
		{"short text", "hello", 10, "hello"},
		{"exact length", "hello", 5, "hello"},
		{"needs truncation", "hello world", 8, "hello..."},
		{"with newlines", "hello\nworld", 20, "hello world"},
		{"with carriage return", "hello\r\nworld", 20, "hello world"},
		{"non-ASCII under the limit by characters", strings.Repeat("я", 50), 80, strings.Repeat("я", 50)},
		{"non-ASCII cut between characters", strings.Repeat("я", 100), 80, strings.Repeat("я", 77) + "..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateText(tt.input, tt.maxLen)
			if got != tt.want {
				t.Errorf("truncateText() = %q, want %q", got, tt.want)
			}
		})
	}
}

// captureOutput swaps output.Writer for a buffer and returns its contents.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	var buf strings.Builder
	orig := output.Writer
	output.Writer = &buf
	defer func() { output.Writer = orig }()
	fn()
	return buf.String()
}

// TestRunSearchMessages_RendersBlocksTextInTable is the regression test
// for issue #143: a search match whose content lives in a section block
// must appear in the rendered table column rather than showing empty.
func TestRunSearchMessages_RendersBlocksTextInTable(t *testing.T) {
	statusLine := "Served Rian in #general · 20.7s · claude-sonnet-4-6 · 2 in (73,746 cached) · 77 out · $0.07"
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type":      "message",
				"channel":   map[string]interface{}{"id": "C123", "name": "general"},
				"user":      "U123",
				"username":  "claude-bot",
				"text":      "",
				"ts":        "1704067200.000000",
				"permalink": "https://slack.com/archives/C123/p1704067200000000",
				"blocks": []map[string]interface{}{{
					"type": "section",
					"text": map[string]interface{}{"type": "mrkdwn", "text": statusLine},
				}},
			}},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}
	out := captureOutput(t, func() {
		if err := runSearchMessages("claude-sonnet", opts, c); err != nil {
			t.Fatalf("runSearchMessages: %v", err)
		}
	})
	// Truncated to 60 chars in the table — assert the prefix is present.
	if !strings.Contains(out, "Served Rian in #general") {
		t.Errorf("expected section-block text in table output; got:\n%s", out)
	}
}

// TestRunSearchAll_RendersBlocksTextInTable verifies the same shared
// renderer is wired into search all (same call-site bug existed there).
func TestRunSearchAll_RendersBlocksTextInTable(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type":      "message",
				"channel":   map[string]interface{}{"id": "C1", "name": "general"},
				"user":      "U1",
				"username":  "alice",
				"text":      "",
				"ts":        "1704067200.000000",
				"permalink": "https://slack.com/archives/C1/p1",
				"blocks": []map[string]interface{}{{
					"type": "section",
					"text": map[string]interface{}{"type": "mrkdwn", "text": "block-only content"},
				}},
			}},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &allOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}
	out := captureOutput(t, func() {
		if err := runSearchAll("query", opts, c); err != nil {
			t.Fatalf("runSearchAll: %v", err)
		}
	})
	if !strings.Contains(out, "block-only content") {
		t.Errorf("expected section-block text in search-all output; got:\n%s", out)
	}
}

// TestRunSearchMessages_AttachmentAndFileFlow proves the command also
// surfaces text from legacy attachments and file initial_comment through
// the shared renderer — not just blocks.
func TestRunSearchMessages_AttachmentAndFileFlow(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type":      "message",
				"channel":   map[string]interface{}{"id": "C1", "name": "alerts"},
				"user":      "U1",
				"username":  "ci-bot",
				"text":      "",
				"ts":        "1704067200.000000",
				"permalink": "https://slack.com/archives/C1/p1",
				"attachments": []map[string]interface{}{{
					"title": "Deploy v1.2.3",
				}},
				"files": []map[string]interface{}{{
					"id":              "F1",
					"name":            "log.txt",
					"initial_comment": map[string]interface{}{"comment": "release notes attached"},
				}},
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchMessages("deploy", &messagesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchMessages: %v", err)
		}
	})
	// Truncation to 60 chars still leaves the leading attachment title visible.
	if !strings.Contains(out, "Deploy v1.2.3") {
		t.Errorf("expected attachment text in search output; got:\n%s", out)
	}
}

func TestFormatTimestamp(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"valid timestamp", "1704067200.000000", "2024-01-01 00:00"},
		{"no microseconds", "1704067200", "2024-01-01 00:00"},
		{"invalid format", "invalid", "invalid"},
		{"empty string", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatTimestamp(tt.input)
			// Note: The expected time will vary based on local timezone
			// This test uses UTC expectations; adjust if needed
			if tt.input == "invalid" || tt.input == "" {
				if got != tt.want {
					t.Errorf("formatTimestamp() = %q, want %q", got, tt.want)
				}
			}
			// For valid timestamps, just ensure we get a non-empty result
			if tt.input != "invalid" && tt.input != "" && got == "" {
				t.Errorf("formatTimestamp() returned empty for valid input")
			}
		})
	}
}

func TestFormatUnixTimestamp(t *testing.T) {
	tests := []struct {
		name  string
		input int64
		want  string
	}{
		{"valid timestamp", 1704067200, "2024-01-01"},
		{"zero", 0, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatUnixTimestamp(tt.input)
			if tt.input == 0 {
				if got != tt.want {
					t.Errorf("formatUnixTimestamp() = %q, want %q", got, tt.want)
				}
			} else {
				// For non-zero, just ensure we get a date format
				if len(got) != 10 { // YYYY-MM-DD format
					t.Errorf("formatUnixTimestamp() = %q, expected date format", got)
				}
			}
		})
	}
}

func TestSearchMessages_WithPagination(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 100,
			"paging": map[string]interface{}{
				"count": 10,
				"total": 100,
				"page":  3,
				"pages": 10,
			},
			"matches": []map[string]interface{}{
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C123",
						"name": "general",
					},
					"user":      "U123",
					"username":  "alice",
					"text":      "Test message",
					"ts":        "1704067200.000000",
					"permalink": "https://slack.com/archives/C123/p1704067200000000",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		// Verify pagination params are passed
		if r.URL.Query().Get("count") != "10" {
			t.Errorf("expected count=10, got %s", r.URL.Query().Get("count"))
		}
		if r.URL.Query().Get("page") != "3" {
			t.Errorf("expected page=3, got %s", r.URL.Query().Get("page"))
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   10,
		page:    3,
		sort:    "score",
		sortDir: "desc",
	}

	err := runSearchMessages("test", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSearchMessages_WithHighlight(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total": 1,
			"paging": map[string]interface{}{
				"count": 20,
				"total": 1,
				"page":  1,
				"pages": 1,
			},
			"matches": []map[string]interface{}{
				{
					"type": "message",
					"channel": map[string]interface{}{
						"id":   "C123",
						"name": "general",
					},
					"user":      "U123",
					"username":  "alice",
					"text":      "Test <mark>deployment</mark> message",
					"ts":        "1704067200.000000",
					"permalink": "https://slack.com/archives/C123/p1704067200000000",
				},
			},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("highlight") != "true" {
			t.Errorf("expected highlight=true, got %s", r.URL.Query().Get("highlight"))
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:     20,
		page:      1,
		sort:      "score",
		sortDir:   "desc",
		highlight: true,
	}

	err := runSearchMessages("deployment", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSearchMessages_IncludesBotsByDefault(t *testing.T) {
	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		matches := []map[string]interface{}{{
			"type": "message", "channel": map[string]string{"id": "C1", "name": "general"},
			"user": "U1", "username": "alice", "text": "human message", "ts": "1.0",
		}}
		if r.URL.Query().Has("search_exclude_bots") {
			t.Error("search_exclude_bots should be omitted")
		}
		matches = append(matches, map[string]interface{}{
			"type": "message", "channel": map[string]string{"id": "C1", "name": "general"},
			"username": "deploy-bot", "text": "bot message", "ts": "2.0",
		})
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok": true,
			"messages": map[string]interface{}{
				"total": len(matches), "paging": map[string]int{"count": 20, "total": len(matches), "page": 1, "pages": 1}, "matches": matches,
			},
		})
	})
	defer server.Close()

	base := messagesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}
	out := captureOutput(t, func() { require.NoError(t, runSearchMessages("test", &base, c)) })
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "deploy-bot")
}

func TestContentSearchBotFlags(t *testing.T) {
	for _, name := range []string{"messages", "files", "all"} {
		t.Run(name, func(t *testing.T) {
			cmd, _, err := NewCmd().Find([]string{name})
			require.NoError(t, err)
			assert.Nil(t, cmd.Flags().Lookup("exclude-bots"))
			assert.Nil(t, cmd.Flags().Lookup("include-bots"))
		})
	}
}

func TestSearchMessages_WithSortOptions(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
	}

	c, server := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sort") != "timestamp" {
			t.Errorf("expected sort=timestamp, got %s", r.URL.Query().Get("sort"))
		}
		if r.URL.Query().Get("sort_dir") != "asc" {
			t.Errorf("expected sort_dir=asc, got %s", r.URL.Query().Get("sort_dir"))
		}
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	opts := &messagesOptions{
		count:   20,
		page:    1,
		sort:    "timestamp",
		sortDir: "asc",
	}

	err := runSearchMessages("test", opts, c)
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestRunSearchMessages_RefColumnAndFooter verifies the REF column uses
// channel ID (not channel name) and that the footer hint is emitted when
// matches are present.
func TestRunSearchMessages_RefColumnAndFooter(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type":     "message",
				"channel":  map[string]interface{}{"id": "C02DF3BEUGN", "name": "engineering"},
				"user":     "U1",
				"username": "alice",
				"text":     "hello",
				"ts":       "1777469221.721439",
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchMessages("hello", &messagesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchMessages: %v", err)
		}
	})

	if !strings.Contains(out, "REF | CHANNEL | USER | WHEN | TEXT") {
		t.Errorf("missing REF header line; got:\n%s", out)
	}
	if !strings.Contains(out, "C02DF3BEUGN/1777469221.721439 | engineering |") {
		t.Errorf("REF should be channel-id/ts; got:\n%s", out)
	}
	if !strings.Contains(out, "Read: slck --as-user messages read <REF>") {
		t.Errorf("missing footer hint; got:\n%s", out)
	}
}

func TestRunSearchMessages_NoFooterWhenEmpty(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchMessages("nope", &messagesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchMessages: %v", err)
		}
	})

	if strings.Contains(out, "Read: slck") {
		t.Errorf("footer should not appear with no results; got:\n%s", out)
	}
}

func TestRunSearchAll_FooterOnlyWithMessages(t *testing.T) {
	// File-only result: footer hint must NOT appear.
	response := map[string]interface{}{
		"ok": true,
		"files": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"id":       "F1",
				"name":     "report.pdf",
				"title":    "report",
				"filetype": "pdf",
				"user":     "U1",
				"created":  int64(1704067200),
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchAll("query", &allOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchAll: %v", err)
		}
	})
	if strings.Contains(out, "Read: slck") {
		t.Errorf("footer should be suppressed for file-only results; got:\n%s", out)
	}
}

func TestRunSearchAll_FooterShownWithMessages(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type":     "message",
				"channel":  map[string]interface{}{"id": "C123", "name": "general"},
				"user":     "U1",
				"username": "alice",
				"text":     "hi",
				"ts":       "1.0",
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()
	out := captureOutput(t, func() {
		if err := runSearchAll("hi", &allOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchAll: %v", err)
		}
	})
	if !strings.Contains(out, "Read: slck --as-user messages read <REF>") {
		t.Errorf("footer should appear in messages section; got:\n%s", out)
	}
}

func TestRunSearchFiles_RefColumnAndFooter(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"files": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"id":       "F0ABC123",
				"name":     "report.pdf",
				"title":    "Quarterly report",
				"filetype": "pdf",
				"user":     "U1",
				"created":  int64(1704067200),
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchFiles("report", &filesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchFiles: %v", err)
		}
	})

	if !strings.Contains(out, "REF | TYPE | USER | CREATED | NAME") {
		t.Errorf("missing REF header line; got:\n%s", out)
	}
	if !strings.Contains(out, "F0ABC123 | pdf | U1 | ") {
		t.Errorf("REF column not at start of row; got:\n%s", out)
	}
	if !strings.Contains(out, " | report.pdf · Quarterly report") {
		t.Errorf("fileLabel not joined with separator; got:\n%s", out)
	}
	if !strings.Contains(out, "Get: slck --profile <name> files get <REF>") {
		t.Errorf("missing footer hint; got:\n%s", out)
	}
}

func TestRunSearchFiles_NoFooterWhenEmpty(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"files": map[string]interface{}{
			"total":   0,
			"paging":  map[string]interface{}{"count": 20, "total": 0, "page": 1, "pages": 0},
			"matches": []map[string]interface{}{},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchFiles("nope", &filesOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchFiles: %v", err)
		}
	})
	if strings.Contains(out, "Get: slck") {
		t.Errorf("footer should not appear with no results; got:\n%s", out)
	}
}

func TestRunSearchAll_BothFootersInTheirSections(t *testing.T) {
	response := map[string]interface{}{
		"ok": true,
		"messages": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"type": "message", "channel": map[string]interface{}{"id": "C1", "name": "g"},
				"user": "U1", "username": "alice", "text": "hi", "ts": "1.0",
			}},
		},
		"files": map[string]interface{}{
			"total":  1,
			"paging": map[string]interface{}{"count": 20, "total": 1, "page": 1, "pages": 1},
			"matches": []map[string]interface{}{{
				"id": "F1", "name": "x.pdf", "title": "X", "filetype": "pdf", "user": "U1", "created": int64(1704067200),
			}},
		},
	}
	c, server := newTestClient(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	out := captureOutput(t, func() {
		if err := runSearchAll("q", &allOptions{count: 20, page: 1, sort: "score", sortDir: "desc"}, c); err != nil {
			t.Fatalf("runSearchAll: %v", err)
		}
	})
	idxRead := strings.Index(out, "Read: slck --as-user messages read <REF>")
	idxFiles := strings.Index(out, "=== Files")
	idxGet := strings.Index(out, "Get: slck --profile <name> files get <REF>")
	if idxRead < 0 || idxFiles < 0 || idxGet < 0 {
		t.Fatalf("missing one of expected sections; got:\n%s", out)
	}
	// messages hint must appear before the files section header
	if idxRead > idxFiles {
		t.Errorf("messages hint should appear before files section; got:\n%s", out)
	}
	// files hint must appear after the files section header
	if idxGet < idxFiles {
		t.Errorf("files hint should appear after files section header; got:\n%s", out)
	}
}

func TestFileLabel(t *testing.T) {
	tests := []struct {
		name, title, want string
	}{
		{"report.pdf", "Quarterly report", "report.pdf · Quarterly report"},
		{"report.pdf", "report.pdf", "report.pdf"},
		{"report.pdf", "", "report.pdf"},
		{"", "Quarterly report", "Quarterly report"},
		{"", "", ""},
	}
	for _, tt := range tests {
		got := fileLabel(tt.name, tt.title)
		if got != tt.want {
			t.Errorf("fileLabel(%q, %q) = %q, want %q", tt.name, tt.title, got, tt.want)
		}
	}
}
