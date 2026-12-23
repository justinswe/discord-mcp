# discord-mcp

An [MCP](https://modelcontextprotocol.io) server that gives an agent Discord messaging,
search, and retrieval through a small set of tools. REST only — it holds no Gateway
connection, so it starts instantly and exits cleanly.

## Tools

| Tool                  | Purpose                                                                          |
| --------------------- | -------------------------------------------------------------------------------- |
| `list_guilds`         | Servers the bot belongs to — **not registered when `--guild-id` is set**         |
| `list_channels`       | Readable channels and, with `include='all'`, active threads                      |
| `list_forums`         | Find forums by name or name fragment, including their available tags             |
| `get_forum`           | Current forum guidelines, available tags, and tag requirement                    |
| `list_forum_posts`    | Active posts or paginated archived posts within one forum                        |
| `create_forum_post`   | Publish a titled forum post with starter content and existing tags               |
| `delete_forum_post`   | Delete an entire bot-authored post; requires `--allow-delete-forum-post`         |
| `create_forum_tag`    | Create a reusable tag definition, preserving existing definitions                |
| `set_forum_post_tags` | Apply, replace, or remove existing tags on a bot-authored post                   |
| `read_forum_post`     | Post metadata and paginated messages, including attachment details               |
| `rename_forum_post`   | Change a bot-authored post's title                                               |
| `read_messages`       | Channel or thread history, newest first, paged with `before`                     |
| `get_message`         | One message with its reactions and reply target                                  |
| `search_messages`     | Server-wide search by text, author, or channel                                   |
| `send_message`        | Post a message or reply; splits past Discord's 2000-character limit              |
| `edit_message`        | Rewrite a message the bot sent                                                   |
| `delete_message`      | Delete a message (annotated destructive) — **requires `--allow-delete-message`** |
| `add_reaction`        | React to a message                                                               |

Read tools are annotated `readOnlyHint`, so clients can run them without prompting;
`delete_message` is annotated destructive.

Some tools are conditional, so the agent never sees a tool it cannot usefully call.
`--guild-id` removes `list_guilds`: there is nothing left to discover, and the scope is
enforced, so a `guild_id` passed to any other tool is ignored rather than obeyed.
`delete_message` is withheld unless `--allow-delete-message` is set, because deletion
cannot be undone.

`delete_forum_post` is independently withheld unless `--allow-delete-forum-post`
is set, and is restricted to posts authored by the bot.

Every tool that names a channel accepts an ID, a name, or `#name`. Responses are
trimmed to the fields an agent actually reads — pass `response_format: "detailed"` for
author IDs, reply targets, reactions, edit times, and attachment URLs.

## Use as a Go package

The same tools are ordinary Go methods on a `Client`:

```go
client, err := discordmcp.New(discordmcp.Options{Token: token, GuildID: guildID})
if err != nil {
    return err
}
sent, err := client.SendMessage(ctx, discordmcp.SendMessageInput{
    Channel: "#general",
    Content: "The deploy finished.",
})
```

`RegisterTools(server)` embeds the tools in a larger MCP server; naming tools —
`RegisterTools(server, "read_messages", "search_messages")` — registers a subset.
`Options.GuildID`, `Options.AllowDeleteMessage`, and `Options.AllowDeleteForumPost`
mean the same thing as the flags
below, `Options.Session` reuses an existing discordgo session instead of a token, and
`Client.Guild(id)` derives a view pinned to one server (sharing the parent's session
and channel cache) for hosts that serve many guilds from one process, and
`Client.Channel(id)` narrows a view further to one channel. Both pins are restrictions
rather than defaults: the view ignores the corresponding field on every input and refuses
a channel outside its guild even when addressed by raw ID, so a multi-tenant host does not
have to trust the agent's arguments. Discord failures wrap `ErrUnauthorized`,
`ErrForbidden`, or `ErrNotFound` for `errors.Is`.

A channel-scoped client also restricts searches and channel listings to its pinned
channel. A pinned thread is included in listings even without `include='all'`.
Forum channels are containers for posts: read, send, edit, delete, and reaction
operations must target a post's thread rather than its parent forum.

Use `list_forums` to find forums by name, `get_forum` to inspect available tags, then
`list_forum_posts` to discover post IDs for the existing message tools. The default
listing returns active posts. Pass `state: "archived"` for archived posts and reuse
the returned `next_before` timestamp to request another page. Active listings are
unpaged; `limit` and `before` apply to archived posts.

Publish with `create_forum_post`, supplying a title, starter text (up to 2000
characters), and any existing tag names or IDs. Markdown is preserved. The result
includes the post ID, starter message ID, and URL; use the post ID with
`send_message` to continue the discussion. Posting requires **Send Messages**;
replies require **Send Messages in Threads**. A post can have at most five tags.

`delete_forum_post` deletes a bot-authored post and its replies, rather than one
message. Enable it separately with `--allow-delete-forum-post` or
`ALLOW_DELETE_FORUM_POST=true`. It verifies the parent forum and post owner first.
Discord documents **Manage Threads** as required for whole-post deletion.

Use `create_forum_tag` to define a new tag (up to 20 characters, optionally with
an emoji); it requires **Manage Channels**. A forum supports at most 20 definitions.
Use `set_forum_post_tags` to replace a bot-authored post's tags, or pass `tags: []`
to remove them. Tag creation preserves existing definitions and serializes changes
within this client; Discord's whole-list update is not atomic with external edits.

`create_forum_post` and `send_message` accept `attachment_paths` for local images
and files readable by the MCP server account. Attachments require **Attach Files**.
Each call supports up to ten files and 20 MiB total; Discord may impose a smaller
per-file limit. Text is optional when attaching files. Split text uploads files only
with the first message. Paths are local to the server; URLs are not downloaded.

Use `read_forum_post` to fetch a post's metadata and messages together. Its detailed
format includes attachment filenames, MIME types and URLs. Use `rename_forum_post`
for titles and `edit_message` with the actual starter message ID for body text.
Text edits preserve existing attachments.

## Setup

Create a bot in the [Discord developer portal](https://discord.com/developers/applications), then:

1. Under **Bot → Privileged Gateway Intents**, enable **MESSAGE CONTENT**. Without it
   Discord returns empty message content instead of an error, so reads and searches
   come back blank. The server warns at startup when it is missing.
2. Invite the bot with **View Channels**, **Read Message History**, **Send Messages**,
   **Send Messages in Threads**, and **Add Reactions**. Add **Attach Files** for uploads.
   **Manage Messages** is needed to delete other users' messages. Creating tag definitions
   requires **Manage Channels**; Discord documents **Manage Threads** for whole-post
   deletion and privileged post/tag changes. Grant permissions in the intended channels.
3. Copy `.env.example` to `.env` and fill in the bot token. Set `GUILD_ID` to restrict
   the server's tools to one Discord server. Keep `.env` private; it is git-ignored.

Configuration is read from flags, each backed by an environment variable of the same
name in upper snake case:

| Flag                        | Environment variable      | Required | Purpose                                                                                |
| --------------------------- | ------------------------- | -------- | -------------------------------------------------------------------------------------- |
| `--discord-bot-token`       | `DISCORD_BOT_TOKEN`       | yes      | Bot token                                                                              |
| `--guild-id`                | `GUILD_ID`                | no       | Restrict every tool to one server, drop `list_guilds`, and make `guild_id` unnecessary |
| `--allow-delete-message`    | `ALLOW_DELETE_MESSAGE`    | no       | Expose `delete_message`; off by default                                                |
| `--allow-delete-forum-post` | `ALLOW_DELETE_FORUM_POST` | no       | Expose deletion of bot-authored forum posts; off by default                            |
| `--log-level`               | `LOG_LEVEL`               | no       | `-1` debug through `5` fatal; logs go to stderr                                        |

A `.env` file in the working directory is loaded automatically.

## Running

Build a native executable with Go 1.26.4 or newer:

```sh
go build -o bin/discord-mcp ./cmd/discord-mcp
./scripts/run-discord-mcp.sh --help
```

The launcher switches to the repository directory so `.env` is found regardless
of the MCP client's working directory. Rebuild after changing Go source.

Register it with Codex over stdio:

```sh
codex mcp add discord -- /absolute/path/to/discord-mcp/scripts/run-discord-mcp.sh
```

The equivalent entry in `~/.codex/config.toml` is:

```toml
[mcp_servers.discord]
command = "/absolute/path/to/discord-mcp/scripts/run-discord-mcp.sh"
```

Restart/reload your MCP client after adding the server. In Codex CLI, `/mcp`
shows connected servers. See the [Codex MCP guide](https://developers.openai.com/codex/mcp/).

For clients that use JSON configuration:

```json
{
  "mcpServers": {
    "discord": {
      "command": "/absolute/path/to/discord-mcp/scripts/run-discord-mcp.sh"
    }
  }
}
```

A compatible container image runs the same way, with `-i` to keep stdin attached:

```json
{
  "command": "docker",
  "args": [
    "run",
    "-i",
    "--rm",
    "-e",
    "DISCORD_BOT_TOKEN",
    "justinswe/discord-mcp"
  ]
}
```

## Notes

- **Search is a preview API.** Discord only opened guild message search to bots in
  August 2025 and may change it without notice. The first search against a server
  answers `202` while the index builds; the server retries once and then tells the
  agent to try again shortly.
- **Rate limits.** discordgo waits out per-route limits and retries `429`s. Permission
  and authentication failures are never retried: 10,000 rejected requests in ten
  minutes earns a 24-hour IP ban, and an agent looping on a `403` would get there.
- **Mass mentions are withheld.** Sent messages permit user and role pings but never
  `@everyone` or `@here`.

## Development

Use Go's built-in formatter, modernization fixes, and static checks:

```sh
gofmt -w *.go cmd/discord-mcp/*.go internal/discord/*.go
go fix ./...
go vet ./...
go test ./... -skip '^TestLive'
go build ./...
```

Live tests can post or delete content; run them only with explicitly configured
disposable resources. The offline command above skips them even when credentials
are present.

Bazel remains available as an alternative build/test workflow:

```sh
bazel build //cmd/discord-mcp
bazel test //...
bazel run //:gazelle          # after adding or moving files
```
