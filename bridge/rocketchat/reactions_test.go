package brocketchat

import (
	"errors"
	"io/ioutil"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/matterbridge/Rocket.Chat.Go.SDK/models"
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
			Account: "rocketchat.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[rocketchat.test]\n"+settings)),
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

func (f *fakeSender) SendMessage(m *models.Message) (*models.Message, error) {
	f.texts = append(f.texts, m.Msg)
	return &models.Message{ID: "new"}, nil
}

func (f *fakeSender) ReactToMessage(m *models.Message, reaction string) error {
	if m.ID == "bad" {
		return errors.New("refused")
	}
	f.reactions = append(f.reactions, m.ID+" "+reaction)
	return nil
}

func TestSendReaction(t *testing.T) {
	b, ok := New(testConfig(t, "")).(*Brocketchat)
	require.True(t, ok)
	f := &fakeSender{}
	b.sender = f

	send := func(msg config.Message) {
		id, err := b.Send(msg)
		require.NoError(t, err)
		assert.Empty(t, id)
	}

	send(reaction("m", 1, "reacted", "👍"))
	// unchanged, another call would toggle it off
	send(reaction("m", 2, "reacted", "👍"))
	send(reaction("m", 3, ""))
	assert.Equal(t, []string{"m :+1:", "m :+1:"}, f.reactions)
	assert.Empty(t, f.texts)
	// the changed message isn't relayed again
	assert.True(t, b.cache.Contains("m"))

	send(reaction("bad", 4, "reacted 🔥", "🔥"))
	send(reaction(config.ParentIDNotFound, 5, "reacted 🎉", "🎉"))
	assert.Equal(t, []string{"_reacted 🔥_", "_reacted 🎉_"}, f.texts)
}
