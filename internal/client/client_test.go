package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewWithConfig(t *testing.T) {
	client := NewWithConfig("https://example.com", "test-token", nil)

	if client.baseURL != "https://example.com" {
		t.Errorf("expected baseURL to be https://example.com, got %s", client.baseURL)
	}
	if client.token != "test-token" {
		t.Errorf("expected token to be test-token, got %s", client.token)
	}
	if client.httpClient == nil {
		t.Error("expected httpClient to be initialized")
	}
}

func TestNewWithConfig_CustomHTTPClient(t *testing.T) {
	customClient := &http.Client{}
	client := NewWithConfig("https://example.com", "test-token", customClient)

	if client.httpClient != customClient {
		t.Error("expected custom HTTP client to be used")
	}
}

func TestClient_GetChannelInfo_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify request
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if !strings.Contains(r.URL.Path, "conversations.info") {
			t.Errorf("expected path to contain conversations.info, got %s", r.URL.Path)
		}
		if r.URL.Query().Get("channel") != "C123456" {
			t.Errorf("expected channel=C123456, got %s", r.URL.Query().Get("channel"))
		}

		// Verify auth header
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			t.Error("expected Authorization header with Bearer prefix")
		}

		// Return success response
		resp := map[string]interface{}{
			"ok": true,
			"channel": map[string]interface{}{
				"id":          "C123456",
				"name":        "general",
				"is_private":  false,
				"is_archived": false,
				"num_members": 42,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channel, err := client.GetChannelInfo("C123456")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if channel.ID != "C123456" {
		t.Errorf("expected channel ID C123456, got %s", channel.ID)
	}
	if channel.Name != "general" {
		t.Errorf("expected channel name general, got %s", channel.Name)
	}
	if channel.NumMembers != 42 {
		t.Errorf("expected 42 members, got %d", channel.NumMembers)
	}
}

func TestClient_GetChannelInfo_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok":    false,
			"error": "channel_not_found",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.GetChannelInfo("C999999")

	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "channel_not_found") {
		t.Errorf("expected error to contain channel_not_found, got %s", err.Error())
	}
}

func TestClient_GetChannelInfo_RetriesRateLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/conversations.info" {
			t.Errorf("expected /conversations.info, got %s", r.URL.Path)
		}
		requests++
		if requests == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":      true,
			"channel": map[string]interface{}{"id": "C123456"},
		})
	}))
	defer server.Close()

	c := NewWithConfig(server.URL, "test-token", nil)
	started := time.Now()
	_, err := c.GetChannelInfo("C123456")
	elapsed := time.Since(started)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requests != 2 {
		t.Fatalf("expected 2 requests, got %d", requests)
	}
	if elapsed < 900*time.Millisecond || elapsed > 3*time.Second {
		t.Fatalf("expected retry after about 1 second, took %s", elapsed)
	}
}

func TestClient_GetChannelInfo_StopsRetryingPersistentRateLimit(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	c := NewWithConfig(server.URL, "test-token", nil)
	_, err := c.GetChannelInfo("C123456")

	if err == nil || !strings.Contains(err.Error(), "rate limit retries exhausted after 3 retries") {
		t.Fatalf("expected exhausted retry error, got %v", err)
	}
	if requests != 4 {
		t.Fatalf("expected 4 requests, got %d", requests)
	}
}

func TestClient_ListChannels_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}

		resp := map[string]interface{}{
			"ok": true,
			"channels": []map[string]interface{}{
				{"id": "C1", "name": "general", "num_members": 10},
				{"id": "C2", "name": "random", "num_members": 5},
			},
			"response_metadata": map[string]string{
				"next_cursor": "",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channels, err := client.ListChannels("public_channel", true, 100)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(channels) != 2 {
		t.Errorf("expected 2 channels, got %d", len(channels))
	}
	if channels[0].Name != "general" {
		t.Errorf("expected first channel to be general, got %s", channels[0].Name)
	}
}

func TestClient_ListChannels_Pagination(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var resp map[string]interface{}

		if callCount == 1 {
			// First page
			resp = map[string]interface{}{
				"ok": true,
				"channels": []map[string]interface{}{
					{"id": "C1", "name": "general"},
				},
				"response_metadata": map[string]string{
					"next_cursor": "cursor123",
				},
			}
		} else {
			// Verify cursor was passed
			if r.URL.Query().Get("cursor") != "cursor123" {
				t.Errorf("expected cursor=cursor123, got %s", r.URL.Query().Get("cursor"))
			}
			// Second page (last)
			resp = map[string]interface{}{
				"ok": true,
				"channels": []map[string]interface{}{
					{"id": "C2", "name": "random"},
				},
				"response_metadata": map[string]string{
					"next_cursor": "",
				},
			}
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channels, err := client.ListChannels("", true, 100)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 2 {
		t.Errorf("expected 2 API calls for pagination, got %d", callCount)
	}
	if len(channels) != 2 {
		t.Errorf("expected 2 channels total, got %d", len(channels))
	}
}

func TestClient_ListUserConversations_Pagination(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/users.conversations" {
			t.Errorf("expected /users.conversations, got %s", r.URL.Path)
		}
		requests++
		if requests == 1 {
			if cursor := r.URL.Query().Get("cursor"); cursor != "" {
				t.Errorf("expected no cursor on first request, got %s", cursor)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":                true,
				"channels":          []map[string]interface{}{{"id": "C1"}},
				"response_metadata": map[string]string{"next_cursor": "next-page"},
			})
			return
		}

		if cursor := r.URL.Query().Get("cursor"); cursor != "next-page" {
			t.Errorf("expected cursor=next-page, got %s", cursor)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":                true,
			"channels":          []map[string]interface{}{{"id": "D1"}},
			"response_metadata": map[string]string{"next_cursor": ""},
		})
	}))
	defer server.Close()

	c := NewWithConfig(server.URL, "test-token", nil)
	conversations, err := c.ListUserConversations()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requests != 2 {
		t.Fatalf("expected 2 API calls for pagination, got %d", requests)
	}
	if len(conversations) != 2 || conversations[0].ID != "C1" || conversations[1].ID != "D1" {
		t.Fatalf("expected both pages in order, got %+v", conversations)
	}
}

func TestClient_GetUserInfo_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("user") != "U123456" {
			t.Errorf("expected user=U123456, got %s", r.URL.Query().Get("user"))
		}

		resp := map[string]interface{}{
			"ok": true,
			"user": map[string]interface{}{
				"id":        "U123456",
				"name":      "testuser",
				"real_name": "Test User",
				"is_admin":  true,
				"is_bot":    false,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	user, err := client.GetUserInfo("U123456")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if user.ID != "U123456" {
		t.Errorf("expected user ID U123456, got %s", user.ID)
	}
	if user.RealName != "Test User" {
		t.Errorf("expected real name Test User, got %s", user.RealName)
	}
	if !user.IsAdmin {
		t.Error("expected user to be admin")
	}
}

func TestClient_ListUsers_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok": true,
			"members": []map[string]interface{}{
				{"id": "U1", "name": "user1"},
				{"id": "U2", "name": "user2"},
			},
			"response_metadata": map[string]string{
				"next_cursor": "",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	users, err := client.ListUsers(100)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("expected 2 users, got %d", len(users))
	}
}

func TestClient_SendMessage_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if !strings.Contains(r.URL.Path, "chat.postMessage") {
			t.Errorf("expected path to contain chat.postMessage, got %s", r.URL.Path)
		}

		// Verify request body
		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["channel"] != "C123" {
			t.Errorf("expected channel C123, got %v", reqBody["channel"])
		}
		if reqBody["text"] != "Hello, World!" {
			t.Errorf("expected text 'Hello, World!', got %v", reqBody["text"])
		}

		resp := map[string]interface{}{
			"ok":      true,
			"ts":      "1234567890.123456",
			"channel": "C123",
			"message": map[string]interface{}{
				"text": "Hello, World!",
				"user": "U123",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	msg, err := client.SendMessage("C123", "Hello, World!", "", nil, true, false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg.TS != "1234567890.123456" {
		t.Errorf("expected ts 1234567890.123456, got %s", msg.TS)
	}
}

func TestClient_SendMessage_WithThread(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)

		if reqBody["thread_ts"] != "1111111111.111111" {
			t.Errorf("expected thread_ts, got %v", reqBody["thread_ts"])
		}

		resp := map[string]interface{}{
			"ok":      true,
			"ts":      "1234567890.123456",
			"channel": "C123",
			"message": map[string]interface{}{},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.SendMessage("C123", "Reply", "1111111111.111111", nil, true, false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_SendMessage_WithBlocks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)

		blocks, ok := reqBody["blocks"].([]interface{})
		if !ok || len(blocks) != 1 {
			t.Errorf("expected 1 block, got %v", reqBody["blocks"])
		}

		resp := map[string]interface{}{
			"ok":      true,
			"ts":      "1234567890.123456",
			"channel": "C123",
			"message": map[string]interface{}{},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	blocks := []interface{}{
		map[string]interface{}{
			"type": "section",
			"text": map[string]interface{}{
				"type": "mrkdwn",
				"text": "Hello",
			},
		},
	}

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.SendMessage("C123", "Hello", "", blocks, true, false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_UpdateMessage_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "chat.update") {
			t.Errorf("expected path to contain chat.update, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["ts"] != "1234567890.123456" {
			t.Errorf("expected ts in request body")
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.UpdateMessage("C123", "1234567890.123456", "Updated text", nil, true)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_DeleteMessage_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "chat.delete") {
			t.Errorf("expected path to contain chat.delete, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.DeleteMessage("C123", "1234567890.123456")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_GetChannelHistory_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.history") {
			t.Errorf("expected path to contain conversations.history, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{"ts": "1234567890.123456", "text": "Hello", "user": "U123"},
				{"ts": "1234567890.123457", "text": "World", "user": "U456"},
			},
			"response_metadata": map[string]string{
				"next_cursor": "",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetChannelHistory("C123", 20, "", "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 2 {
		t.Errorf("expected 2 messages, got %d", len(messages))
	}
}

func TestClient_GetThreadReplies_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.replies") {
			t.Errorf("expected path to contain conversations.replies, got %s", r.URL.Path)
		}
		if r.URL.Query().Get("ts") != "1234567890.123456" {
			t.Errorf("expected ts query param")
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{"ts": "1234567890.123456", "text": "Original"},
				{"ts": "1234567890.123457", "text": "Reply 1"},
			},
			"response_metadata": map[string]string{
				"next_cursor": "",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetThreadReplies("C123", "1234567890.123456", 100, "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 2 {
		t.Errorf("expected 2 messages, got %d", len(messages))
	}
}

func TestClient_GetThreadReplies_WithOldest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("oldest") != "1700000050.000000" {
			t.Errorf("expected oldest=1700000050.000000, got %s", r.URL.Query().Get("oldest"))
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{"ts": "1700000060.000000", "text": "New reply"},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetThreadReplies("C123", "1700000000.000000", 100, "1700000050.000000")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 1 {
		t.Errorf("expected 1 message, got %d", len(messages))
	}
}

func TestClient_GetThreadReplies_WithReactions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{
					"ts":   "1234567890.123456",
					"text": "Original",
					"user": "U123",
					"reactions": []map[string]interface{}{
						{"name": "thumbsup", "count": 2, "users": []string{"U123", "U456"}},
						{"name": "heart", "count": 1, "users": []string{"U789"}},
					},
				},
				{
					"ts":   "1234567890.123457",
					"text": "Reply without reactions",
					"user": "U456",
				},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetThreadReplies("C123", "1234567890.123456", 100, "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(messages))
	}

	// First message should have reactions
	if len(messages[0].Reactions) != 2 {
		t.Fatalf("expected 2 reactions on first message, got %d", len(messages[0].Reactions))
	}
	if messages[0].Reactions[0].Name != "thumbsup" {
		t.Errorf("expected reaction name 'thumbsup', got %s", messages[0].Reactions[0].Name)
	}
	if messages[0].Reactions[0].Count != 2 {
		t.Errorf("expected reaction count 2, got %d", messages[0].Reactions[0].Count)
	}
	if len(messages[0].Reactions[0].Users) != 2 {
		t.Errorf("expected 2 users on thumbsup reaction, got %d", len(messages[0].Reactions[0].Users))
	}
	if messages[0].Reactions[1].Name != "heart" {
		t.Errorf("expected reaction name 'heart', got %s", messages[0].Reactions[1].Name)
	}

	// Second message should have no reactions
	if len(messages[1].Reactions) != 0 {
		t.Errorf("expected 0 reactions on second message, got %d", len(messages[1].Reactions))
	}
}

func TestClient_GetThreadReplies_WithEdited(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{
					"ts":   "1234567890.123456",
					"text": "Updated text after edit",
					"user": "U123",
					"edited": map[string]interface{}{
						"user": "U123",
						"ts":   "1234567891.000000",
					},
				},
				{
					"ts":   "1234567890.123457",
					"text": "Unedited reply",
					"user": "U456",
				},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetThreadReplies("C123", "1234567890.123456", 100, "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(messages))
	}

	// First message should have edited metadata
	if messages[0].Edited == nil {
		t.Fatal("expected edited metadata on first message, got nil")
	}
	if messages[0].Edited.User != "U123" {
		t.Errorf("expected edited user 'U123', got %s", messages[0].Edited.User)
	}
	if messages[0].Edited.TS != "1234567891.000000" {
		t.Errorf("expected edited ts '1234567891.000000', got %s", messages[0].Edited.TS)
	}
	if messages[0].Text != "Updated text after edit" {
		t.Errorf("expected updated text, got %s", messages[0].Text)
	}

	// Second message should not have edited metadata
	if messages[1].Edited != nil {
		t.Errorf("expected no edited metadata on second message, got %+v", messages[1].Edited)
	}
}

func TestClient_GetChannelHistory_WithReactions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok": true,
			"messages": []map[string]interface{}{
				{
					"ts":   "1234567890.123456",
					"text": "Hello",
					"user": "U123",
					"reactions": []map[string]interface{}{
						{"name": "wave", "count": 3, "users": []string{"U1", "U2", "U3"}},
					},
				},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	messages, err := client.GetChannelHistory("C123", 20, "", "")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messages))
	}
	if len(messages[0].Reactions) != 1 {
		t.Fatalf("expected 1 reaction, got %d", len(messages[0].Reactions))
	}
	if messages[0].Reactions[0].Name != "wave" {
		t.Errorf("expected reaction name 'wave', got %s", messages[0].Reactions[0].Name)
	}
	if messages[0].Reactions[0].Count != 3 {
		t.Errorf("expected reaction count 3, got %d", messages[0].Reactions[0].Count)
	}
}

func TestClient_AddReaction_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "reactions.add") {
			t.Errorf("expected path to contain reactions.add, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["name"] != "thumbsup" {
			t.Errorf("expected emoji name thumbsup, got %v", reqBody["name"])
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.AddReaction("C123", "1234567890.123456", "thumbsup")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_RemoveReaction_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "reactions.remove") {
			t.Errorf("expected path to contain reactions.remove, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.RemoveReaction("C123", "1234567890.123456", "thumbsup")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_GetTeamInfo_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "team.info") {
			t.Errorf("expected path to contain team.info, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
			"team": map[string]interface{}{
				"id":     "T123456",
				"name":   "Test Workspace",
				"domain": "test-workspace",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	team, err := client.GetTeamInfo()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if team.ID != "T123456" {
		t.Errorf("expected team ID T123456, got %s", team.ID)
	}
	if team.Name != "Test Workspace" {
		t.Errorf("expected team name Test Workspace, got %s", team.Name)
	}
}

func TestClient_CreateChannel_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.create") {
			t.Errorf("expected path to contain conversations.create, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["name"] != "new-channel" {
			t.Errorf("expected name new-channel, got %v", reqBody["name"])
		}
		if reqBody["is_private"] != true {
			t.Errorf("expected is_private true, got %v", reqBody["is_private"])
		}

		resp := map[string]interface{}{
			"ok": true,
			"channel": map[string]interface{}{
				"id":         "C999",
				"name":       "new-channel",
				"is_private": true,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channel, err := client.CreateChannel("new-channel", true)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if channel.ID != "C999" {
		t.Errorf("expected channel ID C999, got %s", channel.ID)
	}
	if !channel.IsPrivate {
		t.Error("expected channel to be private")
	}
}

func TestClient_ArchiveChannel_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.archive") {
			t.Errorf("expected path to contain conversations.archive, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.ArchiveChannel("C123")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_UnarchiveChannel_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.unarchive") {
			t.Errorf("expected path to contain conversations.unarchive, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.UnarchiveChannel("C123")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_SetChannelTopic_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.setTopic") {
			t.Errorf("expected path to contain conversations.setTopic, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["topic"] != "New Topic" {
			t.Errorf("expected topic 'New Topic', got %v", reqBody["topic"])
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.SetChannelTopic("C123", "New Topic")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_SetChannelPurpose_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.setPurpose") {
			t.Errorf("expected path to contain conversations.setPurpose, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.SetChannelPurpose("C123", "New Purpose")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_InviteToChannel_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.invite") {
			t.Errorf("expected path to contain conversations.invite, got %s", r.URL.Path)
		}

		var reqBody map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if reqBody["users"] != "U1,U2,U3" {
			t.Errorf("expected users 'U1,U2,U3', got %v", reqBody["users"])
		}

		resp := map[string]interface{}{"ok": true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.InviteToChannel("C123", []string{"U1", "U2", "U3"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_NetworkError(t *testing.T) {
	// Use a server that immediately closes
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Close connection without responding
		panic(http.ErrAbortHandler)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.GetTeamInfo()

	if err == nil {
		t.Fatal("expected error for network failure, got nil")
	}
}

func TestClient_InvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("not valid json"))
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.GetTeamInfo()

	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

func TestClient_AuthHeader(t *testing.T) {
	var capturedAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedAuth = r.Header.Get("Authorization")
		resp := map[string]interface{}{
			"ok":   true,
			"team": map[string]interface{}{"id": "T1", "name": "Test", "domain": "test"},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "xoxb-test-token-12345", nil)
	_, _ = client.GetTeamInfo()

	if capturedAuth != "Bearer xoxb-test-token-12345" {
		t.Errorf("expected 'Bearer xoxb-test-token-12345', got '%s'", capturedAuth)
	}
}

func TestClient_ListChannels_LimitTruncation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Server returns 5 channels, but we'll request limit=3
		resp := map[string]interface{}{
			"ok": true,
			"channels": []map[string]interface{}{
				{"id": "C1", "name": "ch1"},
				{"id": "C2", "name": "ch2"},
				{"id": "C3", "name": "ch3"},
				{"id": "C4", "name": "ch4"},
				{"id": "C5", "name": "ch5"},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channels, err := client.ListChannels("", true, 3) // Request only 3

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(channels) != 3 {
		t.Errorf("expected 3 channels (limit), got %d", len(channels))
	}
}

func TestClient_ListChannels_PaginationWithLimit(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var resp map[string]interface{}

		if callCount == 1 {
			// First page: 3 channels, more available
			resp = map[string]interface{}{
				"ok": true,
				"channels": []map[string]interface{}{
					{"id": "C1", "name": "ch1"},
					{"id": "C2", "name": "ch2"},
					{"id": "C3", "name": "ch3"},
				},
				"response_metadata": map[string]string{"next_cursor": "cursor123"},
			}
		} else {
			// Should NOT reach here with limit=3
			t.Error("should not fetch second page when limit already reached")
			resp = map[string]interface{}{
				"ok":                true,
				"channels":          []map[string]interface{}{{"id": "C4", "name": "ch4"}},
				"response_metadata": map[string]string{"next_cursor": ""},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	channels, err := client.ListChannels("", true, 3)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 1 {
		t.Errorf("expected 1 API call (limit reached), got %d", callCount)
	}
	if len(channels) != 3 {
		t.Errorf("expected 3 channels, got %d", len(channels))
	}
}

func TestClient_ListUsers_LimitTruncation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok": true,
			"members": []map[string]interface{}{
				{"id": "U1", "name": "user1"},
				{"id": "U2", "name": "user2"},
				{"id": "U3", "name": "user3"},
				{"id": "U4", "name": "user4"},
			},
			"response_metadata": map[string]string{"next_cursor": ""},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	users, err := client.ListUsers(2)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("expected 2 users (limit), got %d", len(users))
	}
}

func TestClient_ListUsers_PaginationWithLimit(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var resp map[string]interface{}

		if callCount == 1 {
			resp = map[string]interface{}{
				"ok": true,
				"members": []map[string]interface{}{
					{"id": "U1", "name": "user1"},
					{"id": "U2", "name": "user2"},
				},
				"response_metadata": map[string]string{"next_cursor": "cursor456"},
			}
		} else {
			t.Error("should not fetch second page when limit already reached")
			resp = map[string]interface{}{
				"ok":                true,
				"members":           []map[string]interface{}{{"id": "U3", "name": "user3"}},
				"response_metadata": map[string]string{"next_cursor": ""},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	users, err := client.ListUsers(2)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 1 {
		t.Errorf("expected 1 API call (limit reached), got %d", callCount)
	}
	if len(users) != 2 {
		t.Errorf("expected 2 users, got %d", len(users))
	}
}

func TestClient_ListAllUsers_Pagination(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		var resp map[string]interface{}

		if callCount == 1 {
			if r.URL.Query().Get("cursor") != "" {
				t.Errorf("expected no cursor on first request, got %s", r.URL.Query().Get("cursor"))
			}
			resp = map[string]interface{}{
				"ok": true,
				"members": []map[string]interface{}{
					{"id": "U1", "name": "user1"},
					{"id": "U2", "name": "user2"},
				},
				"response_metadata": map[string]string{"next_cursor": "cursor456"},
			}
		} else {
			if r.URL.Query().Get("cursor") != "cursor456" {
				t.Errorf("expected cursor=cursor456, got %s", r.URL.Query().Get("cursor"))
			}
			resp = map[string]interface{}{
				"ok": true,
				"members": []map[string]interface{}{
					{"id": "U3", "name": "user3"},
				},
				"response_metadata": map[string]string{"next_cursor": ""},
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	users, err := client.ListAllUsers()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 2 {
		t.Errorf("expected 2 API calls, got %d", callCount)
	}
	if len(users) != 3 {
		t.Errorf("expected 3 users, got %d", len(users))
	}
}

// --- Search Tests ---

func TestClient_SearchMessages_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if !strings.Contains(r.URL.Path, "search.messages") {
			t.Errorf("expected path to contain search.messages, got %s", r.URL.Path)
		}

		// Verify query params
		if r.URL.Query().Get("query") != "test query" {
			t.Errorf("expected query='test query', got %s", r.URL.Query().Get("query"))
		}
		if r.URL.Query().Get("count") != "20" {
			t.Errorf("expected count=20, got %s", r.URL.Query().Get("count"))
		}
		if r.URL.Query().Get("page") != "1" {
			t.Errorf("expected page=1, got %s", r.URL.Query().Get("page"))
		}
		if r.URL.Query().Get("sort") != "score" {
			t.Errorf("expected sort=score, got %s", r.URL.Query().Get("sort"))
		}
		if r.URL.Query().Get("sort_dir") != "desc" {
			t.Errorf("expected sort_dir=desc, got %s", r.URL.Query().Get("sort_dir"))
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": map[string]interface{}{
				"total": 42,
				"paging": map[string]int{
					"count": 20,
					"total": 42,
					"page":  1,
					"pages": 3,
				},
				"matches": []map[string]interface{}{
					{
						"type": "message",
						"channel": map[string]string{
							"id":   "C123",
							"name": "general",
						},
						"user":      "U456",
						"username":  "alice",
						"text":      "test message",
						"ts":        "1234567890.123456",
						"permalink": "https://example.slack.com/archives/C123/p1234567890123456",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	result, err := client.SearchMessages("test query", 20, 1, "score", "desc", false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Query != "test query" {
		t.Errorf("expected query 'test query', got %s", result.Query)
	}
	if result.Messages == nil {
		t.Fatal("expected messages to be non-nil")
	}
	if result.Messages.Total != 42 {
		t.Errorf("expected total 42, got %d", result.Messages.Total)
	}
	if len(result.Messages.Matches) != 1 {
		t.Errorf("expected 1 match, got %d", len(result.Messages.Matches))
	}
	if result.Messages.Matches[0].Channel.Name != "general" {
		t.Errorf("expected channel name 'general', got %s", result.Messages.Matches[0].Channel.Name)
	}
}

func TestClient_SearchMessages_WithHighlight(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("highlight") != "true" {
			t.Errorf("expected highlight=true, got %s", r.URL.Query().Get("highlight"))
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": map[string]interface{}{
				"total":   0,
				"paging":  map[string]int{"count": 20, "total": 0, "page": 1, "pages": 0},
				"matches": []map[string]interface{}{},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.SearchMessages("test", 20, 1, "score", "desc", true)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_SearchMessages_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]interface{}{
			"ok":    false,
			"error": "not_authed",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	_, err := client.SearchMessages("test", 20, 1, "score", "desc", false)

	if err == nil {
		t.Error("expected error for API failure")
	}
	if !strings.Contains(err.Error(), "not_authed") {
		t.Errorf("expected error to contain 'not_authed', got %s", err.Error())
	}
}

func TestClient_SearchOmitsBotFilterParameter(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		search   func(*Client) error
	}{
		{
			name:     "messages",
			endpoint: "/search.messages",
			search: func(c *Client) error {
				_, err := c.SearchMessages("test", 20, 1, "score", "desc", false)
				return err
			},
		},
		{
			name:     "files",
			endpoint: "/search.files",
			search: func(c *Client) error {
				_, err := c.SearchFiles("test", 20, 1, "score", "desc", false)
				return err
			},
		},
		{
			name:     "all",
			endpoint: "/search.all",
			search: func(c *Client) error {
				_, err := c.SearchAll("test", 20, 1, "score", "desc", false)
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tt.endpoint {
					t.Errorf("path = %q, want %q", r.URL.Path, tt.endpoint)
				}
				if r.URL.Query().Has("search_exclude_bots") {
					t.Error("search_exclude_bots should be omitted")
				}
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
			}))
			defer server.Close()

			c := NewWithConfig(server.URL, "test-token", nil)
			if err := tt.search(c); err != nil {
				t.Fatalf("search: %v", err)
			}
		})
	}
}

func TestClient_SearchFiles_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "search.files") {
			t.Errorf("expected path to contain search.files, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
			"files": map[string]interface{}{
				"total": 5,
				"paging": map[string]int{
					"count": 20,
					"total": 5,
					"page":  1,
					"pages": 1,
				},
				"matches": []map[string]interface{}{
					{
						"id":        "F123",
						"name":      "document.pdf",
						"title":     "Project Document",
						"filetype":  "pdf",
						"user":      "U456",
						"created":   1234567890,
						"permalink": "https://example.slack.com/files/U456/F123/document.pdf",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	result, err := client.SearchFiles("document", 20, 1, "score", "desc", false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Files == nil {
		t.Fatal("expected files to be non-nil")
	}
	if result.Files.Total != 5 {
		t.Errorf("expected total 5, got %d", result.Files.Total)
	}
	if len(result.Files.Matches) != 1 {
		t.Errorf("expected 1 match, got %d", len(result.Files.Matches))
	}
	if result.Files.Matches[0].Name != "document.pdf" {
		t.Errorf("expected file name 'document.pdf', got %s", result.Files.Matches[0].Name)
	}
}

func TestClient_SearchAll_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "search.all") {
			t.Errorf("expected path to contain search.all, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
			"messages": map[string]interface{}{
				"total": 10,
				"paging": map[string]int{
					"count": 20,
					"total": 10,
					"page":  1,
					"pages": 1,
				},
				"matches": []map[string]interface{}{
					{
						"type":      "message",
						"channel":   map[string]string{"id": "C123", "name": "general"},
						"user":      "U456",
						"username":  "bob",
						"text":      "hello world",
						"ts":        "1234567890.123456",
						"permalink": "https://example.slack.com/archives/C123/p1234567890123456",
					},
				},
			},
			"files": map[string]interface{}{
				"total": 3,
				"paging": map[string]int{
					"count": 20,
					"total": 3,
					"page":  1,
					"pages": 1,
				},
				"matches": []map[string]interface{}{
					{
						"id":        "F789",
						"name":      "report.xlsx",
						"title":     "Quarterly Report",
						"filetype":  "xlsx",
						"user":      "U456",
						"created":   1234567890,
						"permalink": "https://example.slack.com/files/U456/F789/report.xlsx",
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	result, err := client.SearchAll("report", 20, 1, "timestamp", "asc", false)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Messages == nil {
		t.Fatal("expected messages to be non-nil")
	}
	if result.Files == nil {
		t.Fatal("expected files to be non-nil")
	}
	if result.Messages.Total != 10 {
		t.Errorf("expected messages total 10, got %d", result.Messages.Total)
	}
	if result.Files.Total != 3 {
		t.Errorf("expected files total 3, got %d", result.Files.Total)
	}
}

func TestClient_CreateCanvas_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "canvases.create") {
			t.Errorf("expected path canvases.create, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok":        true,
			"canvas_id": "F12345ABC",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	canvasID, err := client.CreateCanvas("Test Canvas", "# Hello")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if canvasID != "F12345ABC" {
		t.Errorf("expected canvas ID F12345ABC, got %s", canvasID)
	}
}

func TestClient_CreateChannelCanvas_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "conversations.canvases.create") {
			t.Errorf("expected path conversations.canvases.create, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok":        true,
			"canvas_id": "F67890DEF",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	canvasID, err := client.CreateChannelCanvas("C123", "# Channel Doc")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if canvasID != "F67890DEF" {
		t.Errorf("expected canvas ID F67890DEF, got %s", canvasID)
	}
}

func TestClient_EditCanvas_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "canvases.edit") {
			t.Errorf("expected path canvases.edit, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.EditCanvas("F12345ABC", "# Updated")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_DeleteCanvas_Success(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "canvases.delete") {
			t.Errorf("expected path canvases.delete, got %s", r.URL.Path)
		}

		resp := map[string]interface{}{
			"ok": true,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	err := client.DeleteCanvas("F12345ABC")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestClient_GetPermalink_Success(t *testing.T) {
	const want = "https://signalft.slack.com/archives/C123456/p1234567890123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if !strings.Contains(r.URL.Path, "chat.getPermalink") {
			t.Errorf("expected path to contain chat.getPermalink, got %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("channel"); got != "C123456" {
			t.Errorf("expected channel=C123456, got %s", got)
		}
		if got := r.URL.Query().Get("message_ts"); got != "1234567890.123456" {
			t.Errorf("expected message_ts=1234567890.123456, got %s", got)
		}
		if auth := r.Header.Get("Authorization"); !strings.HasPrefix(auth, "Bearer ") {
			t.Error("expected Authorization header with Bearer prefix")
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":        true,
			"channel":   "C123456",
			"permalink": want,
		})
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	got, err := client.GetPermalink("C123456", "1234567890.123456")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("expected permalink %q, got %q", want, got)
	}
}

func TestClient_GetPermalink_Error(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"ok":    false,
			"error": "message_not_found",
		})
	}))
	defer server.Close()

	client := NewWithConfig(server.URL, "test-token", nil)
	if _, err := client.GetPermalink("C123456", "1234567890.123456"); err == nil {
		t.Fatal("expected an error for a not-OK response, got nil")
	}
}

func membershipServer(t *testing.T, reply string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(server.Close)
	return NewWithConfig(server.URL, "test-token", nil)
}

func TestJoinChannelReportsExistingMembership(t *testing.T) {
	cases := map[string]struct {
		reply string
		want  bool
	}{
		"joined": {`{"ok":true}`, false},
		// Slack's reply for an existing member, with the warning among others.
		"already member":     {`{"ok":true,"warning":"missing_charset,already_in_channel","response_metadata":{"warnings":["missing_charset","already_in_channel"]}}`, true},
		"other warning only": {`{"ok":true,"warning":"missing_charset","response_metadata":{"warnings":["missing_charset"]}}`, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := membershipServer(t, c.reply).JoinChannel("C123")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("alreadyMember = %v, want %v", got, c.want)
			}
		})
	}
}

func TestLeaveChannelReportsMissingMembership(t *testing.T) {
	cases := map[string]struct {
		reply string
		want  bool
	}{
		"left":       {`{"ok":true}`, false},
		"not member": {`{"ok":true,"not_in_channel":true}`, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := membershipServer(t, c.reply).LeaveChannel("C123")
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("notMember = %v, want %v", got, c.want)
			}
		})
	}
}

func TestClient_CompleteUploadExternal_SharesOnlyWhereAsked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		channel string
		thread  string
		comment string
		want    map[string]bool
	}{
		{"to a thread", "C123", "1790000000.000100", "Files for review", map[string]bool{"files": true, "channel_id": true, "thread_ts": true, "initial_comment": true}},
		{"nowhere", "", "", "", map[string]bool{"files": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]interface{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasSuffix(r.URL.Path, "files.completeUploadExternal") {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true})
			}))
			defer server.Close()
			c := NewWithConfig(server.URL, "test-token", nil)
			if err := c.CompleteUploadExternal([]CompleteUploadExternalFile{{ID: "F1", Title: "a.png"}}, tc.channel, tc.thread, tc.comment); err != nil {
				t.Fatal(err)
			}
			got := map[string]bool{}
			for k := range body {
				got[k] = true
			}
			if len(got) != len(tc.want) {
				t.Errorf("sent %v, want the keys %v", body, tc.want)
			}
			for k := range tc.want {
				if !got[k] {
					t.Errorf("missing %s in %v", k, body)
				}
			}
			if tc.channel != "" && body["channel_id"] != tc.channel {
				t.Errorf("channel_id = %v", body["channel_id"])
			}
		})
	}
}
