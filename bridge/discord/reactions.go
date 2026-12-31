package bdiscord

import (
	"strings"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
)

// sendReaction updates the reactions of the bot on the parent message, which also
// works for messages sent by webhooks. It returns false if the text of the message
// has to be sent instead.
func (b *Bdiscord) sendReaction(msg *config.Message, channelID string) bool {
	// the ID of a split message is a list, react to its first part
	messageID, _, _ := strings.Cut(msg.ParentID, ";")

	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		shown, errs := b.reactions.Sync(channelID+" "+messageID, msg, info.Emojis,
			func(e string) (string, error) {
				e = helper.QualifiedEmoji(e)
				return e, b.c.MessageReactionAdd(channelID, messageID, e)
			},
			func(_, id string) error {
				return b.c.MessageReactionRemove(channelID, messageID, id, "@me")
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}
