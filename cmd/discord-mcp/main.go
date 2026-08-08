// Command discord-mcp serves Discord messaging, search, and retrieval over MCP.
package main

import (
	"context"
	"os"

	"github.com/justinswe/std/app"
	"go.uber.org/zap"
)

const serviceName = "discord-mcp"

var version = "development"

// realStdout is the process's original stdout, reserved for the MCP protocol.
var realStdout = reserveStdout()

// reserveStdout hands stdout to the MCP protocol and sends every other writer to stderr.
//
// Stdout carries the JSON-RPC stream, and a single stray line on it breaks the frame
// the client is parsing. app.RunCobraCommand builds its logger over os.Stdout and logs
// before any command body runs, so the swap happens at package initialization rather
// than inside the command.
func reserveStdout() *os.File {
	stdout := os.Stdout
	os.Stdout = os.Stderr
	return stdout
}

func main() {
	if err := app.RunCobraCommand(context.Background(), newRootCommand()); err != nil {
		app.L().Error("Discord MCP server stopped", zap.Error(err))
		os.Exit(1)
	}
}
