package discordmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// offlineTransport exercises the real Discord adapter without network access.
type offlineTransport struct {
	mu        sync.Mutex
	responses map[string]offlineResponse
	requests  []offlineRequest
}

type offlineResponse struct {
	status int
	body   string
}

type offlineRequest struct {
	method string
	path   string
	query  url.Values
	body   []byte
}

func (transport *offlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte
	if request.Body != nil {
		var err error
		body, err = io.ReadAll(request.Body)
		if err != nil {
			return nil, err
		}
		_ = request.Body.Close()
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	transport.requests = append(transport.requests, offlineRequest{
		method: request.Method,
		path:   request.URL.Path,
		query:  request.URL.Query(),
		body:   body,
	})
	response, ok := transport.responses[request.Method+" "+request.URL.Path]
	if !ok {
		return nil, fmt.Errorf("unexpected offline HTTP request: %s %s", request.Method, request.URL.Path)
	}
	return &http.Response{
		StatusCode: response.status,
		Status:     fmt.Sprintf("%d %s", response.status, http.StatusText(response.status)),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(response.body)),
		Request:    request,
	}, nil
}

func (transport *offlineTransport) messageRequests() []offlineRequest {
	transport.mu.Lock()
	defer transport.mu.Unlock()
	var requests []offlineRequest
	for _, request := range transport.requests {
		if strings.Contains(request.path, "/messages") {
			requests = append(requests, request)
		}
	}
	return requests
}

func newOfflineMessageClient(t *testing.T, channelType discordgo.ChannelType) (*Client, *offlineTransport) {
	t.Helper()
	transport := &offlineTransport{responses: map[string]offlineResponse{
		"GET /api/v9/guilds/g1/channels": {http.StatusOK, fmt.Sprintf(`[
			{"id":"100000000000000001","name":"general","type":%d},
			{"id":"100000000000000002","name":"updates","type":0}
		]`, channelType)},
		"GET /api/v9/guilds/g1/threads/active": {http.StatusOK, `{"threads":[],"members":[]}`},
		"GET /api/v9/channels/100000000000000001/messages": {http.StatusOK,
			`[{"id":"m1","content":"**bold** *italic* [link](https://example.com)","author":{"id":"u1","username":"ada"}}]`},
		"GET /api/v9/channels/100000000000000001/messages/m1":    {http.StatusOK, `{"id":"m1","content":"hello"}`},
		"DELETE /api/v9/channels/100000000000000001/messages/m1": {http.StatusNoContent, ""},
		"POST /api/v9/channels/100000000000000001/messages":      {http.StatusOK, `{"id":"m2"}`},
		"GET /api/v9/guilds/g1/messages/search":                  {http.StatusOK, `{"total_results":0,"messages":[]}`},
	}}
	session, err := discordgo.New("Bot offline-test-token")
	require.NoError(t, err)
	session.Client = &http.Client{Transport: transport}
	client, err := New(Options{Session: session, GuildID: "g1", AllowDeleteMessage: true})
	require.NoError(t, err)
	return client.Channel("100000000000000001"), transport
}

func TestPinnedSearchHTTPAlwaysUsesThePinnedChannel(t *testing.T) {
	for _, input := range []SearchMessagesInput{
		{},
		{Query: "hello"},
		{Channel: "updates"},
		{GuildID: "g2", Channel: "300000000000000009", Query: "hello"},
	} {
		t.Run(fmt.Sprintf("%+v", input), func(t *testing.T) {
			client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildText)
			session := connectClient(t, client)
			arguments, err := json.Marshal(input)
			require.NoError(t, err)

			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: "search_messages", Arguments: json.RawMessage(arguments),
			})

			require.NoError(t, err)
			require.False(t, result.IsError)
			requests := transport.messageRequests()
			require.Len(t, requests, 1)
			assert.Equal(t, "/api/v9/guilds/g1/messages/search", requests[0].path)
			assert.Equal(t, []string{"100000000000000001"}, requests[0].query["channel_id"])
		})
	}
}

func TestReadMessagesHTTPUsesPinnedChannelAndPaging(t *testing.T) {
	for _, cursor := range []string{"before", "after", "around"} {
		t.Run(cursor, func(t *testing.T) {
			client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildText)
			input := ReadMessagesInput{Channel: "updates", Limit: 7}
			switch cursor {
			case "before":
				input.Before = "cursor1"
			case "after":
				input.After = "cursor1"
			case "around":
				input.Around = "cursor1"
			}

			output, err := client.ReadMessages(context.Background(), input)

			require.NoError(t, err)
			require.Len(t, output.Messages, 1)
			assert.Equal(t, "**bold** *italic* [link](https://example.com)", output.Messages[0].Content)
			requests := transport.messageRequests()
			require.Len(t, requests, 1)
			assert.Equal(t, http.MethodGet, requests[0].method)
			assert.Equal(t, "/api/v9/channels/100000000000000001/messages", requests[0].path)
			assert.Equal(t, url.Values{"limit": {"7"}, cursor: {"cursor1"}}, requests[0].query)
		})
	}
}

func TestSendMessageHTTPPreservesMarkdown(t *testing.T) {
	client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildText)
	const content = "**bold** *italic* [link](https://example.com)\n`code`"

	output, err := client.SendMessage(context.Background(), SendMessageInput{Channel: "updates", Content: content})

	require.NoError(t, err)
	assert.Equal(t, []string{"m2"}, output.MessageIDs)
	requests := transport.messageRequests()
	require.Len(t, requests, 1)
	var payload discordgo.MessageSend
	require.NoError(t, json.Unmarshal(requests[0].body, &payload))
	assert.Equal(t, content, payload.Content)
	require.NotNil(t, payload.AllowedMentions)
	assert.NotContains(t, payload.AllowedMentions.Parse, discordgo.AllowedMentionTypeEveryone)
}

func TestDeleteMessageHTTPReportsSuccessAndFailuresThroughMCP(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildText)
			body := ""
			if status != http.StatusNoContent {
				body = `{"message":"request rejected","code":50013}`
			}
			transport.responses["DELETE /api/v9/channels/100000000000000001/messages/m1"] = offlineResponse{
				status, body,
			}
			session := connectClient(t, client)

			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: "delete_message", Arguments: map[string]any{"channel": "updates", "message_id": "m1"},
			})

			require.NoError(t, err)
			if status == http.StatusNoContent {
				require.False(t, result.IsError)
				encoded, err := json.Marshal(result.StructuredContent)
				require.NoError(t, err)
				var output DeleteMessageOutput
				require.NoError(t, json.Unmarshal(encoded, &output))
				assert.Equal(t, DeleteMessageOutput{Channel: "#general", MessageID: "m1", Deleted: true}, output)
			} else {
				text := errorText(t, result)
				assert.Contains(t, text, "delete_message failed")
				encoded, err := json.Marshal(result.StructuredContent)
				require.NoError(t, err)
				var output DeleteMessageOutput
				require.NoError(t, json.Unmarshal(encoded, &output))
				assert.False(t, output.Deleted, "a failed deletion must not report success")
				if status == http.StatusUnauthorized || status == http.StatusForbidden {
					assert.Contains(t, text, "Do not retry")
				}
			}
			requests := transport.messageRequests()
			require.Len(t, requests, 1, "authentication and permission failures must not retry")
			assert.Equal(t, http.MethodDelete, requests[0].method)
			assert.Equal(t, "/api/v9/channels/100000000000000001/messages/m1", requests[0].path)
		})
	}
}

func TestForumParentsRejectMessageOperationsBeforeHTTP(t *testing.T) {
	client, transport := newOfflineMessageClient(t, discordgo.ChannelTypeGuildForum)
	session := connectClient(t, client)
	for _, test := range []struct {
		name string
		args map[string]any
	}{
		{"read_messages", map[string]any{"channel": "general"}},
		{"get_message", map[string]any{"channel": "general", "message_id": "m1"}},
		{"send_message", map[string]any{"channel": "general", "content": "hello"}},
		{"edit_message", map[string]any{"channel": "general", "message_id": "m1", "content": "hello"}},
		{"delete_message", map[string]any{"channel": "general", "message_id": "m1"}},
		{"add_reaction", map[string]any{"channel": "general", "message_id": "m1", "emoji": "👍"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
				Name: test.name, Arguments: test.args,
			})

			require.NoError(t, err)
			assert.Contains(t, errorText(t, result), "forum post's thread ID")
			assert.Empty(t, transport.messageRequests(), "a forum container must never reach a message endpoint")
		})
	}
}
