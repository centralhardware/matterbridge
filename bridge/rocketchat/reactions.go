package brocketchat

import (
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	"github.com/matterbridge/Rocket.Chat.Go.SDK/models"
)

// rocketSender is the part of realtime.Client used to post and react
type rocketSender interface {
	SendMessage(message *models.Message) (*models.Message, error)
	ReactToMessage(message *models.Message, reaction string) error
}

func (b *Brocketchat) out() rocketSender {
	if b.sender != nil {
		return b.sender
	}
	return b.c
}

// sendReaction updates the reactions of our user on the parent message.
// It returns false if the text of the message has to be sent instead.
func (b *Brocketchat) sendReaction(msg *config.Message) bool {
	// webhooks can't send reactions
	if b.GetString("WebhookURL") != "" || (b.c == nil && b.sender == nil) {
		return false
	}

	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		// ReactToMessage toggles, so it is only called on a change of the state
		react := func(name string) error {
			// the changed message is streamed again, don't relay it as a new one
			b.cache.Add(msg.ParentID, true)
			return b.out().ReactToMessage(&models.Message{ID: msg.ParentID}, ":"+name+":")
		}
		shown, errs := b.reactions.Sync(msg.ParentID, msg, info.Emojis,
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
