package discord

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/bwmarrin/discordgo"
	"github.com/justinswe/std/errors"
)

// Search limits imposed by Discord's guild message search endpoint.
const (
	SearchMaxLimit     = 25
	SearchMaxOffset    = 9975
	SearchMaxQueryRune = 1024
)

// ErrIndexWarming reports that Discord accepted the search but is still building its index.
//
// Discord answers 202 the first time a guild is searched. It is a normal transient
// state rather than a failure, so callers retry instead of reporting an error.
var ErrIndexWarming = errors.New("discord search index is warming")

// SearchQuery describes one guild message search.
type SearchQuery struct {
	Content    string
	AuthorIDs  []string
	ChannelIDs []string
	SortBy     string
	Limit      int
	Offset     int
}

// SearchResult holds one page of guild search hits.
type SearchResult struct {
	TotalResults int
	Messages     []*discordgo.Message
}

// Search runs a guild-wide message search.
//
// discordgo has no binding for this endpoint, so the request is issued directly and
// still passes through discordgo's per-bucket rate limiter.
func (c restClient) Search(ctx context.Context, guildID string, query SearchQuery) (SearchResult, error) {
	endpoint := discordgo.EndpointGuild(guildID) + "/messages/search"
	body, err := c.session.RequestWithBucketID(
		http.MethodGet, endpoint+"?"+query.values().Encode(), nil, endpoint, discordgo.WithContext(ctx))
	if indexWarming(err) {
		return SearchResult{}, ErrIndexWarming
	}
	if err != nil {
		return SearchResult{}, err
	}
	return decodeSearch(body)
}

// values renders the query as Discord's search parameters.
func (q SearchQuery) values() url.Values {
	values := url.Values{}
	if q.Content != "" {
		values.Set("content", q.Content)
	}
	for _, authorID := range q.AuthorIDs {
		values.Add("author_id", authorID)
	}
	for _, channelID := range q.ChannelIDs {
		values.Add("channel_id", channelID)
	}
	if q.SortBy != "" {
		values.Set("sort_by", q.SortBy)
	}
	if q.Limit > 0 {
		values.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		values.Set("offset", strconv.Itoa(q.Offset))
	}
	return values
}

// searchResponse mirrors Discord's search payload.
//
// Each entry of messages is a group holding the matching message plus the messages
// surrounding it for context; only the member flagged as the hit is returned.
type searchResponse struct {
	TotalResults int               `json:"total_results"`
	Messages     [][]searchMessage `json:"messages"`
}

type searchMessage struct {
	discordgo.Message
	Hit bool `json:"hit"`
}

// decodeSearch extracts the matching message from every result group.
func decodeSearch(body []byte) (SearchResult, error) {
	var response searchResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return SearchResult{}, errors.Wrap(err, "decode search response")
	}
	result := SearchResult{TotalResults: response.TotalResults}
	for _, group := range response.Messages {
		if hit := pickHit(group); hit != nil {
			result.Messages = append(result.Messages, hit)
		}
	}
	return result, nil
}

// pickHit returns the flagged match, falling back to the first message in the group.
func pickHit(group []searchMessage) *discordgo.Message {
	if len(group) == 0 {
		return nil
	}
	for index := range group {
		if group[index].Hit {
			return &group[index].Message
		}
	}
	return &group[0].Message
}

// indexWarming reports whether err is Discord's 202 index-warming response.
func indexWarming(err error) bool {
	restErr, ok := errors.AsType[*discordgo.RESTError](err)
	if !ok || restErr.Response == nil {
		return false
	}
	return restErr.Response.StatusCode == http.StatusAccepted
}
