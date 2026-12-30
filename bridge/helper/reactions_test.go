package helper

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeReactions struct {
	calls []string
	fail  map[string]bool
}

func (f *fakeReactions) add(e string) (string, error) {
	f.calls = append(f.calls, "+"+e)
	if f.fail[e] {
		return "", errors.New("refused")
	}
	return "id" + e, nil
}

func (f *fakeReactions) remove(e, id string) error {
	f.calls = append(f.calls, "-"+e+" "+id)
	if f.fail["-"+e] {
		return errors.New("refused")
	}
	return nil
}

func (f *fakeReactions) take() []string {
	calls := f.calls
	f.calls = nil
	return calls
}

func update(user string, at int) *config.Message {
	return &config.Message{Account: "telegram.t", UserID: user, Timestamp: time.Unix(int64(at), 0)}
}

func TestReactionTrackerSync(t *testing.T) {
	tracker := NewReactionTracker()
	f := &fakeReactions{fail: map[string]bool{}}
	sync := func(user string, at int, emojis ...string) bool {
		shown, _ := tracker.Sync("m", update(user, at), emojis, f.add, f.remove)
		return shown
	}

	assert.True(t, sync("1", 10, "a"))
	assert.Equal(t, []string{"+a"}, f.take())

	// only the differences of the union are sent
	assert.True(t, sync("2", 11, "a", "b"))
	assert.Equal(t, []string{"+b"}, f.take())
	assert.True(t, sync("1", 12))
	assert.Empty(t, f.take())
	assert.True(t, sync("2", 20, "b"))
	assert.Equal(t, []string{"-a ida"}, f.take())

	// stale updates are ignored
	assert.True(t, sync("2", 15, "c"))
	assert.Empty(t, f.take())

	// a failed add isn't recorded, and is tried again
	f.fail["c"] = true
	assert.False(t, sync("1", 21, "c"))
	assert.Equal(t, []string{"+c"}, f.take())
	// nothing new was added by this user
	assert.True(t, sync("2", 22, "b"))
	assert.Equal(t, []string{"+c"}, f.take())
	f.fail["c"] = false
	assert.True(t, sync("2", 23, "b"))
	assert.Equal(t, []string{"+c"}, f.take())

	// one of several new ones is enough
	f.fail["d"] = true
	assert.True(t, sync("3", 24, "d", "e"))
	assert.Equal(t, []string{"+d", "+e"}, f.take())

	// a failed removal is tried again
	f.fail["-b"] = true
	sync("2", 30)
	assert.Contains(t, f.take(), "-b idb")
	f.fail["-b"] = false
	sync("2", 31)
	assert.Contains(t, f.take(), "-b idb")
}

func TestReactionTrackerEviction(t *testing.T) {
	tracker := NewReactionTracker()
	f := &fakeReactions{}
	for i := 0; i <= reactionCacheSize; i++ {
		tracker.Sync(fmt.Sprint(i), update("1", 10), []string{"a"}, f.add, f.remove)
	}
	assert.Equal(t, reactionCacheSize, tracker.targets.Len())
	f.take()

	// the state of the oldest message is gone, so there's nothing to remove
	tracker.Sync("0", update("1", 11), nil, f.add, f.remove)
	assert.Empty(t, f.take())
}

func TestEmojiForms(t *testing.T) {
	// reactions offered by Telegram, fully qualified
	qualified := strings.Fields("👍 👎 ❤️ 🔥 🥰 👏 😁 🤔 🤯 😱 🤬 😢 🎉 🤩 🤮 💩 🙏 👌 🕊️ 🤡 🥱 🥴 😍 🐳 ❤️‍🔥 🌚 🌭 💯 🤣 ⚡ 🍌 🏆 💔 🤨 😐 🍓 🍾 💋 " +
		"🖕 😈 😴 😭 🤓 👻 👨‍💻 👀 🎃 🙈 😇 😨 🤝 ✍️ 🤗 🫡 🎅 🎄 ☃️ 💅 🤪 🗿 🆒 💘 🙉 🦄 😘 💊 🙊 😎 👾 🤷‍♂️ 🤷 🤷‍♀️ 😡 ⭐")
	for _, e := range qualified {
		assert.Equalf(t, e, QualifiedEmoji(StripVariationSelector(e)), "%+q", e)
		assert.Equalf(t, e, QualifiedEmoji(e), "%+q", e)
		assert.NotEmptyf(t, EmojiShortcodes(StripVariationSelector(e)), "%+q", e)
	}
	assert.Equal(t, "x", QualifiedEmoji("x"))
	assert.Empty(t, EmojiShortcodes("x"))

	for e, first := range map[string]string{
		"👍": "+1", "❤": "heart", "🕊": "dove_of_peace", "✍": "writing_hand", "🤷‍♂": "man-shrugging", "⭐": "star",
	} {
		require.NotEmpty(t, EmojiShortcodes(e))
		assert.Equalf(t, first, EmojiShortcodes(e)[0], "%+q", e)
	}
}

func TestAddByName(t *testing.T) {
	name, err := AddByName([]string{"a", "b", "c"}, func(name string) error {
		if name == "a" {
			return errors.New("unknown")
		}
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, "b", name)

	_, err = AddByName(nil, nil)
	assert.Error(t, err)
}

func TestReactionFallback(t *testing.T) {
	reaction := func(text string) config.Message {
		return config.Message{
			Event:    config.EventReaction,
			Text:     text,
			ParentID: "p",
			Extra:    map[string][]interface{}{config.EventReaction: {config.ReactionInfo{}}},
		}
	}

	msg := reaction("reacted")
	require.True(t, ReactionFallback(&msg, false))
	assert.Equal(t, config.Message{Event: config.EventUserAction, Text: "reacted", Extra: map[string][]interface{}{}}, msg)

	msg = reaction("reacted")
	require.True(t, ReactionFallback(&msg, true))
	assert.Equal(t, "p", msg.ParentID)

	msg = reaction("")
	assert.False(t, ReactionFallback(&msg, false))
}

func TestNativeReaction(t *testing.T) {
	info := config.ReactionInfo{}
	msg := &config.Message{ParentID: "p", Extra: map[string][]interface{}{config.EventReaction: {info}}}
	calls := 0
	send := func(config.ReactionInfo) bool { calls++; return true }

	assert.True(t, NativeReaction(msg, send))
	for _, parent := range []string{"", config.ParentIDNotFound} {
		msg.ParentID = parent
		assert.False(t, NativeReaction(msg, send))
	}
	assert.Equal(t, 1, calls)

	// reactions may have to be removed even if the text is sent
	msg.ParentID = "p"
	msg.Extra[config.EventReaction] = []interface{}{config.ReactionInfo{TextOnly: true}}
	assert.False(t, NativeReaction(msg, send))
	assert.Equal(t, 2, calls)
}
