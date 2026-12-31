package bxmpp

import (
	"bytes"
	"encoding/xml"
	"strings"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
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
func (b *Bxmpp) sendReaction(msg *config.Message) bool {
	// webhooks can't send reactions
	if b.GetString("WebhookURL") != "" {
		return false
	}

	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		room := msg.Channel + "@" + b.GetString("Muc")
		stanzaID, ok := b.stanzaIDs.Get(cacheKey(room, msg.ParentID))
		if !ok {
			return false
		}
		sid := stanzaID.(string) //nolint:forcetypeassert

		// a reactions stanza replaces all earlier reactions of its sender
		err := b.reactions.Replace(cacheKey(room, sid), msg, info.Emojis, func(union []string) error {
			_, err := b.out().SendOrg(reactionStanza(room, xid.New().String(), sid, union))
			return err
		})
		if err != nil {
			b.Log.Errorf("sending reaction failed: %s", err)
			return false
		}
		return true
	})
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
