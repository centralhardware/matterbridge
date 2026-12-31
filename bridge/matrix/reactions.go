package bmatrix

import (
	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	matrix "github.com/matterbridge/gomatrix"
)

type annotationRelation struct {
	Type    string `json:"rel_type"`
	EventID string `json:"event_id"`
	Key     string `json:"key"`
}

type reactionContent struct {
	RelatesTo annotationRelation `json:"m.relates_to"`
}

// sendReaction updates the annotations of the bridge on the parent event.
// It returns false if the text of the message has to be sent instead.
func (b *Bmatrix) sendReaction(msg *config.Message, room string) bool {
	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		shown, errs := b.reactions.Sync(room+" "+msg.ParentID, msg, info.Emojis,
			func(e string) (string, error) {
				content := reactionContent{annotationRelation{
					Type:    "m.annotation",
					EventID: msg.ParentID,
					Key:     helper.QualifiedEmoji(e),
				}}
				var eventID string
				err := b.retry(func() error {
					resp, err := b.mc.SendMessageEvent(room, "m.reaction", content)
					if err != nil {
						return err
					}
					eventID = resp.EventID
					return nil
				})
				// left from before a restart, its event id is unknown
				if err != nil && handleError(err).Errcode == "M_DUPLICATE_ANNOTATION" {
					return "", nil
				}
				return eventID, err
			},
			func(_, eventID string) error {
				if eventID == "" {
					return nil
				}
				return b.retry(func() error {
					_, err := b.mc.RedactEvent(room, eventID, &matrix.ReqRedact{})
					return err
				})
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}
