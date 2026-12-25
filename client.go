// Package discordmcp exposes Discord messaging, search, and retrieval as ordinary Go
// methods on a Client, and as MCP tools for agents via RegisterTools.
package discordmcp

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/discord-mcp/internal/discord"
	"github.com/justinswe/std/errors"
	"go.uber.org/zap"
)

// Input sizing limits imposed by Discord, re-exported for callers.
const (
	// MessageLimit is the maximum number of characters Discord accepts in one message.
	MessageLimit = discord.MessageLimit
	// SearchMaxLimit is the largest number of results one search call returns.
	SearchMaxLimit = discord.SearchMaxLimit
	// SearchMaxOffset is the deepest a search can page.
	SearchMaxOffset = discord.SearchMaxOffset
)

// Sentinel causes a Go caller can branch on with errors.Is. The full error text
// additionally carries guidance an agent can act on.
var (
	// ErrUnauthorized reports a Discord 401: the bot token was rejected.
	ErrUnauthorized = errors.New("the bot token was rejected")
	// ErrForbidden reports a Discord 403: the bot lacks permission.
	ErrForbidden = errors.New("the bot lacks permission")
	// ErrNotFound reports a Discord 404: the channel or message does not exist.
	ErrNotFound = errors.New("not found")
)

// indexRetryDelay is how long one search waits for a warming index before giving up.
const indexRetryDelay = 2 * time.Second

// Options configures a Client.
type Options struct {
	// Token is the Discord bot token. Ignored when Session is set.
	Token string
	// Session reuses an existing discordgo session, for programs already running a
	// gateway bot. Only its REST methods are used.
	Session *discordgo.Session
	// GuildID restricts every call to one server. When set, the GuildID field on
	// each input is ignored, and list_guilds is not registered as a tool.
	GuildID string
	// AllowDeleteMessage exposes the delete_message tool. It gates MCP registration
	// only; Client.DeleteMessage is always available in Go.
	AllowDeleteMessage bool
	// AllowDeleteForumPost exposes deletion of bot-authored forum posts in MCP.
	AllowDeleteForumPost bool
	// SearchRetryDelay is how long a search waits for a warming index.
	// Zero uses a 2s default.
	SearchRetryDelay time.Duration
}

// Client calls Discord on behalf of a Go program or an MCP agent. It is safe for
// concurrent use.
//
// Channel and thread listings are cached per guild for the Client's lifetime and
// refreshed when a lookup misses, so renames heal on demand but the cache is never
// evicted: a long-lived Client serving many guilds grows with the guilds it touches.
type Client struct {
	client               discord.Client
	guildID              string
	channelID            string
	allowDeleteMessage   bool
	allowDeleteForumPost bool
	retryDelay           time.Duration

	// mu is a pointer so Guild views share one cache with their parent.
	mu       *sync.Mutex
	tagMu    *sync.Mutex
	channels map[string][]*discordgo.Channel
}

// New creates a Client from a bot token or an existing discordgo session.
func New(opts Options) (*Client, error) {
	var client discord.Client
	switch {
	case opts.Session != nil:
		client = discord.NewSession(opts.Session)
	case strings.TrimSpace(opts.Token) != "":
		var err error
		client, err = discord.New(strings.TrimSpace(opts.Token))
		if err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("either Token or Session is required")
	}
	retryDelay := opts.SearchRetryDelay
	if retryDelay <= 0 {
		retryDelay = indexRetryDelay
	}
	return &Client{
		client:               client,
		guildID:              strings.TrimSpace(opts.GuildID),
		allowDeleteMessage:   opts.AllowDeleteMessage,
		allowDeleteForumPost: opts.AllowDeleteForumPost,
		retryDelay:           retryDelay,
		mu:                   &sync.Mutex{},
		tagMu:                &sync.Mutex{},
		channels:             map[string][]*discordgo.Channel{},
	}, nil
}

// Guild returns a view of the Client restricted to one Discord server.
//
// The view shares the parent's session and channel cache; only the scope differs. On
// the view the GuildID field of every input is ignored and list_guilds is withheld
// from RegisterTools, so the restriction is an API guarantee rather than an argument
// convention — a multi-tenant host pins each interaction to its guild with this.
func (c *Client) Guild(guildID string) *Client {
	view := *c
	view.guildID = strings.TrimSpace(guildID)
	return &view
}

// Channel returns a view of the Client restricted to one channel.
//
// The view shares the parent's session and channel cache; only the scope differs. On the
// view the channel field of every input is ignored, the same way Guild() ignores GuildID,
// so a host can pin one interaction to the channel it arrived in rather than trusting the
// agent to pass the right reference.
func (c *Client) Channel(channelID string) *Client {
	view := *c
	view.channelID = strings.TrimSpace(channelID)
	return &view
}

// CheckBot validates the token and warns when message content will come back empty.
// Call it once at startup: without the MESSAGE CONTENT intent Discord returns blank
// content instead of an error, so reads and searches silently produce empty messages.
func (c *Client) CheckBot(ctx context.Context) error {
	self, err := c.client.Self(ctx)
	if err != nil {
		return errors.Wrap(err, "authenticate with Discord")
	}
	zap.L().Info("Authenticated with Discord", zap.String("bot", self.Username), zap.String("bot_id", self.ID))

	approved, err := c.client.MessageContentApproved(ctx)
	if err != nil {
		zap.L().Warn("Could not confirm the message content intent", zap.Error(err))
		return nil
	}
	if approved {
		return nil
	}
	zap.L().Warn("The MESSAGE CONTENT intent is not enabled for this bot; " +
		"message content will be empty when reading and searching. " +
		"Enable it under Bot > Privileged Gateway Intents in the Discord developer portal.")
	return nil
}

// fail converts a Discord failure into guidance the caller or agent can act on.
func fail(operation string, err error) error {
	restErr, ok := errors.AsType[*discordgo.RESTError](err)
	if !ok || restErr.Response == nil {
		return errors.Errorf("%s failed: %v", operation, err)
	}
	// Discord bans an IP for 24 hours after 10,000 rejected requests in 10 minutes,
	// so permission and authentication failures must never invite a retry.
	switch restErr.Response.StatusCode {
	case 401:
		return fmt.Errorf("%s failed: %w. Do not retry; the bot token is invalid.", operation, ErrUnauthorized)
	case 403:
		return fmt.Errorf("%s failed: %w. Do not retry; grant the bot access to this channel in Discord first.", operation, ErrForbidden)
	case 404:
		return fmt.Errorf("%s failed: %w. Check the channel and message IDs by listing channels or reading history first.", operation, ErrNotFound)
	}
	return errors.Errorf("%s failed: %s", operation, restErr.Error())
}

// channelFor resolves the guild and channel arguments shared by most methods.
func (c *Client) channelFor(ctx context.Context, guildID, reference string) (*discordgo.Channel, error) {
	resolvedGuild, err := c.resolveGuild(guildID)
	if err != nil {
		return nil, err
	}
	// A configured channel wins over the argument, for the same reason a configured guild
	// does: it is a restriction, not a default.
	if c.channelID != "" {
		reference = c.channelID
	}
	return c.resolveChannel(ctx, resolvedGuild, reference)
}

// messageChannelFor rejects forum containers before calling a message endpoint.
// A forum's posts are threads; messages belong to those threads, not the forum.
func (c *Client) messageChannelFor(ctx context.Context, guildID, reference string) (*discordgo.Channel, error) {
	channel, err := c.channelFor(ctx, guildID, reference)
	if err != nil {
		return nil, err
	}
	if channel.Type == discordgo.ChannelTypeGuildForum {
		return nil, errors.New("this channel is a forum, not a message thread; choose a forum post's thread ID to read or change its messages. Sending a new forum post requires a title and starter message.")
	}
	return channel, nil
}

// resolveGuild picks the guild to act on.
//
// A configured guild wins over the argument: it is a restriction, not a default, and
// list_guilds is not registered in that case, so the agent has no other guild to name.
func (c *Client) resolveGuild(guildID string) (string, error) {
	if c.guildID != "" {
		return c.guildID, nil
	}
	if trimmed := strings.TrimSpace(guildID); trimmed != "" {
		return trimmed, nil
	}
	return "", errors.New("guild_id is required because this client is not scoped to a single guild; list the bot's guilds and choose one")
}

// guildChannels returns the guild's channels and active threads, caching the result.
func (c *Client) guildChannels(ctx context.Context, guildID string, refresh bool) ([]*discordgo.Channel, error) {
	if !refresh {
		c.mu.Lock()
		cached, ok := c.channels[guildID]
		c.mu.Unlock()
		if ok {
			return cached, nil
		}
	}
	channels, err := c.client.GuildChannels(ctx, guildID)
	if err != nil {
		return nil, err
	}
	// Threads are addressable as channels but are absent from the channel list, so
	// the active ones are folded in to make read_messages work on a thread by name.
	threads, err := c.client.ActiveThreads(ctx, guildID)
	if err == nil {
		channels = append(channels, threads...)
	}
	c.mu.Lock()
	c.channels[guildID] = channels
	c.mu.Unlock()
	return channels, nil
}

// resolveChannel turns an ID, a name, or a #name into a channel.
func (c *Client) resolveChannel(ctx context.Context, guildID, reference string) (*discordgo.Channel, error) {
	wanted := strings.TrimPrefix(strings.TrimSpace(reference), "#")
	if wanted == "" {
		return nil, errors.New("channel is required: pass a channel ID, a name, or #name")
	}
	channel, err := c.lookupChannel(ctx, guildID, wanted, false)
	if err == nil {
		return channel, nil
	}
	// A channel created since the cache was filled, or a thread that has just been
	// opened, is only visible after a refresh.
	if channel, err := c.lookupChannel(ctx, guildID, wanted, true); err == nil {
		return channel, nil
	}
	if !isSnowflake(wanted) {
		return nil, err
	}
	// Archived threads and channels outside the guild listing are still readable by ID,
	// but only within the pinned guild: a bare ID fetch would otherwise reach any channel
	// the bot can see anywhere, which would make Guild() a convention instead of a
	// guarantee and leak another server's messages to whoever guessed the ID.
	direct, directErr := c.client.Channel(ctx, wanted)
	if directErr != nil || direct.GuildID != guildID {
		return nil, err
	}
	return direct, nil
}

// lookupChannel matches a channel by ID or name within one guild.
func (c *Client) lookupChannel(ctx context.Context, guildID, wanted string, refresh bool) (*discordgo.Channel, error) {
	channels, err := c.guildChannels(ctx, guildID, refresh)
	if err != nil {
		return nil, errors.Wrap(err, "list channels")
	}
	for _, channel := range channels {
		if channel.ID == wanted {
			return channel, nil
		}
	}
	var matched *discordgo.Channel
	for _, channel := range channels {
		if strings.EqualFold(channel.Name, wanted) {
			if matched != nil {
				return nil, errors.New("this channel or post name is ambiguous; use its ID instead")
			}
			matched = channel
		}
	}
	if matched != nil {
		return matched, nil
	}
	if c.channelID != "" {
		return nil, errors.New("the pinned channel was not found in this server; check its ID and the bot's access")
	}
	return nil, errors.Errorf("channel %q not found. Available: %s", wanted, channelNames(channels))
}

// channelNames lists readable channel names to steer a corrected retry.
func channelNames(channels []*discordgo.Channel) string {
	names := make([]string, 0, len(channels))
	for _, channel := range channels {
		if !readableChannel(channel) {
			continue
		}
		names = append(names, "#"+channel.Name)
		if len(names) == 40 {
			names = append(names, "...")
			break
		}
	}
	if len(names) == 0 {
		return "(none visible to the bot)"
	}
	return strings.Join(names, ", ")
}

// readableChannel reports whether a channel can hold messages the bot can read.
func readableChannel(channel *discordgo.Channel) bool {
	switch channel.Type {
	case discordgo.ChannelTypeGuildText,
		discordgo.ChannelTypeGuildNews,
		discordgo.ChannelTypeGuildForum,
		discordgo.ChannelTypeGuildPublicThread,
		discordgo.ChannelTypeGuildPrivateThread,
		discordgo.ChannelTypeGuildNewsThread:
		return true
	}
	return false
}

// isSnowflake reports whether reference looks like a Discord ID.
func isSnowflake(reference string) bool {
	if len(reference) < 15 || len(reference) > 21 {
		return false
	}
	return strings.IndexFunc(reference, func(r rune) bool { return r < '0' || r > '9' }) < 0
}
