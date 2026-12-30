package helper

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/42wim/matterbridge/bridge/config"
	lru "github.com/hashicorp/golang-lru"
)

const reactionCacheSize = 5000

// ReactionTracker holds the reactions relayed to the messages of one bridge.
// A bridge is a single account, so it shows the union of the reactions of all users.
// The state is bounded and lost on restart.
type ReactionTracker struct {
	// held while sending, so an older update can't overtake a newer one
	mutex   sync.Mutex
	targets *lru.Cache
}

// reactionTarget holds the reactions relayed to one message
type reactionTarget struct {
	reactors map[string]reactorState
	// union is the union which was last sent by Replace, valid if isSent
	union  string
	isSent bool
	// added maps the emojis added by Sync to the ids needed to remove them
	added map[string]string
}

type reactorState struct {
	emojis    []string
	timestamp time.Time
}

// NewReactionTracker returns an empty ReactionTracker.
func NewReactionTracker() *ReactionTracker {
	// lru.New only fails on a non-positive size
	targets, _ := lru.New(reactionCacheSize)
	return &ReactionTracker{targets: targets}
}

// update stores the reactions of one user. It returns ok=false if a newer update
// of the same user is already stored, else the previous reactions of the user.
func (t *ReactionTracker) update(key string, msg *config.Message, emojis []string) (target *reactionTarget, previous []string, ok bool) {
	if v, found := t.targets.Get(key); found {
		target = v.(*reactionTarget) //nolint:forcetypeassert
	} else {
		target = &reactionTarget{reactors: make(map[string]reactorState), added: make(map[string]string)}
		t.targets.Add(key, target)
	}

	// The gateway sends concurrently, so updates can arrive out of order.
	// Removals are kept too, to recognize older updates.
	reactor := msg.Account + " " + msg.UserID
	old, found := target.reactors[reactor]
	if found && msg.Timestamp.Before(old.timestamp) {
		return target, nil, false
	}
	target.reactors[reactor] = reactorState{emojis: emojis, timestamp: msg.Timestamp}

	return target, old.emojis, true
}

// unionEmojis returns the distinct emojis of all reactors in a stable order
func (t *reactionTarget) unionEmojis() []string {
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

// Replace is for protocols where one call sets all reactions of the bridge on a message.
// It stores the reactions of the user of msg and calls send with the union of all
// users, unless that union was already sent.
func (t *ReactionTracker) Replace(key string, msg *config.Message, emojis []string, send func(union []string) error) error {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	target, _, ok := t.update(key, msg, emojis)
	if !ok {
		return nil
	}

	union := target.unionEmojis()
	joined := strings.Join(union, " ")
	// An unknown target is always sent: after a restart there may be reactions to remove.
	if target.isSent && target.union == joined {
		return nil
	}

	if err := send(union); err != nil {
		return err
	}
	target.union, target.isSent = joined, true

	return nil
}

// Sync is for protocols where reactions are added and removed one by one. It stores
// the reactions of the user of msg and calls add and remove for the differences
// between the union of all users and what was successfully sent before. add returns
// the id which remove later needs. Failed calls are tried again on the next update.
//
// shown is false if the user added emojis and none of them could be sent.
func (t *ReactionTracker) Sync(
	key string,
	msg *config.Message,
	emojis []string,
	add func(emoji string) (string, error),
	remove func(emoji, id string) error,
) (shown bool, errs []error) {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	target, previous, ok := t.update(key, msg, emojis)
	if !ok {
		return true, nil
	}

	union := target.unionEmojis()
	wanted := make(map[string]bool, len(union))
	for _, e := range union {
		wanted[e] = true
	}

	// remove first, as the number of reactions can be limited
	var obsolete []string
	for e := range target.added {
		if !wanted[e] {
			obsolete = append(obsolete, e)
		}
	}
	sort.Strings(obsolete)
	for _, e := range obsolete {
		if err := remove(e, target.added[e]); err != nil {
			errs = append(errs, err)
			continue
		}
		delete(target.added, e)
	}

	for _, e := range union {
		if _, done := target.added[e]; done {
			continue
		}
		id, err := add(e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		target.added[e] = id
	}

	had := make(map[string]bool, len(previous))
	for _, e := range previous {
		had[e] = true
	}
	shown = true
	for _, e := range emojis {
		if had[e] {
			continue
		}
		if _, done := target.added[e]; done {
			return true, errs
		}
		shown = false
	}

	return shown, errs
}

// NativeReaction calls send if msg is a reaction on a known message.
// send returns false if the reaction couldn't be shown. NativeReaction returns
// false if the text of msg has to be sent instead, see ReactionFallback.
func NativeReaction(msg *config.Message, send func(info config.ReactionInfo) bool) bool {
	if len(msg.Extra[config.EventReaction]) == 0 || !msg.ParentValid() {
		return false
	}
	info, ok := msg.Extra[config.EventReaction][0].(config.ReactionInfo)
	if !ok {
		return false
	}
	// send is also called for TextOnly, as there may be reactions to remove
	return send(info) && !info.TextOnly
}

// ReactionFallback turns a reaction into the action message which bridges without
// reaction support get. It returns false if there's nothing to tell.
func ReactionFallback(msg *config.Message, preserveThreading bool) bool {
	if msg.Text == "" {
		return false
	}
	msg.Event = config.EventUserAction
	msg.Extra = make(map[string][]interface{})
	// the gateway resolves the parent of reactions even if threading is off
	if !preserveThreading {
		msg.ParentID = ""
	}
	return true
}
