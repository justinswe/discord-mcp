package discordmcp

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/discord-mcp/internal/discord"
	"github.com/justinswe/std/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeClient is a discord.Client whose behavior each test sets per method.
type fakeClient struct {
	guilds        []*discordgo.UserGuild
	channels      []*discordgo.Channel
	threads       []*discordgo.Channel
	messages      []*discordgo.Message
	searchResult  discord.SearchResult
	searchErrs    []error
	searchCalls   int
	sendErrAfter  int // fail the send with this 0-based index onwards; negative never fails
	sentContents  []string
	channelsCalls int
	lookupByID    map[string]*discordgo.Channel
	err           error
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		guilds: []*discordgo.UserGuild{{ID: "g1", Name: "Test Guild"}},
		channels: []*discordgo.Channel{
			{ID: "100000000000000001", Name: "general", Type: discordgo.ChannelTypeGuildText, ParentID: "cat1"},
			{ID: "100000000000000002", Name: "dev", Type: discordgo.ChannelTypeGuildText, Topic: "engineering"},
			{ID: "cat1", Name: "Text Channels", Type: discordgo.ChannelTypeGuildCategory},
			{ID: "100000000000000003", Name: "voice", Type: discordgo.ChannelTypeGuildVoice},
		},
		threads:      []*discordgo.Channel{{ID: "200000000000000001", Name: "standup", Type: discordgo.ChannelTypeGuildPublicThread}},
		sendErrAfter: -1,
		lookupByID:   map[string]*discordgo.Channel{},
	}
}

func (f *fakeClient) Self(context.Context) (*discordgo.User, error) {
	return &discordgo.User{ID: "bot", Username: "testbot"}, nil
}

func (f *fakeClient) MessageContentApproved(context.Context) (bool, error) { return true, nil }

func (f *fakeClient) Guilds(context.Context) ([]*discordgo.UserGuild, error) {
	return f.guilds, f.err
}

func (f *fakeClient) GuildChannels(context.Context, string) ([]*discordgo.Channel, error) {
	f.channelsCalls++
	return f.channels, f.err
}

func (f *fakeClient) ActiveThreads(context.Context, string) ([]*discordgo.Channel, error) {
	return f.threads, nil
}

func (f *fakeClient) ArchivedThreads(context.Context, string, string, int) (*discordgo.ThreadsList, error) {
	return &discordgo.ThreadsList{}, f.err
}

func (f *fakeClient) CreateForumPost(context.Context, string, string, []string, *discordgo.MessageSend) (*discord.ForumPostCreation, error) {
	return &discord.ForumPostCreation{}, f.err
}

func (f *fakeClient) DeleteChannel(context.Context, string) error { return f.err }

func (f *fakeClient) EditChannel(context.Context, string, *discordgo.ChannelEdit) (*discordgo.Channel, error) {
	return &discordgo.Channel{}, f.err
}

func (f *fakeClient) Channel(_ context.Context, channelID string) (*discordgo.Channel, error) {
	if channel, ok := f.lookupByID[channelID]; ok {
		return channel, nil
	}
	return nil, errors.New("unknown channel")
}

func (f *fakeClient) Messages(context.Context, string, int, string, string, string) ([]*discordgo.Message, error) {
	return f.messages, f.err
}

func (f *fakeClient) Message(context.Context, string, string) (*discordgo.Message, error) {
	if len(f.messages) == 0 {
		return nil, errors.New("no message")
	}
	return f.messages[0], f.err
}

func (f *fakeClient) SendMessage(_ context.Context, _, content, _ string) (*discordgo.Message, error) {
	if f.sendErrAfter >= 0 && len(f.sentContents) >= f.sendErrAfter {
		return nil, errors.New("rate limited")
	}
	f.sentContents = append(f.sentContents, content)
	id := "m-attachment"
	if content != "" {
		id = "m" + content[:1]
	}
	return &discordgo.Message{ID: id}, nil
}

func (f *fakeClient) SendMessageWithFiles(ctx context.Context, channelID, content, replyTo string, _ []*discordgo.File) (*discordgo.Message, error) {
	return f.SendMessage(ctx, channelID, content, replyTo)
}

func (f *fakeClient) EditMessage(_ context.Context, _, messageID, _ string) (*discordgo.Message, error) {
	return &discordgo.Message{ID: messageID}, f.err
}

func (f *fakeClient) DeleteMessage(context.Context, string, string) error { return f.err }

func (f *fakeClient) AddReaction(context.Context, string, string, string) error { return f.err }

func (f *fakeClient) Search(context.Context, string, discord.SearchQuery) (discord.SearchResult, error) {
	index := f.searchCalls
	f.searchCalls++
	if index < len(f.searchErrs) {
		return discord.SearchResult{}, f.searchErrs[index]
	}
	return f.searchResult, nil
}

// clientWith builds a Client around the fake with an arbitrary scope.
func clientWith(client discord.Client, guildID string, allowDelete bool) *Client {
	return &Client{
		client:             client,
		guildID:            guildID,
		allowDeleteMessage: allowDelete,
		mu:                 &sync.Mutex{},
		tagMu:              &sync.Mutex{},
		channels:           map[string][]*discordgo.Channel{},
	}
}

// newClient builds a guild-scoped Client around the fake client.
func newClient(client discord.Client) *Client {
	return clientWith(client, "g1", false)
}

// TestIndexRetryDelayIsSane guards the production wait that tests deliberately skip.
func TestIndexRetryDelayIsSane(t *testing.T) {
	assert.Positive(t, indexRetryDelay)
	assert.LessOrEqual(t, indexRetryDelay, 5*time.Second)
}

// message builds a Discord message for tests.
func message(id, author, content string) *discordgo.Message {
	return &discordgo.Message{
		ID:        id,
		Content:   content,
		Timestamp: time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC),
		Author:    &discordgo.User{ID: "u1", Username: author, GlobalName: author},
	}
}

// errorText returns the agent-facing text of a failed tool result.
func errorText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	require.NotNil(t, result)
	require.True(t, result.IsError, "expected a tool error")
	require.NotEmpty(t, result.Content)
	text, ok := result.Content[0].(*mcp.TextContent)
	require.True(t, ok, "expected text content")
	return text.Text
}

// connect registers the tools on a real MCP server and returns a connected session.
func connect(t *testing.T, client discord.Client, guildID string, allowDelete bool) *mcp.ClientSession {
	t.Helper()
	return connectClient(t, clientWith(client, guildID, allowDelete))
}

// connectClient registers the Client's tools and returns a connected session.
func connectClient(t *testing.T, c *Client, names ...string) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	require.NoError(t, c.RegisterTools(mcpServer, names...))

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := mcpServer.Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = serverSession.Close() })

	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0"}, nil).
		Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

// toolsOf lists the registered tools by name.
func toolsOf(t *testing.T, session *mcp.ClientSession) map[string]*mcp.Tool {
	t.Helper()
	listed, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	byName := map[string]*mcp.Tool{}
	for _, tool := range listed.Tools {
		byName[tool.Name] = tool
	}
	return byName
}

func TestRegisterExposesEveryTool(t *testing.T) {
	client := clientWith(newFakeClient(), "", true)
	client.allowDeleteForumPost = true
	byName := toolsOf(t, connectClient(t, client))

	for name, tool := range byName {
		assert.NotEmpty(t, tool.Description, "%s needs a description", name)
		require.NotNil(t, tool.Annotations, "%s needs annotations", name)
		assert.NotNil(t, tool.InputSchema, "%s needs an input schema", name)
	}
	for _, want := range []string{
		"list_guilds", "list_channels", "read_messages", "get_message",
		"search_messages", "send_message", "edit_message", "delete_message", "add_reaction",
		"list_forums", "get_forum", "list_forum_posts", "create_forum_post", "delete_forum_post",
		"create_forum_tag", "set_forum_post_tags",
		"read_forum_post", "rename_forum_post",
	} {
		assert.Contains(t, byName, want)
	}
	assert.Len(t, byName, 18, "keep the surface small enough to stay cheap in context")

	for _, name := range []string{"list_guilds", "list_channels", "read_messages", "get_message", "search_messages", "list_forums", "get_forum", "list_forum_posts", "read_forum_post"} {
		assert.True(t, byName[name].Annotations.ReadOnlyHint, "%s must be marked read-only", name)
	}
	require.NotNil(t, byName["delete_message"].Annotations.DestructiveHint)
	assert.True(t, *byName["delete_message"].Annotations.DestructiveHint, "delete_message must be marked destructive")
	assert.False(t, byName["delete_message"].Annotations.ReadOnlyHint)
}

// TestRegisterWithholdsToolsTheConfigurationRulesOut keeps the two conditional tools
// off the wire, rather than merely failing when called.
func TestRegisterWithholdsToolsTheConfigurationRulesOut(t *testing.T) {
	tests := []struct {
		name        string
		guildID     string
		allowDelete bool
		absent      []string
	}{
		{name: "scoped", guildID: "g1", absent: []string{"list_guilds", "delete_message"}},
		{name: "scoped with delete", guildID: "g1", allowDelete: true, absent: []string{"list_guilds"}},
		{name: "unscoped", absent: []string{"delete_message"}},
		{name: "unscoped with delete", allowDelete: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			byName := toolsOf(t, connect(t, newFakeClient(), test.guildID, test.allowDelete))
			for _, name := range test.absent {
				assert.NotContains(t, byName, name)
			}
			assert.Len(t, byName, 17-len(test.absent))
			assert.Contains(t, byName, "list_channels", "the unconditional tools always register")
		})
	}
}

// TestRegisterToolsSelectsASubset lets an embedding server expose only the tools it
// wants, and refuses names that would silently vanish.
func TestRegisterToolsSelectsASubset(t *testing.T) {
	byName := toolsOf(t, connectClient(t, newClient(newFakeClient()),
		"list_channels", "read_messages", "get_message", "search_messages"))
	assert.Len(t, byName, 4)
	assert.NotContains(t, byName, "send_message")
	assert.NotContains(t, byName, "add_reaction")

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	err := newClient(newFakeClient()).RegisterTools(server, "read_messages", "definitely_not_a_tool")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "definitely_not_a_tool")

	err = newClient(newFakeClient()).RegisterTools(server, "delete_message")
	require.Error(t, err, "naming a withheld tool must not silently omit it")
	assert.Contains(t, err.Error(), "AllowDeleteMessage")

	err = newClient(newFakeClient()).RegisterTools(server, "list_guilds")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "guild-scoped")
}

func TestToolSchemasMarkOnlyTrueRequirements(t *testing.T) {
	session := connect(t, newFakeClient(), "", true)

	listed, err := session.ListTools(context.Background(), nil)
	require.NoError(t, err)
	required := map[string][]string{}
	for _, tool := range listed.Tools {
		schema, ok := tool.InputSchema.(map[string]any)
		require.True(t, ok, "%s schema should be a JSON object", tool.Name)
		names, _ := schema["required"].([]any) // absent when nothing is required
		for _, name := range names {
			required[tool.Name] = append(required[tool.Name], name.(string))
		}
	}
	assert.Equal(t, []string{"channel"}, required["read_messages"])
	assert.Equal(t, []string{"channel"}, required["send_message"])
	assert.ElementsMatch(t, []string{"channel", "message_id", "emoji"}, required["add_reaction"])
	assert.Empty(t, required["list_guilds"])
	assert.Empty(t, required["search_messages"], "every search filter is optional on its own")
}

func TestCallToolEndToEnd(t *testing.T) {
	client := newFakeClient()
	client.messages = []*discordgo.Message{message("m1", "ada", "hello there")}
	session := connect(t, client, "g1", false)

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "read_messages",
		Arguments: map[string]any{"channel": "#general"},
	})
	require.NoError(t, err)
	require.False(t, result.IsError, "unexpected tool error: %v", result.Content)
	structured, ok := result.StructuredContent.(map[string]any)
	require.True(t, ok, "the tool should return structured content")
	assert.Equal(t, "#general", structured["channel"])
}

// TestCallToolReportsErrorsInsideTheResult is the one check that the addTool adapter
// converts method errors into agent-facing tool errors rather than protocol failures.
func TestCallToolReportsErrorsInsideTheResult(t *testing.T) {
	session := connect(t, newFakeClient(), "g1", false)

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "read_messages",
		Arguments: map[string]any{"channel": "#genral"},
	})
	require.NoError(t, err, "tool failures must not surface as protocol errors")
	text := errorText(t, result)
	assert.Contains(t, text, `"genral" not found`)
	assert.Contains(t, text, "#general", "the guidance steers the corrected retry")
}

// TestGuildViewSharesTheCacheAndPinsTheScope covers the multi-tenant primitive: a view
// is restricted to its guild while reusing the parent's session and channel cache.
func TestGuildViewSharesTheCacheAndPinsTheScope(t *testing.T) {
	fake := newFakeClient()
	base := clientWith(fake, "", false)
	view := base.Guild("g1")

	output, err := view.ListChannels(context.Background(), ListChannelsInput{GuildID: "g999"})
	require.NoError(t, err)
	assert.Equal(t, "g1", output.Guild, "the view's scope beats the argument")

	_, err = base.ListChannels(context.Background(), ListChannelsInput{})
	require.Error(t, err, "the parent stays unscoped")

	_, err = view.resolveChannel(context.Background(), "g1", "general")
	require.NoError(t, err)
	calls := fake.channelsCalls
	_, err = base.resolveChannel(context.Background(), "g1", "general")
	require.NoError(t, err)
	assert.Equal(t, calls, fake.channelsCalls, "the parent reuses the view's cached listing")
}

func TestReadMessagesResolvesChannelByName(t *testing.T) {
	client := newFakeClient()
	client.messages = []*discordgo.Message{message("m1", "ada", "hello")}
	c := newClient(client)

	for _, reference := range []string{"general", "#general", "100000000000000001", "GENERAL"} {
		output, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: reference})
		require.NoError(t, err, "reference %q should resolve", reference)
		assert.Equal(t, "#general", output.Channel)
		require.Len(t, output.Messages, 1)
		assert.Equal(t, "ada", output.Messages[0].Author)
		assert.Equal(t, "hello", output.Messages[0].Content)
	}
}

func TestReadMessagesUnknownChannelListsAlternatives(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "#genral"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"genral" not found`)
	assert.Contains(t, err.Error(), "#general")
	assert.Contains(t, err.Error(), "#dev")
	assert.NotContains(t, err.Error(), "#voice", "voice channels hold no readable messages")
}

func TestReadMessagesRejectsMultipleCursors(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.ReadMessages(context.Background(),
		ReadMessagesInput{Channel: "general", Before: "1", After: "2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mutually exclusive")
	assert.Contains(t, err.Error(), "Example:")
}

func TestReadMessagesConciseOmitsProvenance(t *testing.T) {
	client := newFakeClient()
	full := message("m1", "ada", "hello")
	full.MessageReference = &discordgo.MessageReference{MessageID: "m0"}
	full.Reactions = []*discordgo.MessageReactions{{Count: 3, Emoji: &discordgo.Emoji{Name: "👍"}}}
	client.messages = []*discordgo.Message{full}
	c := newClient(client)

	concise, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "general"})
	require.NoError(t, err)
	assert.Empty(t, concise.Messages[0].AuthorID)
	assert.Empty(t, concise.Messages[0].Reactions)
	assert.Empty(t, concise.Messages[0].ReplyToID)

	verbose, err := c.ReadMessages(context.Background(),
		ReadMessagesInput{Channel: "general", ResponseFormat: "detailed"})
	require.NoError(t, err)
	assert.Equal(t, "u1", verbose.Messages[0].AuthorID)
	assert.Equal(t, []string{"👍 x3"}, verbose.Messages[0].Reactions)
	assert.Equal(t, "m0", verbose.Messages[0].ReplyToID)
}

func TestReadMessagesPagingNote(t *testing.T) {
	client := newFakeClient()
	for index := range 3 {
		client.messages = append(client.messages, message(string(rune('a'+index)), "ada", "hi"))
	}
	c := newClient(client)

	full, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "general", Limit: 3})
	require.NoError(t, err)
	assert.Contains(t, full.Note, "before=c", "a full page should steer the agent to the next one")

	partial, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "general", Limit: 50})
	require.NoError(t, err)
	assert.Empty(t, partial.Note, "a partial page is the end of history")
}

func TestReadMessagesEmptyExplainsPermissions(t *testing.T) {
	c := newClient(newFakeClient())

	output, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "general"})
	require.NoError(t, err)
	assert.Contains(t, output.Note, "Read Message History")
}

func TestReadMessagesResolvesThreadByName(t *testing.T) {
	client := newFakeClient()
	client.messages = []*discordgo.Message{message("m1", "ada", "standup notes")}
	c := newClient(client)

	output, err := c.ReadMessages(context.Background(), ReadMessagesInput{Channel: "standup"})
	require.NoError(t, err)
	assert.Equal(t, "#standup", output.Channel)
}

func TestResolveChannelRefreshesBeforeFailing(t *testing.T) {
	client := newFakeClient()
	c := newClient(client)
	_, err := c.resolveChannel(context.Background(), "g1", "general")
	require.NoError(t, err)
	require.Equal(t, 1, client.channelsCalls, "the first lookup fills the cache")

	// A channel created after the cache was filled must still resolve.
	client.channels = append(client.channels,
		&discordgo.Channel{ID: "100000000000000009", Name: "new-channel", Type: discordgo.ChannelTypeGuildText})
	channel, err := c.resolveChannel(context.Background(), "g1", "new-channel")
	require.NoError(t, err)
	assert.Equal(t, "100000000000000009", channel.ID)
}

func TestResolveChannelFallsBackToDirectFetch(t *testing.T) {
	client := newFakeClient()
	archived := &discordgo.Channel{ID: "300000000000000001", Name: "archived", GuildID: "g1", Type: discordgo.ChannelTypeGuildPublicThread}
	client.lookupByID["300000000000000001"] = archived
	c := newClient(client)

	channel, err := c.resolveChannel(context.Background(), "g1", "300000000000000001")
	require.NoError(t, err)
	assert.Equal(t, "archived", channel.Name)
}

// TestResolveChannelRefusesAnotherGuildsChannel covers the isolation guarantee Guild()
// documents: the by-ID fallback must not reach a channel the bot can see elsewhere.
func TestResolveChannelRefusesAnotherGuildsChannel(t *testing.T) {
	client := newFakeClient()
	foreign := &discordgo.Channel{ID: "300000000000000002", Name: "staff-only", GuildID: "g2", Type: discordgo.ChannelTypeGuildText}
	client.lookupByID["300000000000000002"] = foreign
	c := newClient(client)

	_, err := c.resolveChannel(context.Background(), "g1", "300000000000000002")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "staff-only", "a refusal never names another guild's channel")
}

// TestGuildViewRefusesForeignChannelIDsOnEveryMethod pins the guarantee at the API
// surface an MCP agent actually reaches, for reads and writes alike.
func TestGuildViewRefusesForeignChannelIDsOnEveryMethod(t *testing.T) {
	ctx := context.Background()
	foreign := &discordgo.Channel{ID: "300000000000000003", Name: "secrets", GuildID: "g2", Type: discordgo.ChannelTypeGuildText}
	newScoped := func() *Client {
		client := newFakeClient()
		client.messages = []*discordgo.Message{message("1", "alice", "hello")}
		client.lookupByID[foreign.ID] = foreign
		return newClient(client).Guild("g1")
	}

	_, err := newScoped().ReadMessages(ctx, ReadMessagesInput{Channel: foreign.ID})
	assert.Error(t, err, "read_messages cannot reach another guild by ID")

	_, err = newScoped().GetMessage(ctx, GetMessageInput{Channel: foreign.ID, MessageID: "1"})
	assert.Error(t, err, "get_message cannot reach another guild by ID")

	_, err = newScoped().SendMessage(ctx, SendMessageInput{Channel: foreign.ID, Content: "leak"})
	assert.Error(t, err, "send_message cannot reach another guild by ID")
}

// TestChannelViewIgnoresTheSuppliedChannel mirrors the guild-pin test: the scope is an
// API guarantee, not an argument convention.
func TestChannelViewIgnoresTheSuppliedChannel(t *testing.T) {
	client := newFakeClient()
	client.messages = []*discordgo.Message{message("1", "alice", "hello")}
	pinned := newClient(client).Guild("g1").Channel("100000000000000001")

	output, err := pinned.ReadMessages(context.Background(), ReadMessagesInput{Channel: "100000000000000002"})
	require.NoError(t, err)
	assert.Equal(t, "#general", output.Channel, "the pinned channel wins over the argument")
}

func TestChannelViewListsOnlyItsPinnedChannel(t *testing.T) {
	for _, include := range []string{"", "all"} {
		t.Run(include, func(t *testing.T) {
			client := newFakeClient()
			pinned := newClient(client).Channel("100000000000000001")

			output, err := pinned.ListChannels(context.Background(), ListChannelsInput{GuildID: "g2", Include: include})

			require.NoError(t, err)
			assert.Equal(t, "g1", output.Guild)
			require.Len(t, output.Channels, 1)
			assert.Equal(t, "100000000000000001", output.Channels[0].ID)
			assert.Equal(t, "Text Channels", output.Channels[0].Category)
			assert.Empty(t, output.Note)
		})
	}
}

func TestChannelViewListsAPinnedThreadWithoutIncludeAll(t *testing.T) {
	for _, archived := range []bool{false, true} {
		t.Run(map[bool]string{false: "active", true: "archived"}[archived], func(t *testing.T) {
			client := newFakeClient()
			thread := client.threads[0]
			thread.GuildID = "g1"
			if archived {
				client.threads = nil
				client.lookupByID[thread.ID] = thread
			}
			pinned := newClient(client).Channel(thread.ID)

			output, err := pinned.ListChannels(context.Background(), ListChannelsInput{})

			require.NoError(t, err)
			require.Len(t, output.Channels, 1)
			assert.Equal(t, thread.ID, output.Channels[0].ID)
			assert.Equal(t, "thread", output.Channels[0].Type)
			assert.Empty(t, output.Note)
		})
	}
}

func TestChannelViewRefusesAnUnavailableOrForeignPin(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		t.Run(map[bool]string{false: "unavailable", true: "foreign"}[foreign], func(t *testing.T) {
			client := newFakeClient()
			const channelID = "300000000000000009"
			if foreign {
				client.lookupByID[channelID] = &discordgo.Channel{ID: channelID, GuildID: "g2", Name: "other-channel"}
			}
			pinned := newClient(client).Channel(channelID)

			_, listErr := pinned.ListChannels(context.Background(), ListChannelsInput{})
			_, searchErr := pinned.SearchMessages(context.Background(), SearchMessagesInput{Query: "hello"})

			for _, err := range []error{listErr, searchErr} {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "pinned channel")
				assert.NotContains(t, err.Error(), "#general")
				assert.NotContains(t, err.Error(), "other-channel")
			}
			assert.Zero(t, client.searchCalls)
		})
	}
}

func TestListChannelsExcludesThreadsByDefault(t *testing.T) {
	c := newClient(newFakeClient())

	output, err := c.ListChannels(context.Background(), ListChannelsInput{})
	require.NoError(t, err)
	names := channelNamesOf(output.Channels)
	assert.Contains(t, names, "general")
	assert.NotContains(t, names, "standup")
	assert.NotContains(t, names, "voice")
	assert.Contains(t, output.Note, "include='all'")

	withThreads, err := c.ListChannels(context.Background(), ListChannelsInput{Include: "all"})
	require.NoError(t, err)
	assert.Contains(t, channelNamesOf(withThreads.Channels), "standup")
}

func TestListChannelsReportsCategoryAndTopic(t *testing.T) {
	c := newClient(newFakeClient())

	output, err := c.ListChannels(context.Background(), ListChannelsInput{})
	require.NoError(t, err)
	byName := map[string]Channel{}
	for _, channel := range output.Channels {
		byName[channel.Name] = channel
	}
	assert.Equal(t, "Text Channels", byName["general"].Category)
	assert.Equal(t, "engineering", byName["dev"].Topic)
}

func channelNamesOf(channels []Channel) []string {
	names := make([]string, 0, len(channels))
	for _, channel := range channels {
		names = append(names, channel.Name)
	}
	return names
}

func TestListNotesPreferTheActionableCase(t *testing.T) {
	empty := newFakeClient()
	empty.guilds = nil
	empty.channels = nil
	empty.threads = nil
	c := newClient(empty)

	guilds, err := c.ListGuilds(context.Background())
	require.NoError(t, err)
	assert.Contains(t, guilds.Note, "not a member of any server",
		"an empty result must not be masked by the guild-scope note")

	channels, err := c.ListChannels(context.Background(), ListChannelsInput{})
	require.NoError(t, err)
	assert.Contains(t, channels.Note, "View Channels",
		"an empty result must not be masked by the threads note")
}

// TestScopedClientIgnoresGuildArgument keeps the scope a restriction rather than a
// default: list_guilds is hidden when scoped, so a guild_id the agent invented must not
// reach another server the bot happens to have joined.
func TestScopedClientIgnoresGuildArgument(t *testing.T) {
	c := newClient(newFakeClient())

	output, err := c.ListChannels(context.Background(), ListChannelsInput{GuildID: "g999"})
	require.NoError(t, err)
	assert.Equal(t, "g1", output.Guild)
}

func TestUnscopedClientRequiresGuild(t *testing.T) {
	c := clientWith(newFakeClient(), "", false)

	_, err := c.ListChannels(context.Background(), ListChannelsInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list the bot's guilds")
}

func TestSendMessageSplitsLongContent(t *testing.T) {
	client := newFakeClient()
	c := newClient(client)
	content := strings.Repeat("a", discord.MessageLimit+10)

	output, err := c.SendMessage(context.Background(),
		SendMessageInput{Channel: "general", Content: content})
	require.NoError(t, err)
	assert.Len(t, output.MessageIDs, 2)
	assert.Len(t, client.sentContents, 2)
	assert.Contains(t, output.Note, "sent as 2 messages")
	assert.Equal(t, content, strings.Join(client.sentContents, ""))
}

func TestSendMessagePartialFailureReportsRemainder(t *testing.T) {
	client := newFakeClient()
	client.sendErrAfter = 1 // the second chunk fails
	c := newClient(client)

	_, err := c.SendMessage(context.Background(),
		SendMessageInput{Channel: "general", Content: strings.Repeat("a", discord.MessageLimit) + "tail"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "sent 1 of 2")
	assert.Contains(t, err.Error(), "Do not resend the whole message")
	assert.Contains(t, err.Error(), "tail", "the unsent remainder lets the agent resume")
}

func TestSendMessageFirstChunkFailureIsPlainError(t *testing.T) {
	client := newFakeClient()
	client.sendErrAfter = 0
	c := newClient(client)

	_, err := c.SendMessage(context.Background(),
		SendMessageInput{Channel: "general", Content: "hello"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "send_message failed")
	assert.NotContains(t, err.Error(), "partially succeeded")
}

func TestSendMessageRepliesOnlyOnFirstChunk(t *testing.T) {
	client := &recordingReplyClient{fakeClient: newFakeClient()}
	c := newClient(client)

	_, err := c.SendMessage(context.Background(), SendMessageInput{
		Channel:          "general",
		Content:          strings.Repeat("a", discord.MessageLimit+10),
		ReplyToMessageID: "m0",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"m0", ""}, client.replyTargets)
}

type recordingReplyClient struct {
	*fakeClient
	replyTargets []string
}

func (c *recordingReplyClient) SendMessage(ctx context.Context, channelID, content, replyToID string) (*discordgo.Message, error) {
	c.replyTargets = append(c.replyTargets, replyToID)
	return c.fakeClient.SendMessage(ctx, channelID, content, replyToID)
}

func TestSendMessageRejectsBlankContent(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.SendMessage(context.Background(),
		SendMessageInput{Channel: "general", Content: "   "})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "content is required")
}

func TestEditMessageRejectsOversizedContent(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.EditMessage(context.Background(), EditMessageInput{
		Channel:   "general",
		MessageID: "m1",
		Content:   strings.Repeat("a", discord.MessageLimit+1),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot split an edit")
}

func TestDeleteMessageRequiresMessageID(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.DeleteMessage(context.Background(), DeleteMessageInput{Channel: "general"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "message_id is required")
}

func TestAddReactionRequiresEmoji(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.AddReaction(context.Background(),
		AddReactionInput{Channel: "general", MessageID: "m1"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "emoji is required")
}

func TestSearchMessagesRequiresAFilter(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.SearchMessages(context.Background(), SearchMessagesInput{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "at least one filter")
}

func TestSearchMessagesRejectsBadSort(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.SearchMessages(context.Background(),
		SearchMessagesInput{Query: "hi", Sort: "newest"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "'relevance' or 'timestamp'")
}

func TestSearchMessagesRejectsExcessiveOffset(t *testing.T) {
	c := newClient(newFakeClient())

	_, err := c.SearchMessages(context.Background(),
		SearchMessagesInput{Query: "hi", Offset: discord.SearchMaxOffset + 1})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Narrow the search")
}

func TestSearchMessagesPagingNote(t *testing.T) {
	client := newFakeClient()
	client.searchResult = discord.SearchResult{
		TotalResults: 312,
		Messages:     []*discordgo.Message{message("m1", "ada", "deploy notes")},
	}
	c := newClient(client)

	output, err := c.SearchMessages(context.Background(), SearchMessagesInput{Query: "deploy"})
	require.NoError(t, err)
	assert.Equal(t, 312, output.TotalResults)
	assert.Contains(t, output.Note, "offset=1")
}

func TestSearchMessagesRetriesWarmingIndex(t *testing.T) {
	client := newFakeClient()
	client.searchErrs = []error{discord.ErrIndexWarming}
	client.searchResult = discord.SearchResult{
		TotalResults: 1,
		Messages:     []*discordgo.Message{message("m1", "ada", "found")},
	}
	c := newClient(client)

	output, err := c.SearchMessages(context.Background(), SearchMessagesInput{Query: "found"})
	require.NoError(t, err, "the retry should succeed")
	assert.Equal(t, 2, client.searchCalls)
	require.Len(t, output.Messages, 1)
}

func TestSearchMessagesStillWarmingTellsAgentToRetry(t *testing.T) {
	client := newFakeClient()
	client.searchErrs = []error{discord.ErrIndexWarming, discord.ErrIndexWarming}
	c := newClient(client)

	_, err := c.SearchMessages(context.Background(), SearchMessagesInput{Query: "hi"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Retry this same call")
	assert.Contains(t, err.Error(), "read the channel directly")
}

func TestSearchMessagesNoMatchesExplainsScope(t *testing.T) {
	c := newClient(newFakeClient())

	output, err := c.SearchMessages(context.Background(), SearchMessagesInput{Query: "nothing"})
	require.NoError(t, err)
	assert.Contains(t, output.Note, "permission to read")
}

// restError builds a Discord REST failure carrying the given HTTP status.
func restError(status int) error {
	return &discordgo.RESTError{
		Response:     &http.Response{StatusCode: status},
		ResponseBody: []byte("{}"),
	}
}

func TestFailMapsDiscordStatusToGuidance(t *testing.T) {
	tests := []struct {
		status   int
		sentinel error
		expect   string
	}{
		{status: 401, sentinel: ErrUnauthorized, expect: "Do not retry"},
		{status: 403, sentinel: ErrForbidden, expect: "lacks permission"},
		{status: 404, sentinel: ErrNotFound, expect: "not found"},
	}
	for _, test := range tests {
		err := fail("read_messages", restError(test.status))
		require.Error(t, err)
		assert.Contains(t, err.Error(), test.expect)
		assert.ErrorIs(t, err, test.sentinel, "a Go caller branches on the sentinel, not the text")
	}
}
