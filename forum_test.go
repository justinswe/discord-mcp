package discordmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newOfflineForumClient(t *testing.T) (*Client, *offlineTransport) {
	t.Helper()
	client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildForum)
	transport.responses["GET /api/v9/channels/100000000000000001"] = offlineResponse{http.StatusOK,
		`{"id":"100000000000000001","guild_id":"g1","name":"discussion","type":15,
		"topic":"Share updates","flags":16,"available_tags":[{"id":"tag1","name":"News","moderated":false}]}`}
	return client, transport
}

func TestGetForumUsesFreshMetadataAndChannelScope(t *testing.T) {
	client, _ := newOfflineForumClient(t)
	session := connectClient(t, client)
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "get_forum", Arguments: map[string]any{"channel": "updates", "guild_id": "g2"},
	})
	require.NoError(t, err)
	require.False(t, result.IsError)
	encoded, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var forum Forum
	require.NoError(t, json.Unmarshal(encoded, &forum))
	assert.Equal(t, "g1", forum.GuildID)
	assert.Equal(t, "discussion", forum.Name)
	assert.Equal(t, "Share updates", forum.Guidelines)
	require.Len(t, forum.AvailableTags, 1)
	assert.Equal(t, "tag1", forum.AvailableTags[0].ID)
	assert.True(t, forum.RequiresTag)

	textClient, _ := newOfflineMessageClient(t, discordgo.ChannelTypeGuildText)
	_, err = textClient.GetForum(context.Background(), ForumInput{Channel: "general"})
	assert.ErrorContains(t, err, "needs a forum channel")
}

func TestListForumsFindsNamesWithinScope(t *testing.T) {
	client, _ := newOfflineForumClient(t)
	output, err := client.ListForums(context.Background(), ListForumsInput{Query: "#DISCUSS", GuildID: "g2"})
	require.NoError(t, err)
	require.Len(t, output.Forums, 1)
	assert.Equal(t, "discussion", output.Forums[0].Name)

	output, err = client.ListForums(context.Background(), ListForumsInput{Query: "missing"})
	require.NoError(t, err)
	assert.Empty(t, output.Forums)
}

func TestListForumPostsFiltersActivePostsByForum(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	transport.responses["GET /api/v9/guilds/g1/threads/active"] = offlineResponse{http.StatusOK,
		`{"threads":[
		{"id":"200000000000000001","guild_id":"g1","parent_id":"100000000000000001","type":11,"name":"Update","applied_tags":["tag1"]},
		{"id":"200000000000000002","guild_id":"g1","parent_id":"100000000000000002","type":11,"name":"Elsewhere"}
		]}`}

	output, err := client.ListForumPosts(context.Background(), ListForumPostsInput{Channel: "discussion"})

	require.NoError(t, err)
	require.Len(t, output.Posts, 1)
	assert.Equal(t, "200000000000000001", output.Posts[0].ID)
	assert.Equal(t, []string{"tag1"}, output.Posts[0].AppliedTags)
	assert.False(t, output.HasMore)
}

func TestListForumPostsPreservesArchivedCursorPrecision(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	transport.responses["GET /api/v9/channels/100000000000000001/threads/archived/public"] = offlineResponse{http.StatusOK,
		`{"threads":[{"id":"200000000000000001","guild_id":"g1","parent_id":"100000000000000001","type":11,
		"name":"Earlier update","thread_metadata":{"archived":true,"archive_timestamp":"2026-01-02T03:04:05.123Z"}}],"has_more":true}`}

	output, err := client.ListForumPosts(context.Background(), ListForumPostsInput{
		Channel: "discussion", State: "archived", Before: "2026-01-02T03:04:05.987Z", Limit: 1,
	})

	require.NoError(t, err)
	require.Len(t, output.Posts, 1)
	assert.True(t, output.Posts[0].Archived)
	assert.True(t, output.HasMore)
	assert.Equal(t, "2026-01-02T03:04:05.123Z", output.NextBefore)
	last := transport.requests[len(transport.requests)-1]
	assert.Equal(t, "2026-01-02T03:04:05.987Z", last.query.Get("before"))
	assert.Equal(t, "2", last.query.Get("limit"))
}

func TestResolveChannelRejectsAmbiguousPostNames(t *testing.T) {
	client := newFakeClient()
	client.threads = append(client.threads, &discordgo.Channel{
		ID: "200000000000000002", Name: "standup", Type: discordgo.ChannelTypeGuildPublicThread,
	})
	_, err := newClient(client).resolveChannel(context.Background(), "g1", "standup")
	assert.ErrorContains(t, err, "ambiguous")
}
