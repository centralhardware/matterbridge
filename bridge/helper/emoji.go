package helper

import (
	"strings"
	"sync"

	emoji "github.com/kyokomi/emoji/v2"
)

const variationSelector = "\ufe0f"

var (
	qualifiedEmojisOnce sync.Once
	// qualifiedEmojis maps emojis without U+FE0F to their fully qualified form
	qualifiedEmojis map[string]string
)

func stripVariationSelector(e string) string {
	return strings.ReplaceAll(e, variationSelector, "")
}

// QualifiedEmoji returns the fully qualified form of an emoji, adding the U+FE0F
// which some protocols leave out. Unknown emojis are returned unchanged.
func QualifiedEmoji(e string) string {
	qualifiedEmojisOnce.Do(func() {
		qualifiedEmojis = make(map[string]string)
		for _, known := range emoji.CodeMap() {
			known = strings.TrimSpace(known)
			key := stripVariationSelector(known)
			// the form with the most selectors is the fully qualified one
			if old := qualifiedEmojis[key]; len(known) > len(old) || (len(known) == len(old) && known < old) {
				qualifiedEmojis[key] = known
			}
		}
	})

	if qualified, ok := qualifiedEmojis[stripVariationSelector(e)]; ok {
		return qualified
	}
	return e
}
