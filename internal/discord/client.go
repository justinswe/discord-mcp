// Package discord wraps the Discord REST operations the MCP tools expose.
package discord

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// MessageLimit is the maximum number of characters Discord accepts in one message.
const MessageLimit = 2000

// Client contains the Discord REST operations reachable through the MCP tools.
type Client interface {
	Self(ctx context.Context) (*discordgo.User, error)
	MessageContentApproved(ctx context.Context) (bool, error)
	Guilds(ctx context.Context) ([]*discordgo.UserGuild, error)
	GuildChannels(ctx context.Context, guildID string) ([]*discordgo.Channel, error)
	ActiveThreads(ctx context.Context, guildID string) ([]*discordgo.Channel, error)
	ArchivedThreads(ctx context.Context, channelID, before string, limit int) (*discordgo.ThreadsList, error)
	CreateForumPost(ctx context.Context, channelID, title string, tags []string, message *discordgo.MessageSend) (*ForumPostCreation, error)
	DeleteChannel(ctx context.Context, channelID string) error
	EditChannel(ctx context.Context, channelID string, edit *discordgo.ChannelEdit) (*discordgo.Channel, error)
	Channel(ctx context.Context, channelID string) (*discordgo.Channel, error)
	Messages(ctx context.Context, channelID string, limit int, before, after, around string) ([]*discordgo.Message, error)
	Message(ctx context.Context, channelID, messageID string) (*discordgo.Message, error)
	SendMessage(ctx context.Context, channelID, content, replyToID string) (*discordgo.Message, error)
	SendMessageWithFiles(ctx context.Context, channelID, content, replyToID string, files []*discordgo.File) (*discordgo.Message, error)
	EditMessage(ctx context.Context, channelID, messageID, content string) (*discordgo.Message, error)
	DeleteMessage(ctx context.Context, channelID, messageID string) error
	AddReaction(ctx context.Context, channelID, messageID, emoji string) error
	Search(ctx context.Context, guildID string, query SearchQuery) (SearchResult, error)
}

// New creates a REST-only Discord client for the supplied bot token.
func New(token string) (Client, error) {
	if token == "" {
		return nil, errors.New("discord bot token is required")
	}
	session, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, errors.Wrap(err, "create Discord REST client")
	}
	return restClient{session: session}, nil
}

// NewSession creates a Client over an existing discordgo session, for programs that
// already run a gateway bot. Only the session's REST methods are used.
func NewSession(session *discordgo.Session) Client {
	return restClient{session: session}
}

type restClient struct {
	session *discordgo.Session
}

// Self returns the bot's own account, which also validates the token.
func (c restClient) Self(ctx context.Context) (*discordgo.User, error) {
	return c.session.User("@me", discordgo.WithContext(ctx))
}

// MessageContentApproved reports whether the privileged message content intent is granted.
//
// discordgo's Application accessor takes no request options, so the call is issued
// directly to keep the caller's context.
func (c restClient) MessageContentApproved(ctx context.Context) (bool, error) {
	endpoint := discordgo.EndpointApplication("@me")
	body, err := c.session.RequestWithBucketID(
		http.MethodGet, endpoint, nil, endpoint, discordgo.WithContext(ctx))
	if err != nil {
		return false, errors.Wrap(err, "read application")
	}
	var application struct {
		Flags int `json:"flags"`
	}
	if err := json.Unmarshal(body, &application); err != nil {
		return false, errors.Wrap(err, "decode application")
	}
	const (
		gatewayMessageContent        = 1 << 18
		gatewayMessageContentLimited = 1 << 19
	)
	return application.Flags&(gatewayMessageContent|gatewayMessageContentLimited) != 0, nil
}

// Guilds lists the servers the bot belongs to.
func (c restClient) Guilds(ctx context.Context) ([]*discordgo.UserGuild, error) {
	return c.session.UserGuilds(200, "", "", false, discordgo.WithContext(ctx))
}

// GuildChannels lists every channel in one guild.
func (c restClient) GuildChannels(ctx context.Context, guildID string) ([]*discordgo.Channel, error) {
	return c.session.GuildChannels(guildID, discordgo.WithContext(ctx))
}

// ActiveThreads lists the guild's currently unarchived threads.
func (c restClient) ActiveThreads(ctx context.Context, guildID string) ([]*discordgo.Channel, error) {
	threads, err := c.session.GuildThreadsActive(guildID, discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	return threads.Threads, nil
}

// ArchivedThreads preserves fractional-second cursors, which the SDK's timestamp
// formatter would otherwise truncate and potentially skip posts between pages.
func (c restClient) ArchivedThreads(ctx context.Context, channelID, before string, limit int) (*discordgo.ThreadsList, error) {
	endpoint := discordgo.EndpointChannelPublicArchivedThreads(channelID)
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	if before != "" {
		query.Set("before", before)
	}
	body, err := c.session.RequestWithBucketID(http.MethodGet, endpoint+"?"+query.Encode(), nil, endpoint, discordgo.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	var result discordgo.ThreadsList
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, errors.Wrap(err, "decode archived posts")
	}
	return &result, nil
}

// Channel reads one channel or thread by ID.
func (c restClient) Channel(ctx context.Context, channelID string) (*discordgo.Channel, error) {
	return c.session.Channel(channelID, discordgo.WithContext(ctx))
}

// Messages reads channel history; before, after, and around are mutually exclusive.
func (c restClient) Messages(ctx context.Context, channelID string, limit int, before, after, around string) ([]*discordgo.Message, error) {
	return c.session.ChannelMessages(channelID, limit, before, after, around, discordgo.WithContext(ctx))
}

// Message reads a single message.
func (c restClient) Message(ctx context.Context, channelID, messageID string) (*discordgo.Message, error) {
	return c.session.ChannelMessage(channelID, messageID, discordgo.WithContext(ctx))
}

// SendMessage posts one message, optionally as a reply.
func (c restClient) SendMessage(ctx context.Context, channelID, content, replyToID string) (*discordgo.Message, error) {
	return c.SendMessageWithFiles(ctx, channelID, content, replyToID, nil)
}

func (c restClient) SendMessageWithFiles(ctx context.Context, channelID, content, replyToID string, files []*discordgo.File) (*discordgo.Message, error) {
	send := &discordgo.MessageSend{Content: content, AllowedMentions: allowedMentions()}
	send.Files = files
	if replyToID != "" {
		send.Reference = &discordgo.MessageReference{ChannelID: channelID, MessageID: replyToID}
	}
	return c.session.ChannelMessageSendComplex(channelID, send, discordgo.WithContext(ctx))
}

// EditMessage replaces the content of a message the bot authored.
func (c restClient) EditMessage(ctx context.Context, channelID, messageID, content string) (*discordgo.Message, error) {
	edit := discordgo.NewMessageEdit(channelID, messageID).SetContent(content)
	edit.AllowedMentions = allowedMentions()
	return c.session.ChannelMessageEditComplex(edit, discordgo.WithContext(ctx))
}

// DeleteMessage removes one message.
func (c restClient) DeleteMessage(ctx context.Context, channelID, messageID string) error {
	return c.session.ChannelMessageDelete(channelID, messageID, discordgo.WithContext(ctx))
}

// AddReaction reacts to a message with a unicode emoji or name:id custom emoji.
func (c restClient) AddReaction(ctx context.Context, channelID, messageID, emoji string) error {
	return c.session.MessageReactionAdd(channelID, messageID, emoji, discordgo.WithContext(ctx))
}

// allowedMentions permits user and role pings but never @everyone or @here.
//
// An agent that quotes untrusted channel text would otherwise be able to notify a
// whole server, so the mass-mention types are withheld at the transport rather than
// left to each tool handler.
func allowedMentions() *discordgo.MessageAllowedMentions {
	return &discordgo.MessageAllowedMentions{
		Parse: []discordgo.AllowedMentionType{
			discordgo.AllowedMentionTypeUsers,
			discordgo.AllowedMentionTypeRoles,
		},
	}
}
