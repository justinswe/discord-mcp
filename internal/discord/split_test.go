package discord

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitMessage(t *testing.T) {
	tests := []struct {
		name    string
		content string
		limit   int
		want    []string
	}{
		{name: "empty", content: "", limit: 10},
		{name: "under limit", content: "hello", limit: 10, want: []string{"hello"}},
		{name: "exactly limit", content: "0123456789", limit: 10, want: []string{"0123456789"}},
		{name: "splits on trailing newline", content: "0123456\n9abc", limit: 10, want: []string{"0123456\n", "9abc"}},
		{name: "hard split without newline", content: "0123456789abc", limit: 10, want: []string{"0123456789", "abc"}},
		{
			name:    "early newline does not strand a tiny chunk",
			content: "0\n23456789abc",
			limit:   10,
			want:    []string{"0\n23456789", "abc"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, SplitMessage(test.content, test.limit))
		})
	}
}

func TestSplitMessageRespectsLimit(t *testing.T) {
	content := strings.Repeat("é", 5000) // multi-byte: chunking counts runes, not bytes
	for _, chunk := range SplitMessage(content, MessageLimit) {
		require.LessOrEqual(t, len([]rune(chunk)), MessageLimit)
	}
	assert.Equal(t, content, strings.Join(SplitMessage(content, MessageLimit), ""))
}

func TestSplitMessageDefaultsInvalidLimit(t *testing.T) {
	assert.Equal(t, []string{"hello"}, SplitMessage("hello", 0))
}

func TestTruncateRunes(t *testing.T) {
	assert.Equal(t, "hello", TruncateRunes("hello", 10))
	assert.Equal(t, "hel", TruncateRunes("hello", 3))
	assert.Equal(t, "éé", TruncateRunes("ééé", 2))
}
