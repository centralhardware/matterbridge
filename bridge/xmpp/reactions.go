package bxmpp

import (
	"bytes"
	"encoding/xml"
	"sort"
	"strings"
	"time"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/matterbridge/go-xmpp"
	"github.com/rs/xid"
)

const (
	cacheSize = 5000

	nsStanzaID  = "urn:xmpp:sid:0"
	nsReactions = "urn:xmpp:reactions:0"
)

// xmppSender is the part of xmpp.Client used to send messages
type xmppSender interface {
	Send(chat xmpp.Chat) (int, error)
	SendOOB(chat xmpp.Chat) (int, error)
	SendOrg(org string) (int, error)
}

func (b *Bxmpp) out() xmppSender {
	if b.sender != nil {
		return b.sender
	}
	return b.xc
}

// reactionTarget holds the reactions relayed to one message
type reactionTarget struct {
	reactors map[string]reactorState
	// sent is the union which was last sent, valid if isSent
	sent   string
	isSent bool
}

type reactorState struct {
	emojis    []string
	timestamp time.Time
}

// union returns the distinct emojis of all reactors in a stable order
func (t *reactionTarget) union() []string {
	seen := make(map[string]bool)
	var emojis []string
	for _, r := range t.reactors {
		for _, e := range r.emojis {
			if !seen[e] {
				seen[e] = true
				emojis = append(emojis, e)
			}
		}
	}
	sort.Strings(emojis)
	return emojis
}

func cacheKey(room, id string) string {
	return strings.ToLower(room) + " " + id
}

// rememberStanzaID caches the stanza-id the room assigned to a message.
// Reactions in a MUC have to reference it instead of the message id.
func (b *Bxmpp) rememberStanzaID(message xmpp.Chat) {
	if message.ID == "" {
		return
	}
	room := strings.SplitN(message.Remote, "/", 2)[0]

	for _, elem := range message.OtherElem {
		if elem.XMLName.Space != nsStanzaID || elem.XMLName.Local != "stanza-id" {
			continue
		}

		var id, by string
		for _, attr := range elem.Attr {
			switch {
			case attr.Name.Space != "":
			case attr.Name.Local == "id":
				id = attr.Value
			case attr.Name.Local == "by":
				by = attr.Value
			}
		}

		// stanza-ids by anyone but the room can be set by the sender
		if id != "" && strings.EqualFold(by, room) {
			// never overwrite, so reusing a message id can't redirect reactions
			b.stanzaIDs.ContainsOrAdd(cacheKey(room, message.ID), id)
			return
		}
	}
}

// sendReaction updates the XEP-0444 reactions of the bridge on the parent message.
// It returns false if the text of the message has to be sent instead.
func (b *Bxmpp) sendReaction(msg *config.Message) (bool, error) {
	// webhooks can't send reactions
	if b.GetString("WebhookURL") != "" || len(msg.Extra[config.EventReaction]) == 0 {
		return false, nil
	}
	info, ok := msg.Extra[config.EventReaction][0].(config.ReactionInfo)
	if !ok {
		return false, nil
	}

	room := msg.Channel + "@" + b.GetString("Muc")
	stanzaID, ok := b.stanzaIDs.Get(cacheKey(room, msg.ParentID))
	if !ok {
		return false, nil
	}

	if err := b.updateReactions(room, stanzaID.(string), msg, info.Emojis); err != nil {
		return false, err
	}
	return !info.TextOnly, nil
}

// updateReactions stores the reactions of one user and sends the new union of all
// users, as a reactions stanza replaces all earlier reactions of its sender.
func (b *Bxmpp) updateReactions(room, stanzaID string, msg *config.Message, emojis []string) error {
	// held while sending, so an older union can't overtake a newer one
	b.reactionMutex.Lock()
	defer b.reactionMutex.Unlock()

	key := cacheKey(room, stanzaID)
	var target *reactionTarget
	if v, ok := b.reactions.Get(key); ok {
		target = v.(*reactionTarget)
	} else {
		target = &reactionTarget{reactors: make(map[string]reactorState)}
		b.reactions.Add(key, target)
	}

	// The gateway sends concurrently, so updates can arrive out of order.
	// Removals are kept too, to recognize older updates.
	reactor := msg.Account + " " + msg.UserID
	if old, ok := target.reactors[reactor]; ok && msg.Timestamp.Before(old.timestamp) {
		return nil
	}
	target.reactors[reactor] = reactorState{emojis: emojis, timestamp: msg.Timestamp}

	union := target.union()
	joined := strings.Join(union, " ")
	// An unknown target is always sent: after a restart there may be reactions to remove.
	if target.isSent && target.sent == joined {
		return nil
	}

	if _, err := b.out().SendOrg(reactionStanza(room, xid.New().String(), stanzaID, union)); err != nil {
		return err
	}
	target.sent, target.isSent = joined, true
	return nil
}

// reactionStanza builds a XEP-0444 message, without a body
func reactionStanza(room, msgID, stanzaID string, emojis []string) string {
	var buf bytes.Buffer
	write := func(prefix, value, suffix string) {
		buf.WriteString(prefix)
		// writing to a bytes.Buffer can't fail
		_ = xml.EscapeText(&buf, []byte(value))
		buf.WriteString(suffix)
	}

	write("<message to='", room, "' type='groupchat'")
	write(" id='", msgID, "'>")
	write("<reactions xmlns='"+nsReactions+"' id='", stanzaID, "'>")
	for _, e := range emojis {
		write("<reaction>", e, "</reaction>")
	}
	buf.WriteString("</reactions><store xmlns='urn:xmpp:hints'/></message>")

	return buf.String()
}
