package btelegram

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/42wim/matterbridge/bridge/config"
	"github.com/42wim/matterbridge/bridge/helper"
	tgbotapi "github.com/matterbridge/telegram-bot-api/v6"
)

const (
	snippetCacheSize     = 5000
	defaultSnippetLength = 50
	paidReactionEmoji    = "⭐"
)

// rememberedMessage is what is needed to relay a reaction on a message
type rememberedMessage struct {
	text    string
	topicID int // 0 if the message isn't in a forum topic
}

// tgUpdate is a tgbotapi.Update extended with the fields the library doesn't know about.
type tgUpdate struct {
	tgbotapi.Update
	MessageReaction *messageReactionUpdated `json:"message_reaction,omitempty"`
}

// messageReactionUpdated represents a change of a reaction on a message.
type messageReactionUpdated struct {
	Chat        tgbotapi.Chat  `json:"chat"`
	MessageID   int            `json:"message_id"`
	User        *tgbotapi.User `json:"user,omitempty"`
	ActorChat   *tgbotapi.Chat `json:"actor_chat,omitempty"`
	Date        int            `json:"date"`
	OldReaction []reactionType `json:"old_reaction"`
	NewReaction []reactionType `json:"new_reaction"`
}

type reactionType struct {
	Type          string `json:"type"`
	Emoji         string `json:"emoji,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// pollUpdates fetches updates like tgbotapi.GetUpdatesChan, but keeps the message reactions.
func (b *Btelegram) pollUpdates(cfg tgbotapi.UpdateConfig) <-chan tgUpdate {
	ch := make(chan tgUpdate, b.c.Buffer)

	go func() {
		for {
			updates, err := b.getUpdates(cfg)
			if err != nil {
				b.Log.Errorf("Failed to get updates, retrying in 3 seconds: %s", err)
				time.Sleep(time.Second * 3)

				continue
			}

			for _, update := range updates {
				if update.UpdateID >= cfg.Offset {
					cfg.Offset = update.UpdateID + 1
					ch <- update
				}
			}
		}
	}()

	return ch
}

func (b *Btelegram) getUpdates(cfg tgbotapi.UpdateConfig) ([]tgUpdate, error) {
	resp, err := b.c.Request(cfg)
	if err != nil {
		return nil, err
	}

	var updates []tgUpdate
	err = json.Unmarshal(resp.Result, &updates)

	return updates, err
}

// allowedUpdates returns the update types we want to receive. Telegram remembers
// the last list, so it always has to be sent explicitly.
func (b *Btelegram) allowedUpdates() []string {
	allowed := []string{"message", "edited_message", "channel_post", "edited_channel_post"}
	if !b.GetBool("ReactionDisable") {
		allowed = append(allowed, "message_reaction")
	}
	return allowed
}

// handleReaction relays a change of the reactions of a user on a message
func (b *Btelegram) handleReaction(reaction *messageReactionUpdated) {
	if b.GetBool("ReactionDisable") {
		return
	}

	added := addedReactions(reaction.OldReaction, reaction.NewReaction)
	removed := addedReactions(reaction.NewReaction, reaction.OldReaction)
	if len(added) == 0 && len(removed) == 0 {
		return
	}

	channel, ok := b.reactionChannel(reaction)
	if !ok {
		b.Log.Debugf("Ignoring reaction on message %d, its topic is unknown", reaction.MessageID)
		return
	}

	rmsg := config.Message{
		Account:  b.Account,
		Channel:  channel,
		Event:    config.EventReaction,
		ParentID: strconv.Itoa(reaction.MessageID),
		Extra: map[string][]interface{}{
			config.EventReaction: {config.ReactionInfo{
				Emojis:   reactionEmojis(reaction.NewReaction),
				TextOnly: len(added) > 0 && len(reactionEmojis(added)) == 0,
			}},
		},
	}

	if len(added) > 0 {
		target := "a message"
		if snippet := b.snippet(reaction.Chat.ID, reaction.MessageID); snippet != "" {
			target = `"` + snippet + `"`
		}
		rmsg.Text = "reacted " + reactionLabels(added) + " to " + target
	}

	b.handleUsername(&rmsg, &tgbotapi.Message{From: reaction.User, SenderChat: reaction.ActorChat})
	if reaction.User != nil {
		rmsg.Avatar = helper.GetAvatar(b.avatarMap, strconv.FormatInt(reaction.User.ID, 10), b.General)
	}

	b.Log.Debugf("<= Sending message from %s on %s to gateway", rmsg.Username, b.Account)
	b.Log.Debugf("<= Message is %#v", rmsg)
	b.Remote <- rmsg
}

// reactionChannel returns the channel of the message reacted to. Telegram doesn't send
// the topic with a reaction, so in forums it returns false if the message isn't cached.
func (b *Btelegram) reactionChannel(reaction *messageReactionUpdated) (string, bool) {
	channel := strconv.FormatInt(reaction.Chat.ID, 10)

	cached, ok := b.snippets.Get(snippetKey(reaction.Chat.ID, reaction.MessageID))
	if !ok {
		return channel, !reaction.Chat.IsForum
	}
	if topicID := cached.(rememberedMessage).topicID; topicID != 0 { //nolint:forcetypeassert
		channel += "/" + strconv.Itoa(topicID)
	}
	return channel, true
}

// addedReactions returns the reactions in newReactions which aren't in oldReactions
func addedReactions(oldReactions, newReactions []reactionType) []reactionType {
	seen := make(map[reactionType]bool, len(oldReactions))
	for _, r := range oldReactions {
		seen[r] = true
	}

	var added []reactionType
	for _, r := range newReactions {
		if !seen[r] {
			added = append(added, r)
		}
	}
	return added
}

// reactionEmojis returns the reactions which can be expressed as a standard emoji
func reactionEmojis(reactions []reactionType) []string {
	var emojis []string
	for _, r := range reactions {
		switch r.Type {
		case "emoji":
			emojis = append(emojis, r.Emoji)
		case "paid":
			emojis = append(emojis, paidReactionEmoji)
		}
	}
	return emojis
}

func reactionLabels(reactions []reactionType) string {
	labels := make([]string, 0, len(reactions))
	for _, r := range reactions {
		switch r.Type {
		case "custom_emoji":
			labels = append(labels, "a custom emoji")
		case "paid":
			labels = append(labels, paidReactionEmoji)
		default:
			labels = append(labels, r.Emoji)
		}
	}
	return strings.Join(labels, " ")
}

func snippetKey(chatid int64, messageID int) string {
	return fmt.Sprintf("%d %d", chatid, messageID)
}

// rememberMessage caches the text and topic of a message so reactions on it can be relayed
func (b *Btelegram) rememberMessage(message *tgbotapi.Message) {
	if message == nil || message.Chat == nil {
		return
	}

	text := message.Text
	if text == "" {
		text = message.Caption
	}
	remembered := rememberedMessage{text: text}
	if message.IsTopicMessage {
		remembered.topicID = message.MessageThreadID
	}
	b.snippets.Add(snippetKey(message.Chat.ID, message.MessageID), remembered)
}

// snippet returns the shortened text of a cached message, or "" if it may not or can't be quoted
func (b *Btelegram) snippet(chatid int64, messageID int) string {
	if b.GetBool("QuoteDisable") {
		return ""
	}

	cached, ok := b.snippets.Get(snippetKey(chatid, messageID))
	if !ok {
		return ""
	}

	limit := b.GetInt("QuoteLengthLimit")
	if limit <= 0 {
		limit = defaultSnippetLength
	}
	return trimSnippet(cached.(rememberedMessage).text, limit) //nolint:forcetypeassert
}

// trimSnippet collapses whitespace and cuts text to at most limit runes
func trimSnippet(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit]) + "..."
	}
	return text
}
