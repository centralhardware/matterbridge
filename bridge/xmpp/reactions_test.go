package bxmpp

import (
	"bytes"
	"encoding/xml"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/matterbridge/go-xmpp"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testRoom = "room@muc.example.org"

type fakeSender struct {
	chats []xmpp.Chat
	raw   []string
}

func (f *fakeSender) Send(chat xmpp.Chat) (int, error) {
	f.chats = append(f.chats, chat)
	return 0, nil
}
func (f *fakeSender) SendOOB(xmpp.Chat) (int, error) { return 0, nil }
func (f *fakeSender) SendOrg(org string) (int, error) {
	f.raw = append(f.raw, org)
	return 0, nil
}

func newTestBridge(t *testing.T, settings string) (*Bxmpp, *fakeSender) {
	logger := logrus.New()
	logger.SetOutput(ioutil.Discard)
	b, ok := New(&bridge.Config{
		Bridge: &bridge.Bridge{
			Account: "xmpp.test",
			Log:     logrus.NewEntry(logger),
			Config: config.NewConfigFromString(logger,
				[]byte("[xmpp.test]\nMuc=\"muc.example.org\"\nNick=\"bot\"\n"+settings)),
			General: &config.Protocol{},
		},
	}).(*Bxmpp)
	require.True(t, ok)
	sender := &fakeSender{}
	b.sender = sender
	b.setConnected(true)
	return b, sender
}

func stanzaIDElem(id, by string) xmpp.XMLElement {
	return xmpp.XMLElement{
		XMLName: xml.Name{Space: nsStanzaID, Local: "stanza-id"},
		Attr:    []xml.Attr{{Name: xml.Name{Local: "id"}, Value: id}, {Name: xml.Name{Local: "by"}, Value: by}},
	}
}

func groupchat(id string, elems ...xmpp.XMLElement) xmpp.Chat {
	return xmpp.Chat{Type: "groupchat", Remote: testRoom + "/alice", ID: id, OtherElem: elems}
}

func reactionMsg(user string, at int, text string, emojis ...string) config.Message {
	return config.Message{
		Account:   "telegram.test",
		UserID:    user,
		Username:  "<" + user + "> ",
		Channel:   "room",
		Event:     config.EventReaction,
		ParentID:  "msg1",
		Text:      text,
		Timestamp: time.Unix(int64(at), 0),
		Extra: map[string][]interface{}{
			config.EventReaction: {config.ReactionInfo{Emojis: emojis}},
		},
	}
}

type sentReactions struct {
	To        string    `xml:"to,attr"`
	Type      string    `xml:"type,attr"`
	Body      *string   `xml:"body"`
	Store     *struct{} `xml:"urn:xmpp:hints store"`
	Reactions struct {
		ID       string   `xml:"id,attr"`
		Reaction []string `xml:"reaction"`
	} `xml:"urn:xmpp:reactions:0 reactions"`
}

func parseSent(t *testing.T, stanza string) sentReactions {
	var s sentReactions
	require.NoError(t, xml.Unmarshal([]byte(stanza), &s))
	return s
}

func send(t *testing.T, b *Bxmpp, msg config.Message) string {
	id, err := b.Send(msg)
	require.NoError(t, err)
	return id
}

// fakeServer accepts any login and then sends stanza. It waits for the client
// before each reply, as the client starts a new decoder for every stream.
func fakeServer(listener net.Listener, stanza string) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}

	stream := "<stream:stream xmlns='jabber:client' xmlns:stream='http://etherx.jabber.org/streams' version='1.0'>"
	steps := []struct{ expect, reply string }{
		{"<stream:stream", stream + "<stream:features><mechanisms xmlns='urn:ietf:params:xml:ns:xmpp-sasl'>" +
			"<mechanism>PLAIN</mechanism></mechanisms></stream:features>"},
		{"<auth", "<success xmlns='urn:ietf:params:xml:ns:xmpp-sasl'/>"},
		{"<stream:stream", stream + "<stream:features/>"},
		{"<bind", "<iq type='result' id='1'><bind xmlns='urn:ietf:params:xml:ns:xmpp-bind'><jid>a@b/c</jid></bind></iq>"},
		{"<presence", stanza},
	}

	var received []byte
	buf := make([]byte, 1024)
	for _, step := range steps {
		for !bytes.Contains(received, []byte(step.expect)) {
			n, err := conn.Read(buf)
			if err != nil {
				return err
			}
			received = append(received, buf[:n]...)
		}
		received = received[bytes.Index(received, []byte(step.expect))+len(step.expect):]
		if _, err := io.WriteString(conn, step.reply); err != nil {
			return err
		}
	}
	return nil
}

// Decoding has to keep the attributes of the stanza-id, otherwise reactions fall back to text.
func TestDecodeStanzaID(t *testing.T) {
	t.Setenv("HTTP_PROXY", "")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- fakeServer(listener, "<message from='"+testRoom+"/bot' type='groupchat' id='msg1'>"+
			"<body>hi</body><stanza-id xmlns='urn:xmpp:sid:0' id='sid1' by='"+testRoom+"'/></message></stream:stream>")
	}()

	client, err := xmpp.Options{
		Host:                         listener.Addr().String(),
		User:                         "a@b",
		Password:                     "secret",
		Mechanism:                    "PLAIN",
		NoTLS:                        true,
		InsecureAllowUnencryptedAuth: true,
	}.NewClient()
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, <-serverErr)

	m, err := client.Recv()
	require.NoError(t, err)
	chat, ok := m.(xmpp.Chat)
	require.True(t, ok)
	assert.Equal(t, "hi", chat.Text)
	assert.Equal(t, []string{""}, chat.Other)

	// our own messages are skipped, but their stanza-id is needed
	b, _ := newTestBridge(t, "")
	b.rememberStanzaID(chat)
	id, ok := b.stanzaIDs.Get(cacheKey(testRoom, "msg1"))
	require.True(t, ok)
	assert.Equal(t, "sid1", id)
}

func TestRememberStanzaID(t *testing.T) {
	b, _ := newTestBridge(t, "")
	get := func(id string) interface{} {
		v, _ := b.stanzaIDs.Get(cacheKey(testRoom, id))
		return v
	}

	// only the room is trusted
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("forged", "alice@example.org")))
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("forged", testRoom+"/alice")))
	assert.Nil(t, get("msg1"))

	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("forged", "example.org"), stanzaIDElem("sid1", testRoom)))
	assert.Equal(t, "sid1", get("msg1"))

	// reusing a message id doesn't redirect reactions
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("sid2", testRoom)))
	assert.Equal(t, "sid1", get("msg1"))
}

func TestSendReaction(t *testing.T) {
	b, sender := newTestBridge(t, "")
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("sid1", testRoom)))

	last := func(count int) []string {
		require.Len(t, sender.raw, count)
		s := parseSent(t, sender.raw[count-1])
		assert.Equal(t, testRoom, s.To)
		assert.Equal(t, "groupchat", s.Type)
		assert.Equal(t, "sid1", s.Reactions.ID)
		assert.Nil(t, s.Body)
		assert.NotNil(t, s.Store)
		return s.Reactions.Reaction
	}

	assert.Empty(t, send(t, b, reactionMsg("1", 10, "text", "👍")))
	assert.Equal(t, []string{"👍"}, last(1))

	// the union of all users is sent
	send(t, b, reactionMsg("2", 11, "text", "🔥", "👍"))
	assert.Equal(t, []string{"👍", "🔥"}, last(2))

	// unchanged union
	send(t, b, reactionMsg("1", 12, "text", "🔥"))
	assert.Len(t, sender.raw, 2)

	// removal
	send(t, b, reactionMsg("2", 20, ""))
	assert.Equal(t, []string{"🔥"}, last(3))

	// updates older than the stored one are ignored, also after a removal
	send(t, b, reactionMsg("2", 15, "text", "🎉"))
	assert.Len(t, sender.raw, 3)

	send(t, b, reactionMsg("1", 21, ""))
	assert.Empty(t, last(4))

	assert.Empty(t, sender.chats)
}

func TestSendReactionRemovalAfterRestart(t *testing.T) {
	b, sender := newTestBridge(t, "")
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("sid1", testRoom)))

	send(t, b, reactionMsg("1", 10, ""))
	require.Len(t, sender.raw, 1)
	assert.Empty(t, parseSent(t, sender.raw[0]).Reactions.Reaction)
}

func TestReactionStanzaEscaping(t *testing.T) {
	stanza := reactionStanza(`a'<&@muc`, "x'1", `s'"<>&`, []string{"<&>"})
	s := parseSent(t, stanza)
	assert.Equal(t, `a'<&@muc`, s.To)
	assert.Equal(t, `s'"<>&`, s.Reactions.ID)
	assert.Equal(t, []string{"<&>"}, s.Reactions.Reaction)
}

func TestSendReactionFallback(t *testing.T) {
	testcases := map[string]struct {
		settings  string
		unknownID bool
		textOnly  bool
		text      string
		native    int
		chats     int
	}{
		"unknown stanza-id":              {unknownID: true, text: "reacted 👍", chats: 1},
		"unknown stanza-id removal":      {unknownID: true},
		"text only":                      {textOnly: true, text: "reacted a custom emoji", native: 1, chats: 1},
		"text only with unknown message": {textOnly: true, unknownID: true, text: "reacted", chats: 1},
	}

	for name, tc := range testcases {
		b, sender := newTestBridge(t, tc.settings)
		if !tc.unknownID {
			b.rememberStanzaID(groupchat("msg1", stanzaIDElem("sid1", testRoom)))
		}
		msg := reactionMsg("1", 10, tc.text)
		msg.Extra[config.EventReaction] = []interface{}{config.ReactionInfo{TextOnly: tc.textOnly}}

		id := send(t, b, msg)
		assert.Lenf(t, sender.raw, tc.native, "case %s", name)
		require.Lenf(t, sender.chats, tc.chats, "case %s", name)
		if tc.chats > 0 {
			assert.NotEmptyf(t, id, "case %s", name)
			assert.Equalf(t, "/me <1> "+tc.text, sender.chats[0].Text, "case %s", name)
			assert.Emptyf(t, sender.chats[0].ReplaceID, "case %s", name)
		}
	}
}

func TestSendReactionWebhook(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := ioutil.ReadAll(r.Body)
		bodies = append(bodies, string(body))
	}))
	defer server.Close()

	b, sender := newTestBridge(t, "WebhookURL=\""+server.URL+"\"")
	b.rememberStanzaID(groupchat("msg1", stanzaIDElem("sid1", testRoom)))

	send(t, b, reactionMsg("1", 10, "reacted", "👍"))
	send(t, b, reactionMsg("1", 11, ""))

	assert.Empty(t, sender.raw)
	require.Len(t, bodies, 1)
	assert.Contains(t, bodies[0], "/me ")
}

func TestUploadID(t *testing.T) {
	b, sender := newTestBridge(t, "")
	upload := config.Message{
		Channel:  "room",
		Username: "<alice> ",
		Extra: map[string][]interface{}{"file": {
			config.FileInfo{URL: "https://example.org/1.png"},
			config.FileInfo{URL: "https://example.org/2.png"},
		}},
	}

	id := send(t, b, upload)
	require.Len(t, sender.chats, 2)
	require.NotEmpty(t, id)
	assert.Equal(t, sender.chats[0].ID, id)

	// a text edit of an upload doesn't replace the message with the URL
	send(t, b, config.Message{Channel: "room", ID: id, Text: "new caption"})
	require.Len(t, sender.chats, 3)
	assert.Empty(t, sender.chats[2].ReplaceID)

	// other messages are still corrected
	send(t, b, config.Message{Channel: "room", ID: "other", Text: "edit"})
	require.Len(t, sender.chats, 4)
	assert.Equal(t, "other", sender.chats[3].ReplaceID)

	// an edit with a file is sent as a new upload
	upload.ID = id
	assert.NotEqual(t, id, send(t, b, upload))
	require.Len(t, sender.chats, 6)
	assert.Empty(t, sender.chats[4].ReplaceID)
}
