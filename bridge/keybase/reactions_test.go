package bkeybase

import (
	"errors"
	"fmt"
	"io/ioutil"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/keybase/go-keybase-chat-bot/kbchat"
	"github.com/keybase/go-keybase-chat-bot/kbchat/types/chat1"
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
			Account: "keybase.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[keybase.test]\n"+settings)),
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

type fakeSender struct {
	reactions, texts []string
}

func (f *fakeSender) SendMessageByTeamName(_ string, _ *string, body string, _ ...interface{}) (kbchat.SendResponse, error) {
	f.texts = append(f.texts, body)
	id := chat1.MessageID(100)
	return kbchat.SendResponse{Result: chat1.SendRes{MessageID: &id}}, nil
}

func (f *fakeSender) ReactByChannel(_ chat1.ChatChannel, id chat1.MessageID, reaction string) (kbchat.SendResponse, error) {
	if id == 9 {
		return kbchat.SendResponse{}, errors.New("refused")
	}
	f.reactions = append(f.reactions, fmt.Sprint(id, " ", reaction))
	return kbchat.SendResponse{}, nil
}

func TestSendReaction(t *testing.T) {
	b, ok := New(testConfig(t, "")).(*Bkeybase)
	require.True(t, ok)
	f := &fakeSender{}
	b.sender = f

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	send(reaction("7", 1, "reacted", "👍"))
	send(reaction("7", 2, "reacted", "👍"))
	send(reaction("7", 3, ""))
	assert.Equal(t, []string{"7 :+1:", "7 :+1:"}, f.reactions)
	assert.Empty(t, f.texts)

	send(reaction("9", 4, "reacted 🔥", "🔥"))
	send(reaction(config.ParentIDNotFound, 5, "reacted 🎉", "🎉"))
	assert.Equal(t, []string{"<alice> _reacted 🔥_", "<alice> _reacted 🎉_"}, f.texts)
}
