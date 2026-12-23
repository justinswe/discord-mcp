package discordmcp

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

const maxAttachmentBytes = 20 << 20

// loadAttachments bounds buffered multipart uploads and closes files before sending.
// Paths are explicit local files readable by the MCP server account.
func loadAttachments(paths []string) ([]*discordgo.File, error) {
	if len(paths) > 10 {
		return nil, errors.New("a message supports at most ten attachments")
	}
	files := make([]*discordgo.File, 0, len(paths))
	remaining := int64(maxAttachmentBytes)
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return nil, errors.Wrap(err, "open attachment")
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = file.Close()
			return nil, errors.New("attachments must be regular local files")
		}
		data, readErr := io.ReadAll(io.LimitReader(file, remaining+1))
		closeErr := file.Close()
		if readErr != nil {
			return nil, errors.Wrap(readErr, "read attachment")
		}
		if closeErr != nil {
			return nil, errors.Wrap(closeErr, "close attachment")
		}
		remaining -= int64(len(data))
		if remaining < 0 {
			return nil, errors.New("attachments must total at most 20 MiB; Discord may impose a lower per-file limit")
		}
		files = append(files, &discordgo.File{
			Name: filepath.Base(path), ContentType: http.DetectContentType(data), Reader: bytes.NewReader(data),
		})
	}
	return files, nil
}
