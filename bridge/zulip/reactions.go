package bzulip

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"strconv"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	gzb "github.com/matterbridge/gozulipbot"
)

// sendReaction updates the reactions of the bot on the parent message.
// It returns false if the text of the message has to be sent instead.
func (b *Bzulip) sendReaction(msg *config.Message) bool {
	return helper.NativeReaction(msg, func(info config.ReactionInfo) bool {
		id, err := strconv.Atoi(msg.ParentID)
		// sendMessage returns 0 if the server refused the message
		if err != nil || id <= 0 {
			return false
		}
		target := gzb.EventMessage{ID: id}

		shown, errs := b.reactions.Sync(msg.ParentID, msg, info.Emojis,
			func(e string) (string, error) {
				return helper.AddByName(helper.EmojiShortcodes(e), func(name string) error {
					resp, err := b.bot.React(target, name)
					return checkReaction(resp, err, "REACTION_ALREADY_EXISTS")
				})
			},
			func(_, name string) error {
				resp, err := b.bot.Unreact(target, name)
				return checkReaction(resp, err, "REACTION_DOES_NOT_EXIST")
			})
		for _, err := range errs {
			b.Log.Errorf("updating reaction failed: %s", err)
		}
		return shown
	})
}

// checkReaction returns the error of a reaction request.
// The error code done means there was nothing to do.
func checkReaction(resp *http.Response, err error, done string) error {
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}

	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var result struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
	}
	if json.Unmarshal(body, &result) == nil && result.Code == done {
		return nil
	}
	return fmt.Errorf("reaction failed with status %d: %s", resp.StatusCode, result.Msg)
}
