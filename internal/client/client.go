package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/open-cli-collective/slack-chat-api/internal/keychain"
)

const (
	defaultBaseURL         = "https://slack.com/api"
	maxRateLimitGetRetries = 3
)

// useUserToken stores which token to use, set by root command
// nil = not explicitly set (check environment variable)
// pointer to false = explicitly use bot token
// pointer to true = explicitly use user token
var useUserToken *bool

// SetAsUser sets the token mode based on user preference
// true = user token, false = bot token (explicit)
func SetAsUser(value bool) {
	useUserToken = &value
}

// ResetTokenMode resets to unset state (for testing)
func ResetTokenMode() {
	useUserToken = nil
}

// Client handles Slack API interactions
type Client struct {
	httpClient *http.Client
	token      string
	baseURL    string
}

// NewBotClient creates a new Slack client using the bot token
func NewBotClient() (*Client, error) {
	st, err := keychain.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	token, err := st.BotToken()
	if err != nil {
		return nil, err
	}

	return &Client{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		token:      token,
		baseURL:    defaultBaseURL,
	}, nil
}

// Priority order:
// 1. If either --as-bot or --as-user flag is set, uses that token
// 3. If SLCK_AS_USER env var is "true" or "1", uses user token
// 4. Default: uses bot token
func New() (*Client, error) {
	if UsesUserToken() {
		return NewUserClient()
	}
	return NewBotClient()
}

// UsesUserToken reports whether New reads the user token rather than the
// bot token, in New's priority order.
func UsesUserToken() bool {
	// If flag was explicitly set (not nil), use that
	if useUserToken != nil {
		return *useUserToken
	}
	// Not explicitly set, check environment variable
	envValue := os.Getenv("SLCK_AS_USER")
	return envValue == "true" || envValue == "1"
}

// NewWithConfig creates a new Slack client with custom configuration.
// This is primarily used for testing with httptest servers.
func NewWithConfig(baseURL, token string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		httpClient: httpClient,
		token:      token,
		baseURL:    baseURL,
	}
}

// NewUserClient creates a new Slack client using the user token (for search)
func NewUserClient() (*Client, error) {
	st, err := keychain.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = st.Close() }()
	token, err := st.UserToken()
	if err != nil {
		return nil, fmt.Errorf("user token required: %w", err)
	}

	return &Client{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		token:      token,
		baseURL:    defaultBaseURL,
	}, nil
}

// SlackResponse represents a generic Slack API response
type SlackResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

func (c *Client) get(endpoint string, params url.Values) (result []byte, err error) {
	reqURL := fmt.Sprintf("%s/%s", c.baseURL, endpoint)
	if params != nil {
		reqURL += "?" + params.Encode()
	}

	for retries := 0; ; retries++ {
		req, err := http.NewRequest("GET", reqURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			_ = resp.Body.Close()
			retryAfter, parseErr := strconv.Atoi(resp.Header.Get("Retry-After"))
			if parseErr != nil {
				return nil, fmt.Errorf("slack API rate limited without a valid Retry-After header")
			}
			if retries == maxRateLimitGetRetries {
				return nil, fmt.Errorf("slack API rate limit retries exhausted after %d retries", maxRateLimitGetRetries)
			}
			time.Sleep(time.Duration(retryAfter) * time.Second)
			continue
		}

		body, readErr := io.ReadAll(resp.Body)
		closeErr := resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}

		var slackResp SlackResponse
		if err := json.Unmarshal(body, &slackResp); err != nil {
			return nil, err
		}
		if !slackResp.OK {
			return nil, fmt.Errorf("slack API error: %s", slackResp.Error)
		}

		return body, nil
	}
}

func (c *Client) post(endpoint string, data interface{}) (result []byte, err error) {
	reqURL := fmt.Sprintf("%s/%s", c.baseURL, endpoint)

	jsonData, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequest("POST", reqURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var slackResp SlackResponse
	if err := json.Unmarshal(body, &slackResp); err != nil {
		return nil, err
	}

	if !slackResp.OK {
		return nil, fmt.Errorf("slack API error: %s", slackResp.Error)
	}

	return body, nil
}

// Channel represents a Slack channel
type Channel struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	IsPrivate   bool   `json:"is_private"`
	IsArchived  bool   `json:"is_archived"`
	IsIM        bool   `json:"is_im"`
	IsMpIM      bool   `json:"is_mpim"`
	User        string `json:"user"`
	LastRead    string `json:"last_read"`
	UnreadCount *int   `json:"unread_count"`
	Topic       struct {
		Value string `json:"value"`
	} `json:"topic"`
	Purpose struct {
		Value string `json:"value"`
	} `json:"purpose"`
	NumMembers int `json:"num_members"`
}

// User represents a Slack user
type User struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	RealName  string `json:"real_name"`
	IsAdmin   bool   `json:"is_admin"`
	IsBot     bool   `json:"is_bot"`
	IsAppUser bool   `json:"is_app_user"`
	Profile   struct {
		Email       string `json:"email"`
		DisplayName string `json:"display_name"`
		StatusText  string `json:"status_text"`
		StatusEmoji string `json:"status_emoji"`
	} `json:"profile"`
}

// Reaction represents an emoji reaction on a Slack message
type Reaction struct {
	Name  string   `json:"name"`
	Count int      `json:"count"`
	Users []string `json:"users"`
}

// File represents a file attachment on a Slack message
type File struct {
	ID                 string       `json:"id"`
	Name               string       `json:"name"`
	Title              string       `json:"title,omitempty"`
	Mimetype           string       `json:"mimetype,omitempty"`
	Filetype           string       `json:"filetype,omitempty"`
	Size               int64        `json:"size,omitempty"`
	URLPrivate         string       `json:"url_private,omitempty"`
	URLPrivateDownload string       `json:"url_private_download,omitempty"`
	Permalink          string       `json:"permalink,omitempty"`
	PlainText          string       `json:"plain_text,omitempty"`
	InitialComment     *FileComment `json:"initial_comment,omitempty"`
}

// FileComment represents the comment posted alongside a shared file.
type FileComment struct {
	Comment string `json:"comment,omitempty"`
}

// Edited represents the edit metadata for an edited Slack message
type Edited struct {
	User string `json:"user"`
	TS   string `json:"ts"`
}

// BotProfile identifies the app/bot author of a message.
type BotProfile struct {
	Name string `json:"name"`
}

// Message represents a Slack message
type Message struct {
	Type        string       `json:"type"`
	Subtype     string       `json:"subtype,omitempty"`
	User        string       `json:"user"`
	Username    string       `json:"username,omitempty"`
	BotProfile  BotProfile   `json:"bot_profile,omitempty"`
	BotID       string       `json:"bot_id,omitempty"`
	AppID       string       `json:"app_id,omitempty"`
	Text        string       `json:"text"`
	TS          string       `json:"ts"`
	ThreadTS    string       `json:"thread_ts,omitempty"`
	ReplyCount  int          `json:"reply_count,omitempty"`
	Edited      *Edited      `json:"edited,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`
	Files       []File       `json:"files,omitempty"`
	Blocks      []Block      `json:"blocks,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Permalink   string       `json:"permalink,omitempty"`
}

// Team represents workspace info
type Team struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

// SearchMatch represents a message match from search
type SearchMatch struct {
	Type    string `json:"type"`
	Channel struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"channel"`
	User        string       `json:"user"`
	Username    string       `json:"username"`
	Text        string       `json:"text"`
	TS          string       `json:"ts"`
	Permalink   string       `json:"permalink"`
	Blocks      []Block      `json:"blocks,omitempty"`
	Files       []File       `json:"files,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// FileMatch represents a file match from search
type FileMatch struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Title           string `json:"title"`
	Filetype        string `json:"filetype"`
	User            string `json:"user"`
	Created         int64  `json:"created"`
	Permalink       string `json:"permalink"`
	PermalinkPublic string `json:"permalink_public,omitempty"`
}

// SearchPaging contains pagination info
type SearchPaging struct {
	Count int `json:"count"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Pages int `json:"pages"`
}

// MessageGroup contains message search results
type MessageGroup struct {
	Total   int           `json:"total"`
	Paging  SearchPaging  `json:"paging"`
	Matches []SearchMatch `json:"matches"`
}

// FileGroup contains file search results
type FileGroup struct {
	Total   int          `json:"total"`
	Paging  SearchPaging `json:"paging"`
	Matches []FileMatch  `json:"matches"`
}

// SearchResult contains search results
type SearchResult struct {
	Query    string        `json:"query"`
	Messages *MessageGroup `json:"messages,omitempty"`
	Files    *FileGroup    `json:"files,omitempty"`
}

// ListChannels returns channels up to the specified limit (handles pagination automatically)
func (c *Client) ListChannels(types string, excludeArchived bool, limit int) ([]Channel, error) {
	var allChannels []Channel
	cursor := ""
	remaining := limit

	for remaining > 0 {
		params := url.Values{}
		params.Set("exclude_archived", fmt.Sprintf("%t", excludeArchived))
		// Request up to 200 at a time (Slack recommended max), or remaining if smaller
		batchSize := remaining
		if batchSize > 200 {
			batchSize = 200
		}
		params.Set("limit", fmt.Sprintf("%d", batchSize))
		if types != "" {
			params.Set("types", types)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("conversations.list", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Channels         []Channel `json:"channels"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		allChannels = append(allChannels, result.Channels...)
		remaining -= len(result.Channels)

		if result.ResponseMetadata.NextCursor == "" {
			break
		}
		cursor = result.ResponseMetadata.NextCursor
	}

	// Trim to exact limit if we got more
	if len(allChannels) > limit {
		allChannels = allChannels[:limit]
	}

	return allChannels, nil
}

// ListUserConversations returns every conversation the token's user belongs to.
func (c *Client) ListUserConversations() ([]Channel, error) {
	var conversations []Channel
	cursor := ""

	for {
		params := url.Values{
			"exclude_archived": {"true"},
			"limit":            {"200"},
			"types":            {"public_channel,private_channel,im,mpim"},
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("users.conversations", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Channels         []Channel `json:"channels"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		conversations = append(conversations, result.Channels...)
		if result.ResponseMetadata.NextCursor == "" {
			return conversations, nil
		}
		cursor = result.ResponseMetadata.NextCursor
	}
}

// GetChannelInfo returns channel details
func (c *Client) GetChannelInfo(channelID string) (*Channel, error) {
	params := url.Values{}
	params.Set("channel", channelID)

	body, err := c.get("conversations.info", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		Channel Channel `json:"channel"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result.Channel, nil
}

// ListUsers returns users up to the specified limit (handles pagination automatically)
func (c *Client) ListUsers(limit int) ([]User, error) {
	var allUsers []User
	cursor := ""
	remaining := limit

	for remaining > 0 {
		params := url.Values{}
		// Request up to 200 at a time (Slack recommended max), or remaining if smaller
		batchSize := remaining
		if batchSize > 200 {
			batchSize = 200
		}
		params.Set("limit", fmt.Sprintf("%d", batchSize))
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("users.list", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Members          []User `json:"members"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		allUsers = append(allUsers, result.Members...)
		remaining -= len(result.Members)

		if result.ResponseMetadata.NextCursor == "" {
			break
		}
		cursor = result.ResponseMetadata.NextCursor
	}

	// Trim to exact limit if we got more
	if len(allUsers) > limit {
		allUsers = allUsers[:limit]
	}

	return allUsers, nil
}

// ListAllUsers returns all users, handling Slack cursor pagination.
func (c *Client) ListAllUsers() ([]User, error) {
	var allUsers []User
	cursor := ""

	for {
		params := url.Values{}
		params.Set("limit", "200")
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("users.list", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Members          []User `json:"members"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		allUsers = append(allUsers, result.Members...)

		if result.ResponseMetadata.NextCursor == "" {
			break
		}
		cursor = result.ResponseMetadata.NextCursor
	}

	return allUsers, nil
}

// GetUserInfo returns user details
func (c *Client) GetUserInfo(userID string) (*User, error) {
	params := url.Values{}
	params.Set("user", userID)

	body, err := c.get("users.info", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		User User `json:"user"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result.User, nil
}

// OpenDM opens (or returns the existing) direct-message conversation with a user
// and returns its IM channel ID (D...). It wraps conversations.open, which is
// idempotent: calling it for a user you already have a DM with returns the same
// channel rather than creating a new one. Requires the im:write scope.
func (c *Client) OpenDM(userID string) (string, error) {
	body, err := c.post("conversations.open", map[string]interface{}{
		"users": userID,
	})
	if err != nil {
		return "", err
	}

	var result struct {
		Channel struct {
			ID string `json:"id"`
		} `json:"channel"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	if result.Channel.ID == "" {
		return "", fmt.Errorf("conversations.open returned no channel id for user %s", userID)
	}
	return result.Channel.ID, nil
}

// SendMessage sends a message to a channel.
// Text can be empty if blocks are provided (Slack API allows this).
// The unfurl parameter controls whether link previews are shown (unfurl_links and unfurl_media).
// broadcast sets reply_broadcast, which also posts a thread reply to the channel; it only applies with threadTS.
func (c *Client) SendMessage(channel, text, threadTS string, blocks []interface{}, unfurl, broadcast bool) (*Message, error) {
	data := map[string]interface{}{
		"channel":      channel,
		"unfurl_links": unfurl,
		"unfurl_media": unfurl,
	}
	// Only include text if non-empty (Slack allows omitting text when blocks are provided)
	if text != "" {
		data["text"] = text
	}
	if threadTS != "" {
		data["thread_ts"] = threadTS
		if broadcast {
			data["reply_broadcast"] = true
		}
	}
	if len(blocks) > 0 {
		data["blocks"] = blocks
	}

	body, err := c.post("chat.postMessage", data)
	if err != nil {
		return nil, err
	}

	var result struct {
		Message Message `json:"message"`
		TS      string  `json:"ts"`
		Channel string  `json:"channel"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	result.Message.TS = result.TS
	return &result.Message, nil
}

// UpdateMessage updates an existing message.
// The unfurl parameter controls whether link previews are shown (unfurl_links and unfurl_media).
func (c *Client) UpdateMessage(channel, ts, text string, blocks []interface{}, unfurl bool) error {
	data := map[string]interface{}{
		"channel":      channel,
		"ts":           ts,
		"text":         text,
		"unfurl_links": unfurl,
		"unfurl_media": unfurl,
	}
	if len(blocks) > 0 {
		data["blocks"] = blocks
	}

	_, err := c.post("chat.update", data)
	return err
}

// DeleteMessage deletes a message
func (c *Client) DeleteMessage(channel, ts string) error {
	data := map[string]interface{}{
		"channel": channel,
		"ts":      ts,
	}

	_, err := c.post("chat.delete", data)
	return err
}

// GetChannelHistory returns message history (handles pagination to reach requested limit)
func (c *Client) GetChannelHistory(channel string, limit int, oldest, latest string) ([]Message, error) {
	var allMessages []Message
	cursor := ""
	remaining := limit

	for remaining > 0 {
		params := url.Values{}
		params.Set("channel", channel)
		// Request up to 200 at a time (Slack recommended max)
		batchSize := remaining
		if batchSize > 200 {
			batchSize = 200
		}
		params.Set("limit", fmt.Sprintf("%d", batchSize))
		if oldest != "" {
			params.Set("oldest", oldest)
		}
		if latest != "" {
			params.Set("latest", latest)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("conversations.history", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Messages         []Message `json:"messages"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		allMessages = append(allMessages, result.Messages...)
		remaining -= len(result.Messages)

		if result.ResponseMetadata.NextCursor == "" {
			break
		}
		cursor = result.ResponseMetadata.NextCursor
	}

	// Trim to exact limit if we got more
	if len(allMessages) > limit {
		allMessages = allMessages[:limit]
	}

	return allMessages, nil
}

// GetThreadReplies returns replies to a thread (handles pagination to reach requested limit)
func (c *Client) GetThreadReplies(channel, threadTS string, limit int, oldest string) ([]Message, error) {
	var allMessages []Message
	cursor := ""
	remaining := limit

	for remaining > 0 {
		params := url.Values{}
		params.Set("channel", channel)
		params.Set("ts", threadTS)
		// Request up to 200 at a time (Slack recommended max)
		batchSize := remaining
		if batchSize > 200 {
			batchSize = 200
		}
		params.Set("limit", fmt.Sprintf("%d", batchSize))
		if oldest != "" {
			params.Set("oldest", oldest)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		body, err := c.get("conversations.replies", params)
		if err != nil {
			return nil, err
		}

		var result struct {
			Messages         []Message `json:"messages"`
			ResponseMetadata struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		allMessages = append(allMessages, result.Messages...)
		remaining -= len(result.Messages)

		if result.ResponseMetadata.NextCursor == "" {
			break
		}
		cursor = result.ResponseMetadata.NextCursor
	}

	// Trim to exact limit if we got more
	if len(allMessages) > limit {
		allMessages = allMessages[:limit]
	}

	return allMessages, nil
}

// AddReaction adds an emoji reaction
func (c *Client) AddReaction(channel, timestamp, name string) error {
	data := map[string]interface{}{
		"channel":   channel,
		"timestamp": timestamp,
		"name":      name,
	}

	_, err := c.post("reactions.add", data)
	return err
}

// RemoveReaction removes an emoji reaction
func (c *Client) RemoveReaction(channel, timestamp, name string) error {
	data := map[string]interface{}{
		"channel":   channel,
		"timestamp": timestamp,
		"name":      name,
	}

	_, err := c.post("reactions.remove", data)
	return err
}

// GetReactions returns the reactions on a message, with full set so Slack
// returns every reaction. Each reaction's users may not list everyone who
// reacted, but always lists the token's own user when they did; Count is
// the full number.
func (c *Client) GetReactions(channel, timestamp string) ([]Reaction, error) {
	params := url.Values{}
	params.Set("channel", channel)
	params.Set("timestamp", timestamp)
	params.Set("full", "true")

	body, err := c.get("reactions.get", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		Message struct {
			Reactions []Reaction `json:"reactions"`
		} `json:"message"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return result.Message.Reactions, nil
}

// ListEmoji returns a map of custom emoji names to their URLs.
// Aliases have URLs prefixed with "alias:".
func (c *Client) ListEmoji() (map[string]string, error) {
	body, err := c.get("emoji.list", nil)
	if err != nil {
		return nil, err
	}

	var result struct {
		Emoji map[string]string `json:"emoji"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return result.Emoji, nil
}

// GetPermalink returns a canonical permalink URL to a specific message
// via chat.getPermalink. Slack resolves the correct link for top-level
// messages, thread replies, and enterprise-grid workspaces — preferred
// over hand-constructing an archive URL.
func (c *Client) GetPermalink(channel, messageTS string) (string, error) {
	params := url.Values{}
	params.Set("channel", channel)
	params.Set("message_ts", messageTS)

	body, err := c.get("chat.getPermalink", params)
	if err != nil {
		return "", err
	}

	var result struct {
		Permalink string `json:"permalink"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}

	return result.Permalink, nil
}

// GetTeamInfo returns workspace info
func (c *Client) GetTeamInfo() (*Team, error) {
	body, err := c.get("team.info", nil)
	if err != nil {
		return nil, err
	}

	var result struct {
		Team Team `json:"team"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result.Team, nil
}

// AuthTestResponse represents the response from auth.test API
type AuthTestResponse struct {
	Team   string `json:"team"`
	User   string `json:"user"`
	TeamID string `json:"team_id"`
	UserID string `json:"user_id"`
	BotID  string `json:"bot_id,omitempty"`
}

// AuthTest verifies authentication and returns identity info
func (c *Client) AuthTest() (*AuthTestResponse, error) {
	body, err := c.post("auth.test", map[string]interface{}{})
	if err != nil {
		return nil, err
	}

	var result AuthTestResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// CreateChannel creates a new channel
func (c *Client) CreateChannel(name string, isPrivate bool) (*Channel, error) {
	data := map[string]interface{}{
		"name":       name,
		"is_private": isPrivate,
	}

	body, err := c.post("conversations.create", data)
	if err != nil {
		return nil, err
	}

	var result struct {
		Channel Channel `json:"channel"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result.Channel, nil
}

// ArchiveChannel archives a channel
func (c *Client) ArchiveChannel(channel string) error {
	data := map[string]interface{}{
		"channel": channel,
	}
	_, err := c.post("conversations.archive", data)
	return err
}

// UnarchiveChannel unarchives a channel
func (c *Client) UnarchiveChannel(channel string) error {
	data := map[string]interface{}{
		"channel": channel,
	}
	_, err := c.post("conversations.unarchive", data)
	return err
}

// JoinChannel adds the caller to a public channel. It reports whether the
// caller was already a member, which Slack signals with an
// already_in_channel warning rather than an error, alongside any others.
func (c *Client) JoinChannel(channel string) (alreadyMember bool, err error) {
	body, err := c.post("conversations.join", map[string]interface{}{"channel": channel})
	if err != nil {
		return false, err
	}
	var resp struct {
		ResponseMetadata struct {
			Warnings []string `json:"warnings"`
		} `json:"response_metadata"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return false, err
	}
	return slices.Contains(resp.ResponseMetadata.Warnings, "already_in_channel"), nil
}

// LeaveChannel removes the caller from a channel. It reports whether the
// caller was not a member, which Slack signals with not_in_channel on a
// successful response.
func (c *Client) LeaveChannel(channel string) (notMember bool, err error) {
	body, err := c.post("conversations.leave", map[string]interface{}{"channel": channel})
	if err != nil {
		return false, err
	}
	var resp struct {
		NotInChannel bool `json:"not_in_channel"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return false, err
	}
	return resp.NotInChannel, nil
}

// SetChannelTopic sets the channel topic
func (c *Client) SetChannelTopic(channel, topic string) error {
	data := map[string]interface{}{
		"channel": channel,
		"topic":   topic,
	}
	_, err := c.post("conversations.setTopic", data)
	return err
}

// SetChannelPurpose sets the channel purpose
func (c *Client) SetChannelPurpose(channel, purpose string) error {
	data := map[string]interface{}{
		"channel": channel,
		"purpose": purpose,
	}
	_, err := c.post("conversations.setPurpose", data)
	return err
}

// InviteToChannel invites users to a channel
func (c *Client) InviteToChannel(channel string, users []string) error {
	usersStr := ""
	for i, u := range users {
		if i > 0 {
			usersStr += ","
		}
		usersStr += u
	}

	data := map[string]interface{}{
		"channel": channel,
		"users":   usersStr,
	}
	_, err := c.post("conversations.invite", data)
	return err
}

// --- File Upload Methods ---

// UploadURLResponse contains the response from files.getUploadURLExternal
type UploadURLResponse struct {
	UploadURL string `json:"upload_url"`
	FileID    string `json:"file_id"`
}

// GetUploadURLExternal gets a presigned URL for file upload
func (c *Client) GetUploadURLExternal(filename string, length int64) (*UploadURLResponse, error) {
	params := url.Values{}
	params.Set("filename", filename)
	params.Set("length", fmt.Sprintf("%d", length))

	body, err := c.get("files.getUploadURLExternal", params)
	if err != nil {
		return nil, err
	}

	var result UploadURLResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result, nil
}

// UploadFileToURL uploads file bytes to the presigned URL
func (c *Client) UploadFileToURL(uploadURL string, data io.Reader) error {
	req, err := http.NewRequest("POST", uploadURL, data)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("upload failed with status %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// CompleteUploadExternalFile represents a file in the complete upload request
type CompleteUploadExternalFile struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
}

// CompleteUploadExternal finalizes the file upload and shares it to a
// channel or thread. With no channel the file is not shared: it stays
// private to the uploader until a message refers to it.
func (c *Client) CompleteUploadExternal(files []CompleteUploadExternalFile, channelID, threadTS, initialComment string) error {
	data := map[string]interface{}{
		"files": files,
	}
	if channelID != "" {
		data["channel_id"] = channelID
	}
	if threadTS != "" {
		data["thread_ts"] = threadTS
	}
	if initialComment != "" {
		data["initial_comment"] = initialComment
	}

	_, err := c.post("files.completeUploadExternal", data)
	return err
}

// --- File Info & Download Methods ---

// GetFileInfo returns metadata for a file by ID
func (c *Client) GetFileInfo(fileID string) (*File, error) {
	params := url.Values{}
	params.Set("file", fileID)

	body, err := c.get("files.info", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		File File `json:"file"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}

	return &result.File, nil
}

// DownloadFile downloads a file from a Slack private URL to the given writer
func (c *Client) DownloadFile(downloadURL string, w io.Writer) error {
	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	_, err = io.Copy(w, resp.Body)
	return err
}

// --- Search Methods (require user token) ---

// SearchMessages searches for messages matching a query
func (c *Client) SearchMessages(query string, count, page int, sort, sortDir string, highlight bool) (*SearchResult, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("count", fmt.Sprintf("%d", count))
	params.Set("page", fmt.Sprintf("%d", page))
	params.Set("sort", sort)
	params.Set("sort_dir", sortDir)
	if highlight {
		params.Set("highlight", "true")
	}
	body, err := c.get("search.messages", params)
	if err != nil {
		return nil, err
	}

	var result SearchResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	result.Query = query
	return &result, nil
}

// SearchFiles searches for files matching a query
func (c *Client) SearchFiles(query string, count, page int, sort, sortDir string, highlight bool) (*SearchResult, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("count", fmt.Sprintf("%d", count))
	params.Set("page", fmt.Sprintf("%d", page))
	params.Set("sort", sort)
	params.Set("sort_dir", sortDir)
	if highlight {
		params.Set("highlight", "true")
	}
	body, err := c.get("search.files", params)
	if err != nil {
		return nil, err
	}

	var result SearchResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	result.Query = query
	return &result, nil
}

// SearchAll searches for both messages and files matching a query
func (c *Client) SearchAll(query string, count, page int, sort, sortDir string, highlight bool) (*SearchResult, error) {
	params := url.Values{}
	params.Set("query", query)
	params.Set("count", fmt.Sprintf("%d", count))
	params.Set("page", fmt.Sprintf("%d", page))
	params.Set("sort", sort)
	params.Set("sort_dir", sortDir)
	if highlight {
		params.Set("highlight", "true")
	}
	body, err := c.get("search.all", params)
	if err != nil {
		return nil, err
	}

	var result SearchResult
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	result.Query = query
	return &result, nil
}

// CreateCanvas creates a standalone canvas with markdown content
func (c *Client) CreateCanvas(title, markdown string) (string, error) {
	data := map[string]interface{}{
		"title": title,
		"document_content": map[string]string{
			"type":     "markdown",
			"markdown": markdown,
		},
	}

	body, err := c.post("canvases.create", data)
	if err != nil {
		return "", err
	}

	var result struct {
		CanvasID string `json:"canvas_id"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	return result.CanvasID, nil
}

// CreateChannelCanvas creates a canvas pinned to a channel
func (c *Client) CreateChannelCanvas(channelID, markdown string) (string, error) {
	data := map[string]interface{}{
		"channel_id": channelID,
		"document_content": map[string]string{
			"type":     "markdown",
			"markdown": markdown,
		},
	}

	body, err := c.post("conversations.canvases.create", data)
	if err != nil {
		return "", err
	}

	var result struct {
		CanvasID string `json:"canvas_id"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", err
	}
	return result.CanvasID, nil
}

// EditCanvas replaces the content of an existing canvas
func (c *Client) EditCanvas(canvasID, markdown string) error {
	data := map[string]interface{}{
		"canvas_id": canvasID,
		"changes": []map[string]interface{}{
			{
				"operation": "replace",
				"document_content": map[string]string{
					"type":     "markdown",
					"markdown": markdown,
				},
			},
		},
	}

	_, err := c.post("canvases.edit", data)
	return err
}

// DeleteCanvas deletes a canvas
func (c *Client) DeleteCanvas(canvasID string) error {
	data := map[string]interface{}{
		"canvas_id": canvasID,
	}

	_, err := c.post("canvases.delete", data)
	return err
}
