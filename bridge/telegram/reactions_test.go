package btelegram

import (
	"encoding/json"
	"io/ioutil"
	"testing"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	tgbotapi "github.com/matterbridge/telegram-bot-api/v6"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestBridge(t *testing.T, settings string) (*Btelegram, chan config.Message) {
	logger := logrus.New()
	logger.SetOutput(ioutil.Discard)
	remote := make(chan config.Message, 1)
	cfg := &bridge.Config{
		Bridge: &bridge.Bridge{
			Account: "telegram.test",
			Log:     logrus.NewEntry(logger),
			Config:  config.NewConfigFromString(logger, []byte("[telegram.test]\n"+settings)),
			General: &config.Protocol{},
		},
		Remote: remote,
	}
	b, ok := New(cfg).(*Btelegram)
	require.True(t, ok)
	return b, remote
}

func emoji(e string) reactionType {
	return reactionType{Type: "emoji", Emoji: e}
}

func custom(id string) reactionType {
	return reactionType{Type: "custom_emoji", CustomEmojiID: id}
}

func TestDecodeReactionUpdate(t *testing.T) {
	input := `[{"update_id":10,"message_reaction":{
		"chat":{"id":-1001234567890,"title":"Test","type":"supergroup"},
		"message_id":42,
		"user":{"id":111,"is_bot":false,"first_name":"Alice","username":"alice"},
		"date":1700000000,
		"old_reaction":[],
		"new_reaction":[{"type":"emoji","emoji":"👍"},{"type":"custom_emoji","custom_emoji_id":"5368324170671202286"},{"type":"paid"}]}}]`

	var updates []tgUpdate
	require.NoError(t, json.Unmarshal([]byte(input), &updates))
	require.Len(t, updates, 1)
	assert.Equal(t, 10, updates[0].UpdateID)
	assert.Nil(t, updates[0].Message)

	r := updates[0].MessageReaction
	require.NotNil(t, r)
	assert.Equal(t, int64(-1001234567890), r.Chat.ID)
	assert.Equal(t, 42, r.MessageID)
	require.NotNil(t, r.User)
	assert.Equal(t, "alice", r.User.UserName)
	assert.Nil(t, r.ActorChat)
	assert.Empty(t, r.OldReaction)
	assert.Equal(t, []reactionType{emoji("👍"), custom("5368324170671202286"), {Type: "paid"}}, r.NewReaction)
}

func TestDecodeMessageUpdate(t *testing.T) {
	input := `{"update_id":11,"message":{"message_id":43,"chat":{"id":-100,"type":"supergroup"},"date":1700000000,"text":"hi"}}`

	var update tgUpdate
	require.NoError(t, json.Unmarshal([]byte(input), &update))
	assert.Equal(t, 11, update.UpdateID)
	assert.Nil(t, update.MessageReaction)
	require.NotNil(t, update.Message)
	assert.Equal(t, 43, update.Message.MessageID)
	assert.Equal(t, "hi", update.Message.Text)
}

func TestAddedReactions(t *testing.T) {
	paid := reactionType{Type: "paid"}
	testcases := map[string]struct {
		old, new []reactionType
		labels   string
	}{
		"add":           {nil, []reactionType{emoji("👍")}, "👍"},
		"add second":    {[]reactionType{emoji("👍")}, []reactionType{emoji("👍"), emoji("🔥")}, "🔥"},
		"add several":   {nil, []reactionType{emoji("👍"), emoji("🔥")}, "👍 🔥"},
		"remove":        {[]reactionType{emoji("👍")}, nil, ""},
		"swap":          {[]reactionType{emoji("👍")}, []reactionType{emoji("👎")}, "👎"},
		"custom":        {nil, []reactionType{custom("1")}, "a custom emoji"},
		"custom swap":   {[]reactionType{custom("1")}, []reactionType{custom("2")}, "a custom emoji"},
		"custom remain": {[]reactionType{custom("1")}, []reactionType{custom("1")}, ""},
		"paid":          {nil, []reactionType{paid}, "⭐"},
	}

	for name, tc := range testcases {
		assert.Equalf(t, tc.labels, reactionLabels(addedReactions(tc.old, tc.new)), "case %s", name)
	}
}

func TestTrimSnippet(t *testing.T) {
	testcases := map[string]struct {
		text   string
		limit  int
		result string
	}{
		"empty":      {"", 5, ""},
		"short":      {"hello", 5, "hello"},
		"cut":        {"hello world", 5, "hello..."},
		"whitespace": {" a\n\nb\t c ", 50, "a b c"},
		"multibyte":  {"привет мир", 6, "привет..."},
		"emoji":      {"👍👍👍", 2, "👍👍..."},
	}

	for name, tc := range testcases {
		assert.Equalf(t, tc.result, trimSnippet(tc.text, tc.limit), "case %s", name)
	}
}

func TestHandleReaction(t *testing.T) {
	chat := &tgbotapi.Chat{ID: -100}
	user := &tgbotapi.User{ID: 111, UserName: "alice", FirstName: "Alice"}
	group := &tgbotapi.Chat{ID: -100, UserName: "testgroup"}

	testcases := map[string]struct {
		settings  string
		cached    *tgbotapi.Message
		user      *tgbotapi.User
		actorChat *tgbotapi.Chat
		username  string
		userID    string
		text      string
	}{
		"known text": {
			cached:   &tgbotapi.Message{MessageID: 42, Chat: chat, Text: "original text"},
			user:     user,
			username: "alice",
			userID:   "111",
			text:     `reacted 👍 to "original text"`,
		},
		"caption with first name and limit": {
			settings: "UseFirstName=true\nQuoteLengthLimit=3",
			cached:   &tgbotapi.Message{MessageID: 42, Chat: chat, Caption: "caption"},
			user:     user,
			username: "Alice",
			userID:   "111",
			text:     `reacted 👍 to "cap..."`,
		},
		"quoting disabled": {
			settings: "QuoteDisable=true",
			cached:   &tgbotapi.Message{MessageID: 42, Chat: chat, Text: "secret"},
			user:     user,
			username: "alice",
			userID:   "111",
			text:     "reacted 👍 to a message",
		},
		"unknown text": {
			user:     user,
			username: "alice",
			userID:   "111",
			text:     "reacted 👍 to a message",
		},
		"anonymous actor chat": {
			actorChat: group,
			username:  "testgroup",
			userID:    "-100",
			text:      "reacted 👍 to a message",
		},
	}

	for name, tc := range testcases {
		b, remote := newTestBridge(t, tc.settings)
		b.rememberMessage(tc.cached)
		b.handleReaction(&messageReactionUpdated{
			Chat:        *chat,
			MessageID:   42,
			User:        tc.user,
			ActorChat:   tc.actorChat,
			NewReaction: []reactionType{emoji("👍")},
		})

		require.Lenf(t, remote, 1, "case %s", name)
		assert.Equalf(t, config.Message{
			Account:  "telegram.test",
			Channel:  "-100",
			UserID:   tc.userID,
			Username: tc.username,
			Event:    config.EventReaction,
			ParentID: "42",
			Text:     tc.text,
			Extra:    reactionExtra(config.ReactionInfo{Emojis: []string{"👍"}}),
		}, <-remote, "case %s", name)
	}
}

func TestHandleReactionTopic(t *testing.T) {
	forum := tgbotapi.Chat{ID: -100, IsForum: true}
	testcases := map[string]struct {
		cached  *tgbotapi.Message
		channel string
	}{
		"topic":         {&tgbotapi.Message{MessageID: 42, Chat: &forum, IsTopicMessage: true, MessageThreadID: 7}, "-100/7"},
		"general topic": {&tgbotapi.Message{MessageID: 42, Chat: &forum}, "-100"},
		"unknown topic": {},
	}

	for name, tc := range testcases {
		b, remote := newTestBridge(t, "")
		b.rememberMessage(tc.cached)
		b.handleReaction(&messageReactionUpdated{Chat: forum, MessageID: 42, NewReaction: []reactionType{emoji("👍")}})

		if tc.channel == "" {
			assert.Lenf(t, remote, 0, "case %s", name)
			continue
		}
		require.Lenf(t, remote, 1, "case %s", name)
		assert.Equalf(t, tc.channel, (<-remote).Channel, "case %s", name)
	}
}

func TestHandleReactionIgnored(t *testing.T) {
	testcases := map[string]struct {
		settings string
		old, new []reactionType
	}{
		"unchanged": {old: []reactionType{emoji("👍")}, new: []reactionType{emoji("👍")}},
		"disabled":  {settings: "ReactionDisable=true", new: []reactionType{emoji("👍")}},
	}

	for name, tc := range testcases {
		b, remote := newTestBridge(t, tc.settings)
		b.handleReaction(&messageReactionUpdated{OldReaction: tc.old, NewReaction: tc.new})
		assert.Lenf(t, remote, 0, "case %s", name)
	}
}

func reactionExtra(info config.ReactionInfo) map[string][]interface{} {
	return map[string][]interface{}{config.EventReaction: {info}}
}

func TestHandleReactionChanges(t *testing.T) {
	paid := reactionType{Type: "paid"}
	testcases := map[string]struct {
		old, new []reactionType
		text     string
		info     config.ReactionInfo
	}{
		"add second": {
			old:  []reactionType{emoji("👍")},
			new:  []reactionType{emoji("👍"), paid},
			text: "reacted ⭐ to a message",
			info: config.ReactionInfo{Emojis: []string{"👍", "⭐"}},
		},
		"remove one": {
			old:  []reactionType{emoji("👍"), emoji("🔥")},
			new:  []reactionType{emoji("🔥")},
			info: config.ReactionInfo{Emojis: []string{"🔥"}},
		},
		"remove all": {
			old: []reactionType{emoji("👍")},
		},
		"custom only": {
			new:  []reactionType{custom("1")},
			text: "reacted a custom emoji to a message",
			info: config.ReactionInfo{TextOnly: true},
		},
		"emoji replaced by custom": {
			old:  []reactionType{emoji("👍")},
			new:  []reactionType{custom("1")},
			text: "reacted a custom emoji to a message",
			info: config.ReactionInfo{TextOnly: true},
		},
		"mixed": {
			new:  []reactionType{custom("1"), emoji("👍")},
			text: "reacted a custom emoji 👍 to a message",
			info: config.ReactionInfo{Emojis: []string{"👍"}},
		},
	}

	for name, tc := range testcases {
		b, remote := newTestBridge(t, "")
		b.handleReaction(&messageReactionUpdated{MessageID: 42, OldReaction: tc.old, NewReaction: tc.new})

		require.Lenf(t, remote, 1, "case %s", name)
		msg := <-remote
		assert.Equalf(t, config.EventReaction, msg.Event, "case %s", name)
		assert.Equalf(t, tc.text, msg.Text, "case %s", name)
		assert.Equalf(t, reactionExtra(tc.info), msg.Extra, "case %s", name)
	}
}

func TestAllowedUpdates(t *testing.T) {
	b, _ := newTestBridge(t, "")
	assert.Contains(t, b.allowedUpdates(), "message_reaction")

	b, _ = newTestBridge(t, "ReactionDisable=true")
	assert.Equal(t, []string{"message", "edited_message", "channel_post", "edited_channel_post"}, b.allowedUpdates())
}
