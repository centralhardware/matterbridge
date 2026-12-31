package gateway

import (
	"io/ioutil"
	"testing"
	"time"

	"github.com/42wim/matterbridge/bridge"
	"github.com/42wim/matterbridge/bridge/config"
	lru "github.com/hashicorp/golang-lru"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingBridger struct {
	sent chan config.Message
}

func (r *recordingBridger) Send(msg config.Message) (string, error) {
	r.sent <- msg
	return "", nil
}
func (r *recordingBridger) Connect() error                       { return nil }
func (r *recordingBridger) JoinChannel(config.ChannelInfo) error { return nil }
func (r *recordingBridger) Disconnect() error                    { return nil }

// reactionGateway has a telegram source and one destination of the given protocol,
// with PreserveThreading off.
func reactionGateway(t *testing.T, protocol string) (*Gateway, *bridge.Bridge, chan config.Message) {
	logger := logrus.New()
	logger.SetOutput(ioutil.Discard)
	cfg := config.NewConfigFromString(logger, []byte("[telegram.t]\n["+protocol+".t]\n"))
	newBridge := func(proto string, bridger bridge.Bridger) *bridge.Bridge {
		return &bridge.Bridge{
			Account:  proto + ".t",
			Protocol: proto,
			Name:     "t",
			Config:   cfg,
			General:  &config.Protocol{},
			Log:      logrus.NewEntry(logger),
			Bridger:  bridger,
		}
	}
	sent := make(chan config.Message, 1)
	dest := newBridge(protocol, &recordingBridger{sent: sent})
	source := newBridge("telegram", &recordingBridger{})

	cache, err := lru.New(10)
	require.NoError(t, err)
	gw := &Gateway{
		Config:   cfg,
		Router:   &Router{},
		MyConfig: &config.Gateway{},
		Name:     "gw",
		Messages: cache,
		Bridges:  map[string]*bridge.Bridge{source.Account: source, dest.Account: dest},
		Channels: map[string]*config.ChannelInfo{},
		logger:   logrus.NewEntry(logger),
	}
	for _, br := range []*bridge.Bridge{source, dest} {
		id := "room" + br.Account
		gw.Channels[id] = &config.ChannelInfo{
			Name: "room", Account: br.Account, ID: id, Direction: "inout", SameChannel: map[string]bool{},
		}
	}
	return gw, dest, sent
}

func reaction(text string) *config.Message {
	return &config.Message{
		Account:  "telegram.t",
		Protocol: "telegram",
		Channel:  "room",
		Gateway:  "gw",
		Event:    config.EventReaction,
		ParentID: "42",
		Text:     text,
		Extra: map[string][]interface{}{
			config.EventReaction: {config.ReactionInfo{Emojis: []string{"👍"}}},
		},
	}
}

func receive(t *testing.T, sent chan config.Message) config.Message {
	select {
	case msg := <-sent:
		return msg
	case <-time.After(5 * time.Second):
		require.FailNow(t, "nothing was sent")
		return config.Message{}
	}
}

func TestReactionDowngrade(t *testing.T) {
	gw, dest, sent := reactionGateway(t, "irc")

	rmsg := reaction("reacted 👍 to a message")
	gw.handleMessage(rmsg, dest)
	msg := receive(t, sent)
	assert.Equal(t, config.EventUserAction, msg.Event)
	assert.Equal(t, "reacted 👍 to a message", msg.Text)
	assert.Empty(t, msg.Extra)
	// without PreserveThreading the parent is not looked up, as for any message
	assert.Equal(t, config.ParentIDNotFound, msg.ParentID)
	// the message is shared between bridges
	assert.Equal(t, reaction("reacted 👍 to a message"), rmsg)

	// removals are dropped
	gw.handleMessage(reaction(""), dest)
	select {
	case msg := <-sent:
		assert.Failf(t, "removal was sent", "%#v", msg)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestReactionParentID(t *testing.T) {
	testcases := map[string]struct {
		key, downstream string
		parentID        string
	}{
		"from telegram": {key: "telegram 42", downstream: "xmpp abc", parentID: "abc"},
		"from xmpp":     {key: "xmpp abc", downstream: "telegram 42", parentID: "abc"},
		"unknown":       {key: "telegram 1", downstream: "xmpp abc", parentID: config.ParentIDNotFound},
	}

	for name, tc := range testcases {
		gw, dest, sent := reactionGateway(t, "xmpp")
		br := dest
		if tc.key == "xmpp abc" {
			br = gw.Bridges["telegram.t"]
		}
		gw.Messages.Add(tc.key, []*BrMsgID{{br, tc.downstream, "room" + br.Account}})

		gw.handleMessage(reaction(""), dest)
		msg := receive(t, sent)
		assert.Equalf(t, config.EventReaction, msg.Event, "case %s", name)
		assert.Equalf(t, tc.parentID, msg.ParentID, "case %s", name)
		assert.Lenf(t, msg.Extra[config.EventReaction], 1, "case %s", name)
	}
}
