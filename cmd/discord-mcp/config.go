package main

import (
	"fmt"
	"strings"

	"github.com/justinswe/std/errors"
	"github.com/spf13/cobra"
)

// serverConfig is the operator configuration for the MCP server.
type serverConfig struct {
	discordBotToken      string
	guildID              string
	allowDeleteMessage   bool
	allowDeleteForumPost bool
}

func newRootCommand() *cobra.Command {
	var cfg serverConfig
	command := &cobra.Command{
		Use:   serviceName,
		Short: "Serves Discord messaging, search, and retrieval as MCP tools over stdio",
		RunE:  func(cmd *cobra.Command, _ []string) error { return runServer(cmd, cfg) },
	}
	flags := command.Flags()
	flags.StringVar(&cfg.discordBotToken, "discord-bot-token", cfg.discordBotToken, "Discord bot token")
	// Scoping to one guild lets every tool treat guild_id as optional, which removes a
	// required argument the agent would otherwise have to look up before each call.
	flags.StringVar(&cfg.guildID, "guild-id", cfg.guildID, "Restrict every tool to this Discord server; empty exposes all servers the bot has joined")
	// Deletion cannot be undone, so the tool is withheld until an operator asks for it.
	flags.BoolVar(&cfg.allowDeleteMessage, "allow-delete-message", cfg.allowDeleteMessage, "Expose the delete_message tool")
	flags.BoolVar(&cfg.allowDeleteForumPost, "allow-delete-forum-post", cfg.allowDeleteForumPost, "Expose deletion of bot-authored forum posts")

	command.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Prints the build version",
		// Written to the reserved stdout because os.Stdout now points at stderr.
		Run: func(*cobra.Command, []string) { fmt.Fprintln(realStdout, serviceName, version) },
	})
	return command
}

// validated returns the configuration with trimmed values, or an error.
func (cfg serverConfig) validated() (serverConfig, error) {
	cfg.discordBotToken = strings.TrimSpace(cfg.discordBotToken)
	cfg.guildID = strings.TrimSpace(cfg.guildID)
	if cfg.discordBotToken == "" {
		return cfg, errors.New("--discord-bot-token is required (or set DISCORD_BOT_TOKEN)")
	}
	return cfg, nil
}
