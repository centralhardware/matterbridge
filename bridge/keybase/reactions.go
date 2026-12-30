package bkeybase

import (
	"strconv"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	"github.com/keybase/go-keybase-chat-bot/kbchat"
	"github.com/keybase/go-keybase-chat-bot/kbchat/types/chat1"
)

// keybaseSender is the part of kbchat.API used to send messages
type keybaseSender interface {
	SendMessageByTeamName(teamName string, inChannel *string, body string, args ...interface{}) (kbchat.SendResponse, error)
	ReactByChannel(channel chat1.ChatChannel, msgID chat1.MessageID, reaction string) (kbchat.SendResponse, error)
}

func (b *Bkeybase) out() keybaseSender {
	if b.sender != nil {
		return b.sender
	}
	return b.kbc
}

// sendReaction updates the reactions of our user on the parent message.
// It returns false if the text of the message has to be sent instead.
func (b *Bkeybase) sendReaction(msg *config.Message) bool {
	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		id, err := strconv.Atoi(msg.ParentID)
		if err != nil || id <= 0 {
			return false
		}
		channel := chat1.ChatChannel{Name: b.team, MembersType: "team", TopicName: b.channel}

		// Reacting a second time removes the reaction again
		react := func(name string) error {
			_, err := b.out().ReactByChannel(channel, chat1.MessageID(id), ":"+name+":")
			return err
		}
		shown, errs := b.reactions.Sync(b.channel+" "+msg.ParentID, msg, info.Emojis,
			func(e string) (string, error) {
				return helper.AddByName(helper.EmojiShortcodes(e), react)
			},
			func(_, name string) error {
				return react(name)
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}
