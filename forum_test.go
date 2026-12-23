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

func TestCreateForumPostPublishesTagsAndReturnsStarterID(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	transport.responses["POST /api/v9/channels/100000000000000001/threads"] = offlineResponse{http.StatusCreated,
		`{"id":"200000000000000001","parent_id":"100000000000000001","guild_id":"g1","type":11,"message":{"id":"m2"}}`}
	const content = "**bold** *italic* [link](https://example.com)"
	output, err := client.CreateForumPost(context.Background(), CreateForumPostInput{
		Channel: "discussion", Title: "An update", Content: content, Tags: []string{"News"},
	})
	require.NoError(t, err)
	assert.Equal(t, "200000000000000001", output.PostID)
	assert.Equal(t, "m2", output.MessageID)
	request := transport.requests[len(transport.requests)-1]
	var payload struct {
		Name        string                `json:"name"`
		AppliedTags []string              `json:"applied_tags"`
		Message     discordgo.MessageSend `json:"message"`
	}
	require.NoError(t, json.Unmarshal(request.body, &payload))
	assert.Equal(t, "An update", payload.Name)
	assert.Equal(t, []string{"tag1"}, payload.AppliedTags)
	assert.Equal(t, content, payload.Message.Content)
	assert.NotContains(t, payload.Message.AllowedMentions.Parse, discordgo.AllowedMentionTypeEveryone)
}

func TestCreateForumPostRequiresTagsWhenForumDoes(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	_, err := client.CreateForumPost(context.Background(), CreateForumPostInput{
		Channel: "discussion", Title: "An update", Content: "hello",
	})
	assert.ErrorContains(t, err, "requires a tag")
	for _, request := range transport.requests {
		assert.NotEqual(t, http.MethodPost, request.method)
	}
}

func TestDeleteForumPostChecksOwnerAndChannelType(t *testing.T) {
	for _, test := range []struct {
		name    string
		owner   string
		postID  string
		allowed bool
	}{
		{"own post", "bot", "200000000000000001", true},
		{"another author", "other", "200000000000000001", false},
		{"forum container", "bot", "100000000000000001", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, transport := newOfflineForumClient(t)
			transport.responses["GET /api/v9/users/@me"] = offlineResponse{http.StatusOK, `{"id":"bot"}`}
			transport.responses["GET /api/v9/channels/200000000000000001"] = offlineResponse{http.StatusOK,
				`{"id":"200000000000000001","parent_id":"100000000000000001","guild_id":"g1","type":11,"owner_id":"` + test.owner + `"}`}
			transport.responses["DELETE /api/v9/channels/200000000000000001"] = offlineResponse{http.StatusOK, `{"id":"200000000000000001"}`}
			output, err := client.DeleteForumPost(context.Background(), ForumPostInput{Channel: "discussion", PostID: test.postID})
			if test.allowed {
				require.NoError(t, err)
				assert.True(t, output.Deleted)
			} else {
				require.Error(t, err)
				for _, request := range transport.requests {
					assert.NotEqual(t, http.MethodDelete, request.method)
				}
			}
		})
	}
}

func TestDeleteForumPostToolIsOptIn(t *testing.T) {
	client, _ := newOfflineForumClient(t)
	assert.NotContains(t, toolsOf(t, connectClient(t, client)), "delete_forum_post")
	client.allowDeleteForumPost = true
	tool := toolsOf(t, connectClient(t, client))["delete_forum_post"]
	require.NotNil(t, tool)
	assert.True(t, *tool.Annotations.DestructiveHint)
}

func TestCreateForumTagPreservesExistingDefinitions(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	transport.responses["PATCH /api/v9/channels/100000000000000001"] = offlineResponse{http.StatusOK,
		`{"id":"100000000000000001","available_tags":[{"id":"tag1","name":"News"},{"id":"tag2","name":"Progress"}]}`}
	output, err := client.CreateForumTag(context.Background(), CreateForumTagInput{Channel: "discussion", Name: "Progress"})
	require.NoError(t, err)
	assert.Equal(t, "tag2", output.Tag.ID)
	var payload struct {
		Tags []discordgo.ForumTag `json:"available_tags"`
	}
	require.NoError(t, json.Unmarshal(transport.requests[len(transport.requests)-1].body, &payload))
	require.Len(t, payload.Tags, 2)
	assert.Equal(t, "tag1", payload.Tags[0].ID)
	assert.Equal(t, "Progress", payload.Tags[1].Name)
}

func TestSetForumPostTagsSendsAnExplicitEmptyList(t *testing.T) {
	client, transport := newOfflineForumClient(t)
	transport.responses["GET /api/v9/users/@me"] = offlineResponse{http.StatusOK, `{"id":"bot"}`}
	transport.responses["GET /api/v9/channels/200000000000000001"] = offlineResponse{http.StatusOK,
		`{"id":"200000000000000001","parent_id":"100000000000000001","guild_id":"g1","type":11,"owner_id":"bot"}`}
	transport.responses["PATCH /api/v9/channels/200000000000000001"] = offlineResponse{http.StatusOK,
		`{"id":"200000000000000001","parent_id":"100000000000000001","guild_id":"g1","type":11,"applied_tags":[]}`}
	_, err := client.SetForumPostTags(context.Background(), SetForumPostTagsInput{
		Channel: "discussion", PostID: "200000000000000001", Tags: []string{},
	})
	require.NoError(t, err)
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(transport.requests[len(transport.requests)-1].body, &payload))
	assert.JSONEq(t, `[]`, string(payload["applied_tags"]))
}
