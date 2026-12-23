package discordmcp

import (
	"context"
	"sort"

	"github.com/bwmarrin/discordgo"
)

// listGuildsInput exists only to give the list_guilds tool an input schema.
type listGuildsInput struct{}

// Guild is one Discord server the bot belongs to.
type Guild struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListGuildsOutput reports the servers the bot belongs to.
type ListGuildsOutput struct {
	Guilds []Guild `json:"guilds"`
	Note   string  `json:"note,omitempty"`
}

// ListChannelsInput selects the guild to list and whether threads are included.
type ListChannelsInput struct {
	GuildID string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild; otherwise call list_guilds to discover IDs."`
	Include string `json:"include,omitempty" jsonschema:"Which channels to return: 'text' (default, channels only) or 'all' to include active threads. A channel-scoped client returns only its pinned channel, including a pinned thread."`
}

// Channel is one text-bearing channel or thread.
type Channel struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Category string `json:"category,omitempty"`
	Topic    string `json:"topic,omitempty"`
}

// ListChannelsOutput reports the readable channels in one guild.
type ListChannelsOutput struct {
	Guild    string    `json:"guild_id"`
	Channels []Channel `json:"channels"`
	Note     string    `json:"note,omitempty"`
}

// ListGuilds reports the servers the bot belongs to.
func (c *Client) ListGuilds(ctx context.Context) (ListGuildsOutput, error) {
	guilds, err := c.client.Guilds(ctx)
	if err != nil {
		return ListGuildsOutput{}, fail("list_guilds", err)
	}
	output := ListGuildsOutput{Guilds: make([]Guild, 0, len(guilds))}
	for _, guild := range guilds {
		output.Guilds = append(output.Guilds, Guild{ID: guild.ID, Name: guild.Name})
	}
	output.Note = guildsNote(len(output.Guilds))
	return output, nil
}

// ListChannels reports the readable channels in one guild.
func (c *Client) ListChannels(ctx context.Context, input ListChannelsInput) (ListChannelsOutput, error) {
	guildID, err := c.resolveGuild(input.GuildID)
	if err != nil {
		return ListChannelsOutput{}, err
	}
	channels, err := c.guildChannels(ctx, guildID, false)
	if err != nil {
		return ListChannelsOutput{}, fail("list_channels", err)
	}
	includeThreads := input.Include == "all"
	output := ListChannelsOutput{Guild: guildID}
	categories := categoryNames(channels)
	if c.channelID != "" {
		channel, err := c.channelFor(ctx, guildID, "")
		if err != nil {
			return ListChannelsOutput{}, err
		}
		channels = []*discordgo.Channel{channel}
		includeThreads = true
	}
	for _, channel := range channels {
		if !readableChannel(channel) {
			continue
		}
		if !includeThreads && isThread(channel) {
			continue
		}
		output.Channels = append(output.Channels, Channel{
			ID:       channel.ID,
			Name:     channel.Name,
			Type:     channelType(channel),
			Category: categories[channel.ParentID],
			Topic:    channel.Topic,
		})
	}
	sort.Slice(output.Channels, func(i, j int) bool { return output.Channels[i].Name < output.Channels[j].Name })
	output.Note = channelsNote(len(output.Channels), includeThreads)
	return output, nil
}

// guildsNote explains an empty membership list.
func guildsNote(count int) string {
	if count == 0 {
		return "This bot is not a member of any server. Invite it to a server in the Discord developer portal."
	}
	return ""
}

// channelsNote explains an empty channel list or how to reveal threads.
func channelsNote(count int, includeThreads bool) string {
	if count == 0 {
		return "No readable channels. Check that the bot has the View Channels permission in this server."
	}
	if includeThreads {
		return ""
	}
	return "Active threads omitted; pass include='all' to list them."
}

// categoryNames maps category channel IDs to their names.
func categoryNames(channels []*discordgo.Channel) map[string]string {
	names := map[string]string{}
	for _, channel := range channels {
		if channel.Type == discordgo.ChannelTypeGuildCategory {
			names[channel.ID] = channel.Name
		}
	}
	return names
}

// channelType names the channel kind for the agent.
func channelType(channel *discordgo.Channel) string {
	switch channel.Type {
	case discordgo.ChannelTypeGuildNews:
		return "announcement"
	case discordgo.ChannelTypeGuildForum:
		return "forum"
	case discordgo.ChannelTypeGuildPublicThread, discordgo.ChannelTypeGuildNewsThread:
		return "thread"
	case discordgo.ChannelTypeGuildPrivateThread:
		return "private_thread"
	}
	return "text"
}

// isThread reports whether the channel is a thread rather than a standalone channel.
func isThread(channel *discordgo.Channel) bool {
	switch channel.Type {
	case discordgo.ChannelTypeGuildPublicThread,
		discordgo.ChannelTypeGuildPrivateThread,
		discordgo.ChannelTypeGuildNewsThread:
		return true
	}
	return false
}
