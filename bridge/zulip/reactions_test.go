package bzulip

import (
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	gzb "github.com/matterbridge/gozulipbot"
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
			Account: "zulip.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[zulip.test]\n"+settings)),
			General: &config.Protocol{},
		},
	}
}

func reaction(parent string, at int, text string, emojis ...string) config.Message {
	return config.Message{
		Account:   "telegram.test",
		UserID:    "1",
		Username:  "<alice> ",
		Channel:   "stream/topic:t",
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
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := ioutil.ReadAll(r.Body)
		values, _ := url.ParseQuery(string(data))
		requests = append(requests, r.Method+" "+r.URL.Path+" "+values.Get("emoji_name")+values.Get("content"))
		switch {
		case r.URL.Path == "/messages/9/reactions":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"result":"error","code":"BAD_REQUEST","msg":"no such emoji"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"result":"error","code":"REACTION_DOES_NOT_EXIST"}`))
		default:
			_, _ = w.Write([]byte(`{"result":"success","id":100}`))
		}
	}))
	defer server.Close()

	b, ok := New(testConfig(t, "")).(*Bzulip)
	require.True(t, ok)
	b.bot = (&gzb.Bot{APIURL: server.URL + "/"}).Init()

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	send(reaction("7", 1, "reacted", "👍"))
	send(reaction("7", 2, ""))
	assert.Equal(t, []string{"POST /messages/7/reactions +1", "DELETE /messages/7/reactions +1"}, requests)

	for _, parent := range []string{"9", config.ParentIDNotFound} {
		requests = nil
		send(reaction(parent, 3, "reacted 🔥", "🔥"))
		require.NotEmpty(t, requests)
		assert.Equal(t, "POST /messages <alice> reacted 🔥", requests[len(requests)-1])
	}
}
