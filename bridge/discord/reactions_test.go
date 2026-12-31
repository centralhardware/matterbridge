package bdiscord

import (
	"io/ioutil"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/bwmarrin/discordgo"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testConfig(t *testing.T, settings string) *bridge.Config {
	t.Setenv("HTTP_PROXY", "")
	logger := logrus.New()
	logger.SetOutput(ioutil.Discard)
	return &bridge.Config{
		Bridge: &bridge.Bridge{
			Account: "discord.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[discord.test]\n"+settings)),
			General: &config.Protocol{},
		},
	}
}

func reaction(parent string, at int, text string, emojis ...string) config.Message {
	return config.Message{
		Account:   "telegram.test",
		UserID:    "1",
		Username:  "<alice> ",
		Channel:   "ID:chan",
		Event:     config.EventReaction,
		ParentID:  parent,
		Text:      text,
		Timestamp: time.Unix(int64(at), 0),
		Extra: map[string][]interface{}{
			config.EventReaction: {config.ReactionInfo{Emojis: emojis}},
		},
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSendReaction(t *testing.T) {
	b, ok := New(testConfig(t, "")).(*Bdiscord)
	require.True(t, ok)
	var requests []string
	fail := false
	session, err := discordgo.New("Bot token")
	require.NoError(t, err)
	session.Client = &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		body := ""
		if r.Body != nil {
			data, _ := ioutil.ReadAll(r.Body)
			body = string(data)
		}
		path := r.URL.Path[strings.Index(r.URL.Path, "/channels/"):]
		requests = append(requests, r.Method+" "+path+" "+body)
		status, response := http.StatusOK, `{"id":"1"}`
		if fail && r.Method == http.MethodPut {
			status, response = http.StatusBadRequest, `{"message":"Unknown Emoji","code":10014}`
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: ioutil.NopCloser(strings.NewReader(response))}, nil
	})}
	b.c = session

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	send(reaction("42", 1, "reacted ❤", "❤"))
	send(reaction("42", 2, ""))
	assert.Equal(t, []string{
		"PUT /channels/chan/messages/42/reactions/❤️/@me ",
		"DELETE /channels/chan/messages/42/reactions/❤️/@me ",
	}, requests)

	// a split message has several IDs
	requests = nil
	send(reaction("50;51", 1, "reacted 👍", "👍"))
	assert.Equal(t, []string{"PUT /channels/chan/messages/50/reactions/👍/@me "}, requests)

	// fallback for an unknown message and for a refused reaction
	for _, parent := range []string{config.ParentIDNotFound, "43"} {
		requests, fail = nil, true
		send(reaction(parent, 3, "reacted 👍", "👍"))
		last := requests[len(requests)-1]
		assert.Contains(t, last, "POST /channels/chan/messages ")
		assert.Contains(t, last, `"content":"\u003calice\u003e _reacted 👍_"`)
		assert.NotContains(t, last, "message_reference")
	}
}
