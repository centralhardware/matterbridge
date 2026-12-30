package bsshchat

import (
	"bytes"
	"io"
	"testing"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type buffer struct{ bytes.Buffer }

func (*buffer) Close() error { return nil }

func newTestBridge() (*Bsshchat, *buffer) {
	logger := logrus.New()
	logger.SetOutput(io.Discard)
	b := New(&bridge.Config{Bridge: &bridge.Bridge{
		Log:     logrus.NewEntry(logger),
		General: &config.Protocol{},
	}}).(*Bsshchat)
	w := &buffer{}
	b.w = w
	return b, w
}

func send(t *testing.T, b *Bsshchat, w *buffer, msg config.Message) (string, string) {
	t.Helper()
	w.Reset()
	id, err := b.Send(msg)
	require.NoError(t, err)
	return id, w.String()
}

func TestSendNewMessage(t *testing.T) {
	b, w := newTestBridge()

	id, out := send(t, b, w, config.Message{Username: "<bob> ", Text: "hi\n\n/there"})
	assert.NotEmpty(t, id)
	assert.Equal(t, "<bob> hi\r\n<bob>  /there\r\n", out)

	id, out = send(t, b, w, config.Message{Username: "bob: ", Text: "waves", Event: config.EventUserAction})
	assert.NotEmpty(t, id)
	assert.Equal(t, "bob: /me waves\r\n", out)

	id, out = send(t, b, w, config.Message{Username: "<bob> ", Extra: map[string][]interface{}{
		"file": {config.FileInfo{URL: "https://example.com/a.png"}},
	}})
	assert.NotEmpty(t, id)
	assert.Equal(t, "<bob> https://example.com/a.png\r\n", out)
}

func TestSendBlankMessage(t *testing.T) {
	b, w := newTestBridge()

	id, out := send(t, b, w, config.Message{Username: "<bob> ", Text: " \n"})
	assert.Empty(t, id)
	assert.Empty(t, out)
}

func TestSendEdit(t *testing.T) {
	b, w := newTestBridge()

	for username, prefix := range map[string]string{
		"<bob> ": "<bob> ✏️: ",
		"bob: ":  "bob ✏️: ",
		"":       "✏️: ",
	} {
		id, out := send(t, b, w, config.Message{ID: "1", Username: username, Text: "one\ntwo"})
		assert.Equal(t, "1", id)
		assert.Equal(t, prefix+"one\r\n"+prefix+"two\r\n", out)
	}

	_, out := send(t, b, w, config.Message{ID: "1", Username: "<bob> ", Text: "waves", Event: config.EventUserAction})
	assert.Equal(t, "<bob> ✏️: waves\r\n", out)

	_, out = send(t, b, w, config.Message{ID: "1", Username: "<bob> ", Extra: map[string][]interface{}{
		"file": {config.FileInfo{URL: "https://example.com/a.png"}},
	}})
	assert.Equal(t, "<bob> ✏️: https://example.com/a.png\r\n", out)
}

func TestSendDelete(t *testing.T) {
	b, w := newTestBridge()

	id, _ := send(t, b, w, config.Message{Username: "bob: ", Text: "hi"})

	_, out := send(t, b, w, config.Message{ID: id, Event: config.EventMsgDelete})
	assert.Equal(t, "bob 🗑 message deleted\r\n", out)

	_, out = send(t, b, w, config.Message{ID: "unknown", Username: "<eve> ", Event: config.EventMsgDelete})
	assert.Equal(t, "<eve> 🗑 message deleted\r\n", out)

	_, out = send(t, b, w, config.Message{Username: "<bob> ", Event: config.EventMsgDelete})
	assert.Empty(t, out)
}
