package discordmcp

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// ForumInput selects a forum container, rather than an individual post.
type ForumInput struct {
	Channel string `json:"channel" jsonschema:"Forum channel ID, name, or #name. Ignored when the client is pinned to a channel."`
	GuildID string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
}

// Forum describes a forum and the tag definitions available when publishing.
type Forum struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	GuildID       string               `json:"guild_id"`
	Guidelines    string               `json:"guidelines,omitempty"`
	AvailableTags []discordgo.ForumTag `json:"available_tags"`
	RequiresTag   bool                 `json:"requires_tag"`
}

// ListForumsInput optionally searches forum names within the selected scope.
type ListForumsInput struct {
	GuildID string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	Query   string `json:"query,omitempty" jsonschema:"Optional case-insensitive forum name or name fragment, with or without #. Omit to list all forums."`
}

// ListForumsOutput contains forums matching the requested name fragment.
type ListForumsOutput struct {
	Forums []Forum `json:"forums"`
}

// ListForums discovers current forum names, IDs, and publishing metadata.
func (c *Client) ListForums(ctx context.Context, input ListForumsInput) (ListForumsOutput, error) {
	guildID, err := c.resolveGuild(input.GuildID)
	if err != nil {
		return ListForumsOutput{}, err
	}
	channels, err := c.client.GuildChannels(ctx, guildID)
	if err != nil {
		return ListForumsOutput{}, fail("list_forums", err)
	}
	if c.channelID != "" {
		forum, err := c.forumFor(ctx, guildID, "")
		if err != nil {
			return ListForumsOutput{}, err
		}
		channels = []*discordgo.Channel{forum}
	}
	query := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(input.Query), "#"))
	output := ListForumsOutput{Forums: []Forum{}}
	for _, channel := range channels {
		if channel.Type == discordgo.ChannelTypeGuildForum && strings.Contains(strings.ToLower(channel.Name), query) {
			output.Forums = append(output.Forums, renderForum(channel, guildID))
		}
	}
	sort.Slice(output.Forums, func(i, j int) bool { return output.Forums[i].Name < output.Forums[j].Name })
	return output, nil
}

// ListForumPostsInput chooses active posts or a page of archived posts.
type ListForumPostsInput struct {
	Channel string `json:"channel" jsonschema:"Forum channel ID, name, or #name. Ignored when the client is pinned to a channel."`
	GuildID string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	State   string `json:"state,omitempty" jsonschema:"'active' (default) returns all active posts; 'archived' returns a page of archived posts."`
	Before  string `json:"before,omitempty" jsonschema:"Archived posts only: RFC3339 timestamp returned as next_before by the previous page."`
	Limit   int    `json:"limit,omitempty" jsonschema:"Archived page size, 2-100; defaults to 50. Active posts are returned together without pagination."`
}

// ForumPost is a discoverable post whose ID can be passed to message tools.
type ForumPost struct {
	ID               string   `json:"id"`
	Title            string   `json:"title"`
	ForumID          string   `json:"forum_id"`
	OwnerID          string   `json:"owner_id,omitempty"`
	AppliedTags      []string `json:"applied_tags"`
	Archived         bool     `json:"archived"`
	Locked           bool     `json:"locked"`
	ArchiveTimestamp string   `json:"archive_timestamp,omitempty"`
}

// ListForumPostsOutput separates archive pagination from unpaged active posts.
type ListForumPostsOutput struct {
	ForumID    string      `json:"forum_id"`
	State      string      `json:"state"`
	Posts      []ForumPost `json:"posts"`
	HasMore    bool        `json:"has_more"`
	NextBefore string      `json:"next_before,omitempty"`
}

// GetForum returns current guidelines and available tags without using stale metadata.
func (c *Client) GetForum(ctx context.Context, input ForumInput) (Forum, error) {
	channel, err := c.forumFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return Forum{}, err
	}
	return renderForum(channel, channel.GuildID), nil
}

func renderForum(channel *discordgo.Channel, guildID string) Forum {
	return Forum{
		ID: channel.ID, Name: channel.Name, GuildID: guildID,
		Guidelines:    channel.Topic,
		AvailableTags: append([]discordgo.ForumTag{}, channel.AvailableTags...),
		RequiresTag:   channel.Flags&discordgo.ChannelFlagRequireTag != 0,
	}
}

// forumFor checks the selected scope and fetches mutable forum metadata afresh.
func (c *Client) forumFor(ctx context.Context, guildID, reference string) (*discordgo.Channel, error) {
	resolvedGuild, err := c.resolveGuild(guildID)
	if err != nil {
		return nil, err
	}
	channel, err := c.channelFor(ctx, resolvedGuild, reference)
	if err != nil {
		return nil, err
	}
	if channel.Type != discordgo.ChannelTypeGuildForum {
		return nil, errors.New("this tool needs a forum channel, not an individual post or text channel; use list_channels to find a forum")
	}
	fresh, err := c.client.Channel(ctx, channel.ID)
	if err != nil {
		return nil, fail("get_forum", err)
	}
	if fresh.GuildID != resolvedGuild || fresh.Type != discordgo.ChannelTypeGuildForum {
		return nil, errors.New("the selected channel is not a forum in the configured server")
	}
	return fresh, nil
}

// ListForumPosts lists posts only from the selected forum.
func (c *Client) ListForumPosts(ctx context.Context, input ListForumPostsInput) (ListForumPostsOutput, error) {
	state := strings.ToLower(strings.TrimSpace(input.State))
	if state == "" {
		state = "active"
	}
	if state != "active" && state != "archived" {
		return ListForumPostsOutput{}, errors.New("state must be 'active' or 'archived'")
	}
	if input.Before != "" {
		if state != "archived" {
			return ListForumPostsOutput{}, errors.New("before is only supported for archived posts")
		}
		if _, err := time.Parse(time.RFC3339Nano, input.Before); err != nil {
			return ListForumPostsOutput{}, errors.New("before must be an RFC3339 timestamp from next_before")
		}
	}
	forum, err := c.forumFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return ListForumPostsOutput{}, err
	}
	var posts []*discordgo.Channel
	output := ListForumPostsOutput{ForumID: forum.ID, State: state, Posts: []ForumPost{}}
	if state == "active" {
		posts, err = c.client.ActiveThreads(ctx, forum.GuildID)
	} else {
		var page *discordgo.ThreadsList
		page, err = c.client.ArchivedThreads(ctx, forum.ID, input.Before, max(2, clampLimit(input.Limit, 50, 100)))
		if err == nil {
			posts = page.Threads
			output.HasMore = page.HasMore
			if page.HasMore && len(posts) > 0 && posts[len(posts)-1].ThreadMetadata != nil {
				output.NextBefore = posts[len(posts)-1].ThreadMetadata.ArchiveTimestamp.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	if err != nil {
		return ListForumPostsOutput{}, fail("list_forum_posts", err)
	}
	for _, post := range posts {
		if post.ParentID != forum.ID || post.Type != discordgo.ChannelTypeGuildPublicThread || post.GuildID != forum.GuildID {
			continue
		}
		output.Posts = append(output.Posts, renderForumPost(post))
	}
	if state == "active" {
		sort.Slice(output.Posts, func(i, j int) bool { return output.Posts[i].ID > output.Posts[j].ID })
	}
	return output, nil
}

func renderForumPost(channel *discordgo.Channel) ForumPost {
	post := ForumPost{
		ID: channel.ID, Title: channel.Name, ForumID: channel.ParentID, OwnerID: channel.OwnerID,
		AppliedTags: append([]string{}, channel.AppliedTags...),
	}
	if metadata := channel.ThreadMetadata; metadata != nil {
		post.Archived, post.Locked = metadata.Archived, metadata.Locked
		if !metadata.ArchiveTimestamp.IsZero() {
			post.ArchiveTimestamp = metadata.ArchiveTimestamp.UTC().Format(time.RFC3339Nano)
		}
	}
	return post
}
