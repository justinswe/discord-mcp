package discord

import "strings"

// SplitMessage divides content into chunks Discord will accept, preferring line breaks.
func SplitMessage(content string, limit int) []string {
	if content == "" {
		return nil
	}
	if limit <= 0 {
		limit = MessageLimit
	}
	runes := []rune(content)
	var chunks []string
	for len(runes) > limit {
		end := breakPoint(runes, limit)
		chunks = append(chunks, string(runes[:end]))
		runes = runes[end:]
	}
	if len(runes) > 0 {
		chunks = append(chunks, string(runes))
	}
	return chunks
}

// breakPoint finds the latest line break in the second half of the chunk, else the limit.
//
// Splitting only in the trailing half keeps a single long line from producing a run of
// tiny chunks when it contains an early newline.
func breakPoint(runes []rune, limit int) int {
	for index := limit; index > limit/2; index-- {
		if runes[index-1] == '\n' {
			return index
		}
	}
	return limit
}

// TruncateRunes shortens text to at most limit runes.
func TruncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return strings.TrimSpace(string(runes[:limit]))
}
