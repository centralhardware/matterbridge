package bslack

import (
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/sirupsen/logrus"
	"github.com/slack-go/slack"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testConfig(t *testing.T, settings string) *bridge.Config {
	t.Setenv("HTTP_PROXY", "")
	logger := logrus.New()
	logger.SetOutput(ioutil.Discard)
	return &bridge.Config{
		Bridge: &bridge.Bridge{
			Account: "slack.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[slack.test]\n"+settings)),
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
	var requests, texts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := strings.TrimPrefix(r.URL.Path, "/")
		if method == "chat.postMessage" {
			requests = append(requests, method+" "+r.FormValue("thread_ts"))
			texts = append(texts, r.FormValue("text"))
			_, _ = w.Write([]byte(`{"ok":true,"channel":"C1","ts":"2.0"}`))
			return
		}
		name := r.FormValue("name")
		requests = append(requests, method+" "+r.FormValue("channel")+" "+r.FormValue("timestamp")+" "+name)
		switch {
		case name == "dove_of_peace" || r.FormValue("timestamp") == "9.0":
			_, _ = w.Write([]byte(`{"ok":false,"error":"invalid_name"}`))
		case name == "+1":
			_, _ = w.Write([]byte(`{"ok":false,"error":"already_reacted"}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer server.Close()

	b := newBridge(testConfig(t, "Token=\"xoxb-test\""))
	b.sc = slack.New("xoxb-test", slack.OptionAPIURL(server.URL+"/"))
	b.rtm = b.sc.NewRTM()
	b.channels = newChannelManager(b.Log, b.sc)
	channel := slack.Channel{}
	channel.ID, channel.Name = "C1", "room"
	b.channels.registerChannel(channel)

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	// the next name is tried, and remembered for the removal
	send(reaction("1.0", 1, "reacted", "🕊", "👍"))
	send(reaction("1.0", 2, ""))
	assert.Equal(t, []string{
		"reactions.add C1 1.0 +1",
		"reactions.add C1 1.0 dove_of_peace",
		"reactions.add C1 1.0 dove",
		"reactions.remove C1 1.0 +1",
		"reactions.remove C1 1.0 dove",
	}, requests)

	// fallback for a refused reaction and an unknown message
	for _, parent := range []string{"9.0", config.ParentIDNotFound} {
		requests, texts = nil, nil
		send(reaction(parent, 3, "reacted 🔥", "🔥"))
		require.NotEmpty(t, requests)
		assert.Equal(t, "chat.postMessage ", requests[len(requests)-1])
		assert.Equal(t, []string{"_reacted 🔥_"}, texts)
	}
}
