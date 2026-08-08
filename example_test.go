package discordmcp_test

import (
	"context"
	"fmt"
	"log"

	discordmcp "github.com/justinswe/discord-mcp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ExampleNew posts a message from an ordinary Go program.
func ExampleNew() {
	client, err := discordmcp.New(discordmcp.Options{
		Token:   "the-bot-token",
		GuildID: "123456789012345678", // optional: pin every call to one server
	})
	if err != nil {
		log.Fatal(err)
	}
	sent, err := client.SendMessage(context.Background(), discordmcp.SendMessageInput{
		Channel: "#general",
		Content: "The deploy finished.",
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(sent.MessageIDs)
}

// ExampleClient_RegisterTools embeds the Discord tools in a larger MCP server.
func ExampleClient_RegisterTools() {
	client, err := discordmcp.New(discordmcp.Options{Token: "the-bot-token"})
	if err != nil {
		log.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "my-agent", Version: "v1"}, nil)
	// No names registers every tool the Options allow; naming tools exposes a subset.
	if err := client.RegisterTools(server, "read_messages", "search_messages"); err != nil {
		log.Fatal(err)
	}
}
