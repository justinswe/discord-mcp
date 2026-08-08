package discordmcp

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/discord-mcp/internal/discord"
)

// detailedFormat is the response_format value that adds provenance fields.
const detailedFormat = "detailed"

// contentPreviewRunes bounds one message's content in a concise response.
const contentPreviewRunes = 1500

// Message is the trimmed view of a Discord message returned by every message tool.
//
// Discord's own payload carries member, mention, embed, and flag data that costs far
// more context than it earns, so only the fields an agent reads are kept, and the
// provenance fields appear only when detailed output is requested.
type Message struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Timestamp string `json:"ts"`
	Content   string `json:"content"`

	AuthorID    string   `json:"author_id,omitempty"`
	Channel     string   `json:"channel,omitempty"`
	ReplyToID   string   `json:"reply_to_id,omitempty"`
	EditedAt    string   `json:"edited_at,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	Reactions   []string `json:"reactions,omitempty"`
}

// renderMessages converts Discord messages into the trimmed view.
func renderMessages(messages []*discordgo.Message, detailed bool, channelName string) []Message {
	rendered := make([]Message, 0, len(messages))
	for _, message := range messages {
		rendered = append(rendered, renderMessage(message, detailed, channelName))
	}
	return rendered
}

// renderMessage converts one Discord message into the trimmed view.
func renderMessage(message *discordgo.Message, detailed bool, channelName string) Message {
	view := Message{
		ID:        message.ID,
		Author:    displayName(message.Author),
		Timestamp: message.Timestamp.UTC().Format("2006-01-02T15:04:05Z"),
		Content:   message.Content,
	}
	if !detailed {
		view.Content = discord.TruncateRunes(view.Content, contentPreviewRunes)
		view.Attachments = attachmentNames(message)
		return view
	}
	view.Channel = channelName
	view.Attachments = attachmentDetails(message)
	view.Reactions = reactionSummaries(message)
	if message.Author != nil {
		view.AuthorID = message.Author.ID
	}
	if message.MessageReference != nil {
		view.ReplyToID = message.MessageReference.MessageID
	}
	if message.EditedTimestamp != nil {
		view.EditedAt = message.EditedTimestamp.UTC().Format("2006-01-02T15:04:05Z")
	}
	return view
}

// displayName prefers a user's global display name over their username.
func displayName(user *discordgo.User) string {
	if user == nil {
		return "unknown"
	}
	if user.GlobalName != "" {
		return user.GlobalName
	}
	return user.Username
}

// attachmentNames lists attachment filenames without their URLs.
func attachmentNames(message *discordgo.Message) []string {
	if len(message.Attachments) == 0 {
		return nil
	}
	names := make([]string, 0, len(message.Attachments))
	for _, attachment := range message.Attachments {
		names = append(names, attachment.Filename)
	}
	return names
}

// attachmentDetails lists attachments with their type and URL.
func attachmentDetails(message *discordgo.Message) []string {
	if len(message.Attachments) == 0 {
		return nil
	}
	details := make([]string, 0, len(message.Attachments))
	for _, attachment := range message.Attachments {
		details = append(details, fmt.Sprintf("%s (%s) %s", attachment.Filename, attachment.ContentType, attachment.URL))
	}
	return details
}

// reactionSummaries lists each reaction emoji and its count.
func reactionSummaries(message *discordgo.Message) []string {
	if len(message.Reactions) == 0 {
		return nil
	}
	summaries := make([]string, 0, len(message.Reactions))
	for _, reaction := range message.Reactions {
		summaries = append(summaries, fmt.Sprintf("%s x%d", reaction.Emoji.Name, reaction.Count))
	}
	return summaries
}

// detailed reports whether the caller asked for the verbose response format.
func detailed(responseFormat string) bool {
	return strings.EqualFold(strings.TrimSpace(responseFormat), detailedFormat)
}

// channelLabel renders a channel for display.
func channelLabel(channel *discordgo.Channel) string {
	if channel == nil {
		return ""
	}
	return "#" + channel.Name
}
