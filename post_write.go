package discordmcp

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// CreateForumPostInput publishes one titled post and its starter message.
type CreateForumPostInput struct {
	Channel string   `json:"channel" jsonschema:"Forum channel ID, name, or #name. Ignored when the client is pinned to a channel."`
	GuildID string   `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	Title   string   `json:"title" jsonschema:"Post title, 1-100 characters."`
	Content string   `json:"content" jsonschema:"Starter message, up to 2000 characters. Discord Markdown is preserved. Use send_message for additional replies."`
	Tags    []string `json:"tags,omitempty" jsonschema:"Up to five existing tag IDs or names from get_forum. Required when the forum requires a tag."`
}

// CreateForumPostOutput identifies the post and the actual returned starter message.
type CreateForumPostOutput struct {
	ForumID   string `json:"forum_id"`
	PostID    string `json:"post_id"`
	MessageID string `json:"message_id"`
	URL       string `json:"url"`
}

func (c *Client) CreateForumPost(ctx context.Context, input CreateForumPostInput) (CreateForumPostOutput, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" || utf8.RuneCountInString(title) > 100 {
		return CreateForumPostOutput{}, errors.New("title must be 1-100 characters")
	}
	if strings.TrimSpace(input.Content) == "" || utf8.RuneCountInString(input.Content) > MessageLimit {
		return CreateForumPostOutput{}, errors.New("starter content must be 1-2000 characters; use send_message for additional replies after creating the post")
	}
	forum, err := c.forumFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return CreateForumPostOutput{}, err
	}
	tags, err := resolvePostTags(forum, input.Tags)
	if err != nil {
		return CreateForumPostOutput{}, err
	}
	if len(tags) == 0 && forum.Flags&discordgo.ChannelFlagRequireTag != 0 {
		return CreateForumPostOutput{}, errors.New("this forum requires a tag; select an existing tag from get_forum")
	}
	created, err := c.client.CreateForumPost(ctx, forum.ID, title, tags, &discordgo.MessageSend{Content: input.Content})
	if err != nil {
		return CreateForumPostOutput{}, fail("create_forum_post", err)
	}
	c.invalidateChannels(forum.GuildID)
	if created.ID == "" || created.Message == nil || created.Message.ID == "" {
		return CreateForumPostOutput{}, errors.New("Discord may have created the post but returned incomplete IDs; list posts before retrying")
	}
	return CreateForumPostOutput{
		ForumID: forum.ID, PostID: created.ID, MessageID: created.Message.ID,
		URL: fmt.Sprintf("https://discord.com/channels/%s/%s/%s", forum.GuildID, created.ID, created.Message.ID),
	}, nil
}

func resolvePostTags(forum *discordgo.Channel, references []string) ([]string, error) {
	if len(references) > 5 {
		return nil, errors.New("a post can have at most five tags")
	}
	resolved := []string{}
	for _, reference := range references {
		wanted := strings.TrimSpace(reference)
		id := ""
		for _, tag := range forum.AvailableTags {
			if tag.ID == wanted {
				id = tag.ID
				break
			}
		}
		if id == "" {
			for _, tag := range forum.AvailableTags {
				if strings.EqualFold(tag.Name, wanted) {
					if id != "" {
						return nil, errors.New("tag name is ambiguous; use its ID from get_forum")
					}
					id = tag.ID
				}
			}
		}
		if id == "" {
			return nil, errors.New("tag was not found in this forum; inspect available tags with get_forum")
		}
		duplicate := false
		for _, prior := range resolved {
			duplicate = duplicate || prior == id
		}
		if !duplicate {
			resolved = append(resolved, id)
		}
	}
	return resolved, nil
}

func (c *Client) invalidateChannels(guildID string) {
	c.mu.Lock()
	delete(c.channels, guildID)
	c.mu.Unlock()
}

// ForumPostInput identifies a post inside a forum container.
type ForumPostInput struct {
	Channel string `json:"channel" jsonschema:"Parent forum channel ID, name, or #name. Ignored when the client is pinned to a channel."`
	GuildID string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	PostID  string `json:"post_id" jsonschema:"Forum post ID returned by create_forum_post or list_forum_posts."`
}

type DeleteForumPostOutput struct {
	PostID  string `json:"post_id"`
	Deleted bool   `json:"deleted"`
}

// postFor verifies that a post belongs to the selected forum and server.
func (c *Client) postFor(ctx context.Context, input ForumPostInput) (*discordgo.Channel, error) {
	if !isSnowflake(input.PostID) {
		return nil, errors.New("post_id must be a Discord post ID from list_forum_posts or create_forum_post")
	}
	forum, err := c.forumFor(ctx, input.GuildID, input.Channel)
	if err != nil {
		return nil, err
	}
	post, err := c.client.Channel(ctx, input.PostID)
	if err != nil {
		return nil, fail("get_forum_post", err)
	}
	if post.Type != discordgo.ChannelTypeGuildPublicThread || post.ParentID != forum.ID || post.GuildID != forum.GuildID {
		return nil, errors.New("post_id must identify a post inside the selected forum")
	}
	return post, nil
}

func (c *Client) ownedPostFor(ctx context.Context, input ForumPostInput) (*discordgo.Channel, error) {
	post, err := c.postFor(ctx, input)
	if err != nil {
		return nil, err
	}
	self, err := c.client.Self(ctx)
	if err != nil {
		return nil, fail("verify_post_owner", err)
	}
	if post.OwnerID != self.ID {
		return nil, errors.New("this operation is restricted to posts created by this bot")
	}
	return post, nil
}

// DeleteForumPost removes an entire bot-authored post. MCP registration is opt-in.
func (c *Client) DeleteForumPost(ctx context.Context, input ForumPostInput) (DeleteForumPostOutput, error) {
	post, err := c.ownedPostFor(ctx, input)
	if err != nil {
		return DeleteForumPostOutput{}, err
	}
	if err := c.client.DeleteChannel(ctx, post.ID); err != nil {
		return DeleteForumPostOutput{}, fail("delete_forum_post", err)
	}
	c.invalidateChannels(post.GuildID)
	return DeleteForumPostOutput{PostID: post.ID, Deleted: true}, nil
}
