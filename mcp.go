package discordmcp

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/justinswe/std/errors"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RegisterTools adds the Client's Discord tools to an MCP server.
//
// With no names, every tool the configuration allows is registered: list_guilds is
// withheld on a guild-scoped Client (there is nothing to discover), and deletion
// tools are withheld unless their corresponding AllowDelete option is set.
// Naming tools registers exactly
// those, so an embedding server can expose a subset — and naming a tool the
// configuration rules out, or one that does not exist, is an error rather than a
// silent omission.
func (c *Client) RegisterTools(server *mcp.Server, names ...string) error {
	selected := map[string]bool{}
	for _, name := range names {
		selected[name] = true
	}
	explicit := len(names) > 0
	for _, tool := range c.toolRegistrations() {
		if explicit && !selected[tool.name] {
			continue
		}
		delete(selected, tool.name)
		if tool.withheld != "" {
			if explicit {
				return errors.New(tool.withheld)
			}
			continue
		}
		tool.register(server)
	}
	if len(selected) > 0 {
		return errors.Errorf("unknown tools: %s", strings.Join(slices.Sorted(maps.Keys(selected)), ", "))
	}
	return nil
}

// toolRegistration pairs a tool name with its registration, or the reason the
// configuration withholds it.
type toolRegistration struct {
	name     string
	withheld string
	register func(*mcp.Server)
}

// toolRegistrations lists every tool in registration order.
func (c *Client) toolRegistrations() []toolRegistration {
	guildsWithheld := ""
	if c.guildID != "" {
		// A scoped client has nothing to discover, so the tool would only cost context.
		guildsWithheld = "list_guilds is unavailable on a guild-scoped client"
	}
	deleteWithheld := ""
	if !c.allowDeleteMessage {
		// Deletion is irreversible, so an operator has to ask for the tool by name.
		deleteWithheld = "delete_message is withheld unless AllowDeleteMessage is set"
	}
	deletePostWithheld := ""
	if !c.allowDeleteForumPost {
		deletePostWithheld = "delete_forum_post is withheld unless AllowDeleteForumPost is set"
	}
	return []toolRegistration{
		{name: "list_guilds", withheld: guildsWithheld, register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "list_guilds",
				Description: "List the Discord servers (guilds) this bot can access. Use this first to find a guild_id when you do not already have one.",
				Annotations: readOnly("List Discord servers"),
			}, func(ctx context.Context, _ listGuildsInput) (ListGuildsOutput, error) {
				return c.ListGuilds(ctx)
			})
		}},
		{name: "list_channels", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "list_channels",
				Description: "List the readable channels in a Discord server, with their names, IDs, categories, and topics. " +
					"Use this to discover where to read from or post to, or to check a channel name before calling read_messages or send_message.",
				Annotations: readOnly("List Discord channels"),
			}, c.ListChannels)
		}},
		{name: "list_forums", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "list_forums",
				Description: "Find forum channels by name or name fragment, or list all forums. Returns IDs, guidelines, and available tags for publishing.",
				Annotations: readOnly("Find Discord forums"),
			}, c.ListForums)
		}},
		{name: "get_forum", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "get_forum",
				Description: "Inspect a forum's current guidelines, available tags, and whether a tag is required. " +
					"Use this before publishing a post or selecting tags.",
				Annotations: readOnly("Inspect a Discord forum"),
			}, c.GetForum)
		}},
		{name: "list_forum_posts", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "list_forum_posts",
				Description: "List active or archived posts within one forum. " +
					"Pass a returned post ID as channel to read_messages or send_message. " +
					"Archived pages include next_before when another page is available.",
				Annotations: readOnly("List Discord forum posts"),
			}, c.ListForumPosts)
		}},
		{name: "read_messages", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "read_messages",
				Description: "Read recent message history from a Discord channel or thread, newest first. " +
					"Use this to catch up on a conversation, review what was said, or page back through history with the 'before' cursor. " +
					"Threads are read the same way as channels by passing the thread name or ID.",
				Annotations: readOnly("Read channel history"),
			}, c.ReadMessages)
		}},
		{name: "get_message", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "get_message",
				Description: "Fetch one specific Discord message by ID, including its reactions and the message it replies to. " +
					"Use this to inspect a single message found through search_messages or read_messages.",
				Annotations: readOnly("Get one message"),
			}, c.GetMessage)
		}},
		{name: "search_messages", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "search_messages",
				Description: "Search a Discord server's full message history by text, author, or channel. " +
					"Use this to find where something was discussed, look up an old decision or link, or gather everything a person said, " +
					"when you do not already know which channel holds it. To read the surrounding conversation, follow a hit with read_messages using around=<message id>.",
				Annotations: readOnly("Search Discord messages"),
			}, c.SearchMessages)
		}},
		{name: "read_forum_post", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "read_forum_post",
				Description: "Fetch a forum post's current title, tags, status and message history together. Use detailed output for image/file attachment URLs and types.",
				Annotations: readOnly("Read a forum post and messages"),
			}, c.ReadForumPost)
		}},
		{name: "rename_forum_post", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "rename_forum_post",
				Description: "Change a bot-authored post's title. Use edit_message with the starter message ID to update its body while preserving attachments.",
				Annotations: writes("Rename a bot-authored forum post", false),
			}, c.RenameForumPost)
		}},
		{name: "create_forum_tag", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "create_forum_tag",
				Description: "Create a reusable forum tag definition while preserving existing tags. Requires Manage Channels; use set_forum_post_tags to apply tags to a post.",
				Annotations: writes("Create a forum tag definition", false),
			}, c.CreateForumTag)
		}},
		{name: "set_forum_post_tags", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "set_forum_post_tags",
				Description: "Replace the tags on a bot-authored forum post using existing tag IDs or names. Pass an empty tags list to remove tags.",
				Annotations: writes("Update a forum post's tags", false),
			}, c.SetForumPostTags)
		}},
		{name: "create_forum_post", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "create_forum_post",
				Description: "Publish a titled forum post with a starter message and optional existing tags. " +
					"Find the forum and tags with list_forums/get_forum. Use the returned post_id as channel for replies and reads.",
				Annotations: writes("Publish a Discord forum post", false),
			}, c.CreateForumPost)
		}},
		{name: "send_message", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "send_message",
				Description: "Post a message to a Discord channel or thread, optionally as a reply to an existing message. " +
					"Text longer than Discord's 2000-character limit is split automatically. Optional attachment_paths upload local images/files with the first message.",
				Annotations: writes("Send a Discord message", false),
			}, c.SendMessage)
		}},
		{name: "edit_message", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "edit_message",
				Description: "Rewrite the content of a message this bot previously sent. Messages from other users cannot be edited.",
				Annotations: writes("Edit a Discord message", false),
			}, c.EditMessage)
		}},
		{name: "delete_forum_post", withheld: deletePostWithheld, register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name: "delete_forum_post",
				Description: "Permanently delete an entire forum post created by this bot, including its replies. " +
					"Requires the parent forum and post ID; cannot delete a forum channel or another user's post.",
				Annotations: writes("Delete a bot-authored forum post", true),
			}, c.DeleteForumPost)
		}},
		{name: "delete_message", withheld: deleteWithheld, register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "delete_message",
				Description: "Permanently delete a Discord message. This cannot be undone. Confirm the message ID with get_message first.",
				Annotations: writes("Delete a Discord message", true),
			}, c.DeleteMessage)
		}},
		{name: "add_reaction", register: func(server *mcp.Server) {
			addTool(server, &mcp.Tool{
				Name:        "add_reaction",
				Description: "React to a Discord message with an emoji. Useful for acknowledging a request without posting a message.",
				Annotations: writes("React to a Discord message", false),
			}, c.AddReaction)
		}},
	}
}

// addTool registers a Client method as an MCP tool.
//
// Failures are reported inside the result rather than as protocol errors so the agent
// reads the guidance and corrects its next call.
func addTool[In, Out any](server *mcp.Server, tool *mcp.Tool, handle func(context.Context, In) (Out, error)) {
	mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		out, err := handle(ctx, in)
		if err != nil {
			var zero Out
			return &mcp.CallToolResult{
				IsError: true,
				Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
			}, zero, nil
		}
		return nil, out, nil
	})
}

// readOnly annotates a tool that never modifies Discord.
func readOnly(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: new(true)}
}

// writes annotates a tool that changes Discord, marking whether it is destructive.
func writes(title string, destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive, OpenWorldHint: new(true)}
}
