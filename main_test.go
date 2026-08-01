package main

import (
	"bytes"
	"testing"
)

func TestRun(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run(&out, "1.2.3"); err != nil {
		t.Fatalf("run() returned error: %v", err)
	}

	if got, want := out.String(), "discord-mcp 1.2.3\n"; got != want {
		t.Errorf("run() wrote %q, want %q", got, want)
	}
}
