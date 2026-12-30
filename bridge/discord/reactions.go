package bdiscord

import (
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
)

// sendReaction updates the reactions of the bot on the parent message, which also
// works for messages sent by webhooks. It returns false if the text of the message
// has to be sent instead.
func (b *Bdiscord) sendReaction(msg *config.Message, channelID string) bool {
	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		shown, errs := b.reactions.Sync(channelID+" "+msg.ParentID, msg, info.Emojis,
			func(e string) (string, error) {
				e = helper.QualifiedEmoji(e)
				return e, b.c.MessageReactionAdd(channelID, msg.ParentID, e)
			},
			func(_, id string) error {
				return b.c.MessageReactionRemove(channelID, msg.ParentID, id, "@me")
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}
