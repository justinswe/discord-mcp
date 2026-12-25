package discordmcp

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// CreateForumTagInput adds a reusable tag definition to a forum.
type CreateForumTagInput struct {
	Channel   string `json:"channel" jsonschema:"Forum channel ID, name, or #name."`
	GuildID   string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	Name      string `json:"name" jsonschema:"New tag name, 1-20 characters. Existing names are rejected."`
	EmojiName string `json:"emoji_name,omitempty" jsonschema:"Optional Unicode emoji. Mutually exclusive with emoji_id."`
	EmojiID   string `json:"emoji_id,omitempty" jsonschema:"Optional existing custom emoji ID. Mutually exclusive with emoji_name."`
	Moderated bool   `json:"moderated,omitempty" jsonschema:"Whether applying this tag requires Manage Threads. Defaults to false."`
}

type CreateForumTagOutput struct {
	ForumID string             `json:"forum_id"`
	Tag     discordgo.ForumTag `json:"tag"`
}

// CreateForumTag preserves existing definitions; the API replaces the whole list.
// Changes from this client are serialized, but external edits are not atomic with it.
func (c *Client) CreateForumTag(ctx context.Context, input CreateForumTagInput) (CreateForumTagOutput, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 20 {
		return CreateForumTagOutput{}, errors.New("tag name must be 1-20 characters")
	}
	if input.EmojiName != "" && input.EmojiID != "" {
		return CreateForumTagOutput{}, errors.New("choose emoji_name or emoji_id, not both")
	}
	c.tagMu.Lock()
	defer c.tagMu.Unlock()
	forum, err := c.forumFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return CreateForumTagOutput{}, err
	}
	if len(forum.AvailableTags) >= 20 {
		return CreateForumTagOutput{}, errors.New("this forum already has the maximum of 20 tag definitions")
	}
	for _, tag := range forum.AvailableTags {
		if strings.EqualFold(tag.Name, name) {
			return CreateForumTagOutput{}, errors.New("a tag with this name already exists; use its ID from get_forum")
		}
	}
	tags := append([]discordgo.ForumTag{}, forum.AvailableTags...)
	tags = append(tags, discordgo.ForumTag{Name: name, EmojiName: input.EmojiName, EmojiID: input.EmojiID, Moderated: input.Moderated})
	updated, err := c.client.EditChannel(ctx, forum.ID, &discordgo.ChannelEdit{AvailableTags: &tags})
	if err != nil {
		mapped := fail("create_forum_tag", err)
		if errors.Is(mapped, ErrForbidden) {
			return CreateForumTagOutput{}, errors.Wrap(mapped, "creating tag definitions requires Manage Channels in this forum")
		}
		return CreateForumTagOutput{}, mapped
	}
	c.invalidateChannels(forum.GuildID)
	for _, tag := range updated.AvailableTags {
		if tag.Name == name {
			return CreateForumTagOutput{ForumID: forum.ID, Tag: tag}, nil
		}
	}
	return CreateForumTagOutput{}, errors.New("the tag may have been created but was not returned; inspect get_forum before retrying")
}

// SetForumPostTagsInput explicitly replaces a bot-authored post's tags.
type SetForumPostTagsInput struct {
	Channel string   `json:"channel" jsonschema:"Parent forum channel ID, name, or #name."`
	GuildID string   `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	PostID  string   `json:"post_id" jsonschema:"ID of a post created by this bot."`
	Tags    []string `json:"tags" jsonschema:"Replacement list of up to five existing tag IDs or names. An empty list removes all tags."`
}

func (c *Client) SetForumPostTags(ctx context.Context, input SetForumPostTagsInput) (ForumPost, error) {
	post, err := c.ownedPostFor(ctx, ForumPostInput{Channel: input.Channel, GuildID: input.GuildID, PostID: input.PostID})
	if err != nil {
		return ForumPost{}, err
	}
	forum, err := c.client.Channel(ctx, post.ParentID)
	if err != nil {
		return ForumPost{}, fail("get_forum", err)
	}
	tags, err := resolvePostTags(forum, input.Tags)
	if err != nil {
		return ForumPost{}, err
	}
	updated, err := c.client.EditChannel(ctx, post.ID, &discordgo.ChannelEdit{AppliedTags: &tags})
	if err != nil {
		return ForumPost{}, fail("set_forum_post_tags", err)
	}
	c.invalidateChannels(post.GuildID)
	return renderForumPost(updated), nil
}
