package discordmcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/discord-mcp/internal/discord"
	"github.com/justinswe/std/errors"
)

// SendMessageInput is one message to post, optionally as a reply.
type SendMessageInput struct {
	Channel          string   `json:"channel" jsonschema:"Channel or thread to post in: an ID, a name, or #name."`
	Content          string   `json:"content,omitempty" jsonschema:"Message text, required unless attachments are provided. Content longer than 2000 characters is split across messages."`
	AttachmentPaths  []string `json:"attachment_paths,omitempty" jsonschema:"Local image/file paths readable by the MCP server, at most ten files and 20 MiB total. Sent only with the first message."`
	GuildID          string   `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	ReplyToMessageID string   `json:"reply_to_message_id,omitempty" jsonschema:"Message ID to reply to. Only the first message of a split reply is threaded to it."`
}

// SendMessageOutput reports every message the send produced, in posting order —
// content over Discord's length limit lands as several messages, one ID each.
type SendMessageOutput struct {
	Channel    string   `json:"channel"`
	MessageIDs []string `json:"message_ids"`
	Note       string   `json:"note,omitempty"`
}

// EditMessageInput replaces the content of a message the bot authored.
type EditMessageInput struct {
	Channel   string `json:"channel" jsonschema:"Channel or thread holding the message: an ID, a name, or #name."`
	MessageID string `json:"message_id" jsonschema:"ID of the message to edit. Only messages this bot authored can be edited."`
	Content   string `json:"content" jsonschema:"Replacement text, up to 2000 characters."`
	GuildID   string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
}

// EditMessageOutput identifies the edited message.
type EditMessageOutput struct {
	Channel   string `json:"channel"`
	MessageID string `json:"message_id"`
}

// DeleteMessageInput identifies one message to permanently delete.
type DeleteMessageInput struct {
	Channel   string `json:"channel" jsonschema:"Channel or thread holding the message: an ID, a name, or #name."`
	MessageID string `json:"message_id" jsonschema:"ID of the message to delete. This cannot be undone."`
	GuildID   string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
}

// DeleteMessageOutput confirms the deletion.
type DeleteMessageOutput struct {
	Channel   string `json:"channel"`
	MessageID string `json:"message_id"`
	Deleted   bool   `json:"deleted"`
}

// AddReactionInput is one emoji reaction to add.
type AddReactionInput struct {
	Channel   string `json:"channel" jsonschema:"Channel or thread holding the message: an ID, a name, or #name."`
	MessageID string `json:"message_id" jsonschema:"ID of the message to react to."`
	Emoji     string `json:"emoji" jsonschema:"A unicode emoji such as 👍, or a custom emoji as name:id."`
	GuildID   string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
}

// AddReactionOutput confirms the reaction.
type AddReactionOutput struct {
	Channel   string `json:"channel"`
	MessageID string `json:"message_id"`
	Emoji     string `json:"emoji"`
}

// SendMessage posts one message, splitting content Discord would reject.
func (c *Client) SendMessage(ctx context.Context, input SendMessageInput) (SendMessageOutput, error) {
	if strings.TrimSpace(input.Content) == "" && len(input.AttachmentPaths) == 0 {
		return SendMessageOutput{}, errors.New("content is required and cannot be blank.")
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return SendMessageOutput{}, err
	}
	files, err := loadAttachments(input.AttachmentPaths)
	if err != nil {
		return SendMessageOutput{}, err
	}
	chunks := discord.SplitMessage(input.Content, discord.MessageLimit)
	if len(chunks) == 0 {
		chunks = []string{""}
	}
	output := SendMessageOutput{Channel: channelLabel(channel)}
	replyTo := input.ReplyToMessageID
	for index, chunk := range chunks {
		var sent *discordgo.Message
		if index == 0 && len(files) > 0 {
			sent, err = c.client.SendMessageWithFiles(ctx, channel.ID, chunk, replyTo, files)
		} else {
			sent, err = c.client.SendMessage(ctx, channel.ID, chunk, replyTo)
		}
		if err != nil {
			return SendMessageOutput{}, partialSendFailure(index, chunks, output.MessageIDs, err)
		}
		output.MessageIDs = append(output.MessageIDs, sent.ID)
		replyTo = "" // only the first message threads to the original
	}
	if len(chunks) > 1 {
		output.Note = fmt.Sprintf("Content exceeded Discord's %d-character limit and was sent as %d messages.",
			discord.MessageLimit, len(chunks))
	}
	return output, nil
}

// partialSendFailure reports which chunks landed so the agent can resume rather than resend.
//
// A rate limit part way through a split message otherwise looks like a total failure,
// and a blind retry would duplicate everything already posted.
func partialSendFailure(failedAt int, chunks, sentIDs []string, err error) error {
	if failedAt == 0 {
		return fail("send_message", err)
	}
	remaining := strings.Join(chunks[failedAt:], "")
	return errors.Errorf("send_message partially succeeded: sent %d of %d messages (IDs %s) before failing: %v. "+
		"Do not resend the whole message. Send only the remaining text:\n%s",
		failedAt, len(chunks), strings.Join(sentIDs, ", "), err, remaining)
}

// EditMessage replaces the content of a message the bot authored.
func (c *Client) EditMessage(ctx context.Context, input EditMessageInput) (EditMessageOutput, error) {
	if input.MessageID == "" {
		return EditMessageOutput{}, errors.New("message_id is required.")
	}
	if strings.TrimSpace(input.Content) == "" {
		return EditMessageOutput{}, errors.New("content is required and cannot be blank. To remove a message, delete it instead.")
	}
	if len([]rune(input.Content)) > discord.MessageLimit {
		return EditMessageOutput{}, errors.Errorf("content is limited to %d characters when editing; Discord cannot split an edit.",
			discord.MessageLimit)
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return EditMessageOutput{}, err
	}
	edited, err := c.client.EditMessage(ctx, channel.ID, input.MessageID, input.Content)
	if err != nil {
		return EditMessageOutput{}, fail("edit_message", err)
	}
	return EditMessageOutput{Channel: channelLabel(channel), MessageID: edited.ID}, nil
}

// DeleteMessage removes one message. It is always callable in Go;
// Options.AllowDeleteMessage gates only the MCP tool.
func (c *Client) DeleteMessage(ctx context.Context, input DeleteMessageInput) (DeleteMessageOutput, error) {
	if input.MessageID == "" {
		return DeleteMessageOutput{}, errors.New("message_id is required.")
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return DeleteMessageOutput{}, err
	}
	if err := c.client.DeleteMessage(ctx, channel.ID, input.MessageID); err != nil {
		return DeleteMessageOutput{}, fail("delete_message", err)
	}
	return DeleteMessageOutput{Channel: channelLabel(channel), MessageID: input.MessageID, Deleted: true}, nil
}

// AddReaction reacts to a message.
func (c *Client) AddReaction(ctx context.Context, input AddReactionInput) (AddReactionOutput, error) {
	if input.MessageID == "" {
		return AddReactionOutput{}, errors.New("message_id is required.")
	}
	if input.Emoji == "" {
		return AddReactionOutput{}, errors.New(`emoji is required. Example: {"channel": "#general", "message_id": "123", "emoji": "👍"}`)
	}
	channel, err := c.messageChannelFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return AddReactionOutput{}, err
	}
	if err := c.client.AddReaction(ctx, channel.ID, input.MessageID, input.Emoji); err != nil {
		return AddReactionOutput{}, fail("add_reaction", err)
	}
	return AddReactionOutput{
		Channel:   channelLabel(channel),
		MessageID: input.MessageID,
		Emoji:     input.Emoji,
	}, nil
}
