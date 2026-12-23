package discordmcp

import "context"

// ReadForumPostInput selects a post and a page of its message history.
type ReadForumPostInput struct {
	Channel        string `json:"channel" jsonschema:"Parent forum channel ID, name, or #name."`
	GuildID        string `json:"guild_id,omitempty" jsonschema:"Discord server ID. Ignored when the client is scoped to one guild."`
	PostID         string `json:"post_id" jsonschema:"Post ID returned by list_forum_posts or create_forum_post."`
	Limit          int    `json:"limit,omitempty" jsonschema:"Message page size, 1-100; defaults to 50."`
	Before         string `json:"before,omitempty" jsonschema:"Message ID for the next page of older messages."`
	ResponseFormat string `json:"response_format,omitempty" jsonschema:"'concise' (default) or 'detailed' for author IDs, reactions and attachment URLs/types."`
}

type ReadForumPostOutput struct {
	Post     ForumPost `json:"post"`
	Messages []Message `json:"messages"`
	Note     string    `json:"note,omitempty"`
}

// ReadForumPost combines fresh post metadata with scoped message history.
func (c *Client) ReadForumPost(ctx context.Context, input ReadForumPostInput) (ReadForumPostOutput, error) {
	post, err := c.postFor(ctx, ForumPostInput{Channel: input.Channel, GuildID: input.GuildID, PostID: input.PostID})
	if err != nil {
		return ReadForumPostOutput{}, err
	}
	history, err := c.Channel(post.ID).ReadMessages(ctx, ReadMessagesInput{
		Channel: post.ID, GuildID: post.GuildID, Limit: input.Limit, Before: input.Before, ResponseFormat: input.ResponseFormat,
	})
	if err != nil {
		return ReadForumPostOutput{}, err
	}
	return ReadForumPostOutput{Post: renderForumPost(post), Messages: history.Messages, Note: history.Note}, nil
}
