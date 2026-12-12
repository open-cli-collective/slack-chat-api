package client

import (
	"fmt"
	"strings"
)

// errorHints maps Slack API error codes to helpful hints.
var errorHints = map[string]string{
	"channel_not_found":    "Verify the channel ID is correct. Use 'slck --profile <name> channels list' to find channel IDs.",
	"not_in_channel":       "The bot must be invited to the channel. Use /invite @yourbot in Slack.",
	"invalid_auth":         "Token is invalid or expired. Run 'slck --profile <name> init' (or 'slck --profile <name> set-credential --key bot_token --stdin') to set a new token.",
	"token_revoked":        "Token has been revoked. Run 'slck --profile <name> init' (or 'slck --profile <name> set-credential --key bot_token --stdin') to set a new token.",
	"ratelimited":          "Rate limit exceeded. Wait a moment and try again.",
	"user_not_found":       "Verify the user ID is correct. Use 'slck --profile <name> users list' to find user IDs.",
	"message_not_found":    "Message not found. Verify the channel ID and timestamp are correct.",
	"cant_delete_message":  "Cannot delete this message. You can only delete messages sent by the bot.",
	"cant_update_message":  "Cannot update this message. You can only update messages sent by the bot.",
	"already_archived":     "Channel is already archived.",
	"not_archived":         "Channel is not archived.",
	"name_taken":           "A channel with this name already exists.",
	"invalid_name":         "Invalid channel name. Use lowercase letters, numbers, and hyphens only.",
	"no_permission":        "The bot lacks permission for this action. Check the app's OAuth scopes.",
	"missing_scope":        "Missing required OAuth scope. Update your app's permissions at api.slack.com/apps.",
	"account_inactive":     "The user account is inactive or disabled.",
	"is_archived":          "Cannot perform this action on an archived channel.",
	"too_many_attachments": "Message has too many attachments. Reduce and try again.",
	"msg_too_long":         "Message is too long. Maximum is 40,000 characters.",
	"already_reacted":      "Reaction already exists on this message.",
	"no_reaction":          "No matching reaction found on this message.",
	"already_in_channel":   "User is already a member of this channel.",
}

// IsSlackError checks whether an error contains a specific Slack API error code.
// Uses substring matching because Slack errors are wrapped as "slack API error: <code>".
func IsSlackError(err error, code string) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), code)
}

// WrapError wraps a Slack API error with context and a helpful hint if available.
func WrapError(operation string, err error) error {
	if err == nil {
		return nil
	}

	errStr := err.Error()

	// Check for known error codes
	for code, hint := range errorHints {
		if strings.Contains(errStr, code) {
			return fmt.Errorf("%s: %w\nHint: %s", operation, err, hint)
		}
	}

	return fmt.Errorf("%s: %w", operation, err)
}

// WrapScopeError is WrapError for a call that needs one known OAuth scope:
// a missing_scope error names that scope and where to grant it.
func WrapScopeError(operation, scope string, err error) error {
	if !IsSlackError(err, "missing_scope") {
		return WrapError(operation, err)
	}
	hint := fmt.Sprintf("The token is missing the %s scope. Add %s to the app's Bot Token Scopes "+
		"(or User Token Scopes for --as-user) at api.slack.com/apps, then reinstall the app to the workspace.",
		scope, scope)
	return fmt.Errorf("%s: %w\nHint: %s", operation, err, hint)
}
