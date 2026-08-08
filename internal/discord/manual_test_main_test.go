package discord

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/justinswe/std/app"
	"github.com/spf13/cobra"
)

var manualTestOptions struct {
	discordBotToken, discordGuildID, discordChannelID string
	exitCode                                          int
}

// TestMain binds manual-test configuration as environment-backed command flags.
func TestMain(m *testing.M) {
	command := &cobra.Command{
		Use:          "discord-manual-tests",
		SilenceUsage: true,
		Run:          func(*cobra.Command, []string) { manualTestOptions.exitCode = m.Run() },
	}
	flags := command.Flags()
	flags.StringVar(&manualTestOptions.discordBotToken, "discord-bot-token", "", "Discord bot token for live tests")
	flags.StringVar(&manualTestOptions.discordGuildID, "discord-guild-id", "", "Discord server ID for live tests")
	flags.StringVar(&manualTestOptions.discordChannelID, "discord-channel-id", "", "Discord channel ID that live write tests may post to")
	command.SetArgs([]string{})
	if err := app.RunCobraCommand(context.Background(), command); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "manual test configuration failed: %v\n", err)
		os.Exit(1)
	}
	os.Exit(manualTestOptions.exitCode)
}
