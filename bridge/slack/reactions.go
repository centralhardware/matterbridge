package bslack

import (
	"fmt"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	"github.com/slack-go/slack"
)

// sendReaction updates the reactions of the bot on the parent message.
// It returns false if the text of the message has to be sent instead.
func (b *Bslack) sendReaction(msg *config.Message) bool {
	// reactions need a token, webhooks can't send them
	if b.GetString(tokenConfig) == "" || b.rtm == nil || b.channels == nil {
		return false
	}

	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		channel, err := b.channels.getChannel(msg.Channel)
		if err != nil {
			b.Log.Errorf("could not send reaction: %s", err)
			return false
		}
		item := slack.NewRefToMessage(channel.ID, msg.ParentID)

		shown, errs := b.reactions.Sync(channel.ID+" "+msg.ParentID, msg, info.Emojis,
			func(e string) (string, error) {
				return helper.AddByName(helper.EmojiShortcodes(e), func(name string) error {
					return b.callReaction(b.rtm.AddReaction, name, item, "already_reacted")
				})
			},
			func(_, name string) error {
				return b.callReaction(b.rtm.RemoveReaction, name, item, "no_reaction")
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}

// callReaction calls a reaction method, waiting out rate limits.
// The error done means there was nothing to do.
func (b *Bslack) callReaction(method func(string, slack.ItemRef) error, name string, item slack.ItemRef, done string) error {
	for {
		err := method(name, item)
		if err == nil || err.Error() == done {
			return nil
		}
		if err = handleRateLimit(b.Log, err); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
}
