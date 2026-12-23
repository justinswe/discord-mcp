package discordmcp

import (
	"context"
	"fmt"

	"github.com/justinswe/std/errors"
)

// History paging bounds imposed by Discord.
const (
	defaultHistoryLimit = 50
	maxHistoryLimit     = 100
)

// ReadMessagesInput selects the channel and page of history to read.
type ReadMessagesInput struct {
	Channel        string `json:"channel" jsonschema:"Channel or thread to read: an ID, a name, or #name."`
	GuildID        string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	Limit          int    `json:"limit,omitempty" jsonschema:"How many messages to return, 1-100. Defaults to 50."`
	Before         string `json:"before,omitempty" jsonschema:"Return messages older than this message ID. Use the oldest ID from a previous page to continue backwards. Mutually exclusive with after and around."`
	After          string `json:"after,omitempty" jsonschema:"Return messages newer than this message ID. Mutually exclusive with before and around."`
	Around         string `json:"around,omitempty" jsonschema:"Return messages centered on this message ID. Mutually exclusive with before and after."`
	ResponseFormat string `json:"response_format,omitempty" jsonschema:"'concise' (default) returns author, timestamp, and content. 'detailed' adds author IDs, reply targets, reactions, edits, and attachment URLs."`
}

// ReadMessagesOutput is one page of channel history, newest first.
type ReadMessagesOutput struct {
	Channel  string    `json:"channel"`
	Messages []Message `json:"messages"`
	Note     string    `json:"note,omitempty"`
}

// GetMessageInput identifies one message to fetch.
type GetMessageInput struct {
	Channel        string `json:"channel" jsonschema:"Channel or thread holding the message: an ID, a name, or #name."`
	MessageID      string `json:"message_id" jsonschema:"ID of the message to fetch."`
	GuildID        string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	ResponseFormat string `json:"response_format,omitempty" jsonschema:"'concise' (default) or 'detailed' for reactions, reply targets, and attachment URLs."`
}

// GetMessageOutput is one fetched message.
type GetMessageOutput struct {
	Channel string  `json:"channel"`
	Message Message `json:"message"`
}

// ReadMessages returns one page of channel history.
func (c *Client) ReadMessages(ctx context.Context, input ReadMessagesInput) (ReadMessagesOutput, error) {
	if err := rejectMultipleCursors(input); err != nil {
		return ReadMessagesOutput{}, err
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return ReadMessagesOutput{}, err
	}
	limit := clampLimit(input.Limit, defaultHistoryLimit, maxHistoryLimit)
	messages, err := c.client.Messages(ctx, channel.ID, limit, input.Before, input.After, input.Around)
	if err != nil {
		return ReadMessagesOutput{}, fail("read_messages", err)
	}
	label := channelLabel(channel)
	output := ReadMessagesOutput{
		Channel:  label,
		Messages: renderMessages(messages, detailed(input.ResponseFormat), label),
	}
	output.Note = historyNote(limit, output.Messages)
	return output, nil
}

// GetMessage returns a single message.
func (c *Client) GetMessage(ctx context.Context, input GetMessageInput) (GetMessageOutput, error) {
	if input.MessageID == "" {
		return GetMessageOutput{}, errors.New("message_id is required. Find one by reading or searching the channel first.")
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return GetMessageOutput{}, err
	}
	message, err := c.client.Message(ctx, channel.ID, input.MessageID)
	if err != nil {
		return GetMessageOutput{}, fail("get_message", err)
	}
	label := channelLabel(channel)
	return GetMessageOutput{
		Channel: label,
		Message: renderMessage(message, detailed(input.ResponseFormat), label),
	}, nil
}

// rejectMultipleCursors enforces Discord's mutually exclusive paging cursors.
func rejectMultipleCursors(input ReadMessagesInput) error {
	cursors := 0
	for _, cursor := range []string{input.Before, input.After, input.Around} {
		if cursor != "" {
			cursors++
		}
	}
	if cursors <= 1 {
		return nil
	}
	return errors.New("before, after, and around are mutually exclusive; pass at most one. " +
		`Example: {"channel": "#general", "limit": 50, "before": "1234567890123456789"}`)
}

// clampLimit keeps a requested page size inside Discord's bounds.
func clampLimit(requested, fallback, max int) int {
	if requested <= 0 {
		return fallback
	}
	if requested > max {
		return max
	}
	return requested
}

// historyNote tells the agent how to continue paging, or why a page looks empty.
func historyNote(limit int, rendered []Message) string {
	if len(rendered) == 0 {
		return "No messages returned. If the channel is not empty, the bot may lack Read Message History permission here."
	}
	if len(rendered) < limit {
		return ""
	}
	return fmt.Sprintf("Showing %d messages, newest first. For older messages request the next page with before=%s.",
		len(rendered), rendered[len(rendered)-1].ID)
}
