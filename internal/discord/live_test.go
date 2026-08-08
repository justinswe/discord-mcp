package discord

import (
	"context"
	"testing"
	"time"

	"github.com/justinswe/std/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// liveClient dials Discord with the configured bot token, skipping when none is set.
func liveClient(t *testing.T) (Client, string) {
	t.Helper()
	if manualTestOptions.discordBotToken == "" || manualTestOptions.discordGuildID == "" {
		t.Skip("set --discord-bot-token and --discord-guild-id (or DISCORD_BOT_TOKEN and DISCORD_GUILD_ID) to run live tests")
	}
	client, err := New(manualTestOptions.discordBotToken)
	require.NoError(t, err)
	return client, manualTestOptions.discordGuildID
}

// TestLiveReadPath exercises the REST calls the read and list tools depend on.
func TestLiveReadPath(t *testing.T) {
	client, guildID := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	self, err := client.Self(ctx)
	require.NoError(t, err)
	t.Logf("authenticated as %s (%s)", self.Username, self.ID)

	approved, err := client.MessageContentApproved(ctx)
	require.NoError(t, err)
	assert.True(t, approved, "the MESSAGE CONTENT intent must be enabled or content comes back empty")

	channels, err := client.GuildChannels(ctx, guildID)
	require.NoError(t, err)
	require.NotEmpty(t, channels)
}

// TestLiveSearch covers the guild search endpoint this package builds by hand.
//
// discordgo has no binding for it and Discord still labels it preview, so this is the
// only check that the request shape and the nested response decoding are correct.
func TestLiveSearch(t *testing.T) {
	client, guildID := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	result, err := client.Search(ctx, guildID, SearchQuery{Content: "the", Limit: 5})
	if errors.Is(err, ErrIndexWarming) {
		t.Skip("Discord is still building this server's search index; rerun shortly")
	}
	require.NoError(t, err)
	t.Logf("total results %d, returned %d", result.TotalResults, len(result.Messages))
	for _, message := range result.Messages {
		assert.NotEmpty(t, message.ID)
		assert.NotNil(t, message.Author)
	}
}

// TestLiveSendAndReact posts to a throwaway channel and cleans up after itself.
func TestLiveSendAndReact(t *testing.T) {
	client, _ := liveClient(t)
	if manualTestOptions.discordChannelID == "" {
		t.Skip("set --discord-channel-id (or DISCORD_CHANNEL_ID) to run live write tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	channelID := manualTestOptions.discordChannelID

	sent, err := client.SendMessage(ctx, channelID, "discord-mcp live test", "")
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, client.DeleteMessage(context.Background(), channelID, sent.ID))
	})

	require.NoError(t, client.AddReaction(ctx, channelID, sent.ID, "👍"))

	edited, err := client.EditMessage(ctx, channelID, sent.ID, "discord-mcp live test (edited)")
	require.NoError(t, err)
	assert.Equal(t, sent.ID, edited.ID)

	fetched, err := client.Message(ctx, channelID, sent.ID)
	require.NoError(t, err)
	assert.Equal(t, "discord-mcp live test (edited)", fetched.Content)
}
