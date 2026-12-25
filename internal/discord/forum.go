package discord

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// ForumPostCreation retains the starter message that the SDK otherwise discards.
type ForumPostCreation struct {
	discordgo.Channel
	Message *discordgo.Message `json:"message"`
}

func (c restClient) CreateForumPost(ctx context.Context, channelID, title string, tags []string, message *discordgo.MessageSend) (*ForumPostCreation, error) {
	message.AllowedMentions = allowedMentions()
	payload := struct {
		Name        string                 `json:"name"`
		AppliedTags []string               `json:"applied_tags,omitempty"`
		Message     *discordgo.MessageSend `json:"message"`
	}{title, tags, message}
	endpoint := discordgo.EndpointChannelThreads(channelID)
	var body []byte
	var err error
	if len(message.Files) > 0 {
		contentType, encoded, encodeErr := discordgo.MultipartBodyWithJSON(payload, message.Files)
		if encodeErr != nil {
			return nil, encodeErr
		}
		body, err = c.session.RequestRaw(http.MethodPost, endpoint, contentType, encoded, endpoint, 0, discordgo.WithContext(ctx))
	} else {
		body, err = c.session.RequestWithBucketID(http.MethodPost, endpoint, payload, endpoint, discordgo.WithContext(ctx))
	}
	if err != nil {
		return nil, err
	}
	var result ForumPostCreation
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, errors.Wrap(err, "decode created forum post; it may already exist, so list posts before retrying")
	}
	return &result, nil
}

func (c restClient) DeleteChannel(ctx context.Context, channelID string) error {
	_, err := c.session.ChannelDelete(channelID, discordgo.WithContext(ctx))
	return err
}

func (c restClient) EditChannel(ctx context.Context, channelID string, edit *discordgo.ChannelEdit) (*discordgo.Channel, error) {
	return c.session.ChannelEditComplex(channelID, edit, discordgo.WithContext(ctx))
}
