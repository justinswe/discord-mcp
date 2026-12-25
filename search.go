package discordmcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/justinswe/discord-mcp/internal/discord"
	"github.com/justinswe/std/errors"
)

// SearchMessagesInput filters a message search. At least one of Query, AuthorID,
// or Channel is required unless the client is scoped to a channel.
type SearchMessagesInput struct {
	Query          string `json:"query,omitempty" jsonschema:"Text to find in message content, up to 1024 characters. At least one of query, author_id, or channel is required unless the client is scoped to a channel."`
	AuthorID       string `json:"author_id,omitempty" jsonschema:"Restrict results to this user ID. Message authors returned by read_messages carry their IDs in the detailed response format."`
	Channel        string `json:"channel,omitempty" jsonschema:"Restrict results to one channel: an ID, a name, or #name. Ignored when the client is scoped to one channel."`
	GuildID        string `json:"guild_id,omitempty" jsonschema:"Discord server ID to search. Ignored when the client is scoped to one guild."`
	Sort           string `json:"sort,omitempty" jsonschema:"'relevance' (default) or 'timestamp' for newest first."`
	Limit          int    `json:"limit,omitempty" jsonschema:"How many results to return, 1-25. Defaults to 25."`
	Offset         int    `json:"offset,omitempty" jsonschema:"Skip this many results to page through matches. Maximum 9975."`
	ResponseFormat string `json:"response_format,omitempty" jsonschema:"'concise' (default) or 'detailed' for author IDs, reactions, and attachment URLs."`
}

// SearchMessagesOutput is one page of search hits across the guild.
type SearchMessagesOutput struct {
	Guild        string    `json:"guild_id"`
	TotalResults int       `json:"total_results"`
	Messages     []Message `json:"messages"`
	Note         string    `json:"note,omitempty"`
}

// SearchMessages searches a guild, restricted to the pinned channel when set.
func (c *Client) SearchMessages(ctx context.Context, input SearchMessagesInput) (SearchMessagesOutput, error) {
	if input.Query == "" && input.AuthorID == "" && input.Channel == "" && c.channelID == "" {
		return SearchMessagesOutput{}, errors.New("search_messages needs at least one filter. " +
			`Example: {"query": "deploy rollback", "sort": "timestamp"}`)
	}
	if len([]rune(input.Query)) > discord.SearchMaxQueryRune {
		return SearchMessagesOutput{}, errors.Errorf("query is limited to %d characters; shorten it to the distinctive words.",
			discord.SearchMaxQueryRune)
	}
	if input.Offset > discord.SearchMaxOffset {
		return SearchMessagesOutput{}, errors.Errorf("offset is limited to %d. Narrow the search with author_id or channel instead of paging further.",
			discord.SearchMaxOffset)
	}
	guildID, err := c.resolveGuild(input.GuildID)
	if err != nil {
		return SearchMessagesOutput{}, err
	}
	query, err := c.buildSearchQuery(ctx, guildID, input)
	if err != nil {
		return SearchMessagesOutput{}, err
	}
	found, err := c.searchWithRetry(ctx, guildID, query)
	if errors.Is(err, discord.ErrIndexWarming) {
		return SearchMessagesOutput{}, errors.New("Discord is still building the search index for this server, which is normal on the first search. " +
			"Retry this same call in a few seconds, or read the channel directly if you know it.")
	}
	if err != nil {
		return SearchMessagesOutput{}, fail("search_messages", err)
	}
	output := SearchMessagesOutput{
		Guild:        guildID,
		TotalResults: found.TotalResults,
		// Search spans channels, so every hit is labeled with its own channel.
		Messages: renderMessages(found.Messages, detailed(input.ResponseFormat), ""),
	}
	output.Note = searchNote(found.TotalResults, len(output.Messages), query.Offset)
	return output, nil
}

// buildSearchQuery maps search input onto Discord's search parameters.
func (c *Client) buildSearchQuery(ctx context.Context, guildID string, input SearchMessagesInput) (discord.SearchQuery, error) {
	query := discord.SearchQuery{
		Content: input.Query,
		SortBy:  strings.ToLower(strings.TrimSpace(input.Sort)),
		Limit:   clampLimit(input.Limit, discord.SearchMaxLimit, discord.SearchMaxLimit),
		Offset:  input.Offset,
	}
	if query.SortBy != "" && query.SortBy != "relevance" && query.SortBy != "timestamp" {
		return query, errors.Errorf("sort must be 'relevance' or 'timestamp', got %q.", input.Sort)
	}
	if input.AuthorID != "" {
		query.AuthorIDs = []string{input.AuthorID}
	}
	if input.Channel == "" && c.channelID == "" {
		return query, nil
	}
	channel, err := c.channelFor(ctx, guildID, input.Channel)
	if err != nil {
		return query, err
	}
	query.ChannelIDs = []string{channel.ID}
	return query, nil
}

// searchWithRetry retries once while Discord builds the guild's search index.
func (c *Client) searchWithRetry(ctx context.Context, guildID string, query discord.SearchQuery) (discord.SearchResult, error) {
	result, err := c.client.Search(ctx, guildID, query)
	if !errors.Is(err, discord.ErrIndexWarming) {
		return result, err
	}
	select {
	case <-ctx.Done():
		return discord.SearchResult{}, ctx.Err()
	case <-time.After(c.retryDelay):
	}
	return c.client.Search(ctx, guildID, query)
}

// searchNote explains an empty result or how to reach the remaining matches.
func searchNote(total, shown, offset int) string {
	if shown == 0 {
		return "No matches. Try fewer or different words, drop a filter, or confirm the bot can read the channels you expect. " +
			"Search covers only channels the bot has permission to read."
	}
	if offset+shown >= total {
		return fmt.Sprintf("Showing all %d matches.", total)
	}
	return fmt.Sprintf("Showing %d of %d matches. For more, repeat with offset=%d, or narrow with author_id or channel.",
		shown, total, offset+shown)
}
