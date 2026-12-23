package main

import (
	"io"
	"os"

	discordmcp "github.com/justinswe/discord-mcp"
	"github.com/justinswe/std/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"go.uber.org/zap"
)

// runServer serves the Discord tools over an MCP stdio transport.
func runServer(cmd *cobra.Command, cfg serverConfig) error {
	cfg, err := cfg.validated()
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	client, err := discordmcp.New(discordmcp.Options{
		Token:                cfg.discordBotToken,
		GuildID:              cfg.guildID,
		AllowDeleteMessage:   cfg.allowDeleteMessage,
		AllowDeleteForumPost: cfg.allowDeleteForumPost,
	})
	if err != nil {
		return err
	}
	if err := client.CheckBot(ctx); err != nil {
		return err
	}

	server := mcp.NewServer(&mcp.Implementation{Name: serviceName, Version: version}, nil)
	if err := client.RegisterTools(server); err != nil {
		return err
	}

	zap.L().Info("Serving Discord MCP tools over stdio", zap.String("guild_id", cfg.guildID))
	transport := &mcp.IOTransport{Reader: os.Stdin, Writer: nopCloser{realStdout}}
	if err := server.Run(ctx, transport); err != nil && !errors.IsCanceled(err) {
		return errors.Wrap(err, "serve MCP")
	}
	return nil
}

// nopCloser keeps the transport from closing the process's stdout.
type nopCloser struct {
	io.Writer
}

func (nopCloser) Close() error { return nil }
