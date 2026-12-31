package bmatrix

import (
	"encoding/json"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	matrix "github.com/matterbridge/gomatrix"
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
			Account: "matrix.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[matrix.test]\n"+settings)),
			General: &config.Protocol{},
		},
	}
}

func reaction(parent string, at int, text string, emojis ...string) config.Message {
	return config.Message{
		Account:   "telegram.test",
		UserID:    "1",
		Username:  "<alice> ",
		Channel:   "room",
		Event:     config.EventReaction,
		ParentID:  parent,
		Text:      text,
		Timestamp: time.Unix(int64(at), 0),
		Extra: map[string][]interface{}{
			config.EventReaction: {config.ReactionInfo{Emojis: emojis}},
		},
	}
}

func TestSendReaction(t *testing.T) {
	var requests []string
	var bodies []map[string]interface{}
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		path := r.URL.Path[strings.Index(r.URL.Path, "/rooms/"):]
		// without the transaction id
		requests = append(requests, path[:strings.LastIndex(path, "/")])
		bodies = append(bodies, body)
		if fail && strings.Contains(path, "/m.reaction/") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errcode":"M_FORBIDDEN"}`))
			return
		}
		_, _ = w.Write([]byte(`{"event_id":"$new"}`))
	}))
	defer server.Close()

	b, ok := New(testConfig(t, "")).(*Bmatrix)
	require.True(t, ok)
	client, err := matrix.NewClient(server.URL, "@bot:x", "token")
	require.NoError(t, err)
	b.mc, b.UserID, b.RoomMap["!r"] = client, "@bot:x", "room"

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	send(reaction("$parent", 1, "reacted ❤", "❤"))
	send(reaction("$parent", 2, ""))
	assert.Equal(t, []string{"/rooms/!r/send/m.reaction", "/rooms/!r/redact/$new"}, requests)
	assert.Equal(t, map[string]interface{}{
		"m.relates_to": map[string]interface{}{"rel_type": "m.annotation", "event_id": "$parent", "key": "❤️"},
	}, bodies[0])

	// fallback for a refused reaction and an unknown message
	for _, parent := range []string{"$other", config.ParentIDNotFound} {
		requests, bodies, fail = nil, nil, true
		send(reaction(parent, 3, "reacted 👍", "👍"))
		require.NotEmpty(t, requests)
		assert.Equal(t, "/rooms/!r/send/m.room.message", requests[len(requests)-1])
		last := bodies[len(bodies)-1]
		assert.Equal(t, "m.emote", last["msgtype"])
		assert.Equal(t, "<alice> reacted 👍", last["body"])
		assert.NotContains(t, last, "m.relates_to")
	}
}

func TestOwnRedactionIgnored(t *testing.T) {
	b, ok := New(testConfig(t, "")).(*Bmatrix)
	require.True(t, ok)
	b.UserID, b.RoomMap["!r"] = "@bot:x", "room"
	b.Remote = make(chan config.Message, 1)

	b.handleEvent(&matrix.Event{Type: "m.room.redaction", Sender: "@bot:x", RoomID: "!r", Redacts: "$reaction"})
	assert.Empty(t, b.Remote)
}
