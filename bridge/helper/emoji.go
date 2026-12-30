package helper

import (
	"errors"
	"sort"
	"strings"
	"sync"

	emoji "github.com/kyokomi/emoji/v2"
)

const variationSelector = "\ufe0f"

type emojiForms struct {
	qualified  string
	shortcodes []string
}

var (
	emojiIndexOnce sync.Once
	emojiIndex     map[string]emojiForms
)

// StripVariationSelector removes U+FE0F, to compare different forms of an emoji.
func StripVariationSelector(e string) string {
	return strings.ReplaceAll(e, variationSelector, "")
}

func buildEmojiIndex() {
	// stripped emoji -> code -> emoji
	codes := make(map[string]map[string]string)
	for code, e := range emoji.CodeMap() {
		e = strings.TrimSpace(e)
		key := StripVariationSelector(e)
		if codes[key] == nil {
			codes[key] = make(map[string]string)
		}
		codes[key][strings.Trim(code, ":")] = e
	}

	emojiIndex = make(map[string]emojiForms, len(codes))
	for key, names := range codes {
		var forms emojiForms
		for name, e := range names {
			// the form with the most selectors is the fully qualified one
			if len(e) > len(forms.qualified) || (len(e) == len(forms.qualified) && e < forms.qualified) {
				forms.qualified = e
			}
			forms.shortcodes = append(forms.shortcodes, name)
		}
		// names of the qualified form first
		sort.Slice(forms.shortcodes, func(i, j int) bool {
			a, b := forms.shortcodes[i], forms.shortcodes[j]
			if qa, qb := names[a] == forms.qualified, names[b] == forms.qualified; qa != qb {
				return qa
			}
			return a < b
		})
		emojiIndex[key] = forms
	}
}

func lookupEmoji(e string) (emojiForms, bool) {
	emojiIndexOnce.Do(buildEmojiIndex)
	forms, ok := emojiIndex[StripVariationSelector(e)]
	return forms, ok
}

// QualifiedEmoji returns the fully qualified form of an emoji, adding the U+FE0F
// which some protocols leave out. Unknown emojis are returned unchanged.
func QualifiedEmoji(e string) string {
	if forms, ok := lookupEmoji(e); ok {
		return forms.qualified
	}
	return e
}

// EmojiShortcodes returns the names of an emoji, without colons, in the order to try them.
func EmojiShortcodes(e string) []string {
	forms, _ := lookupEmoji(e)
	return forms.shortcodes
}

// AddByName calls add with each name until one succeeds, and returns that name,
// as servers know different names of an emoji.
func AddByName(names []string, add func(name string) error) (string, error) {
	err := errors.New("no name for this emoji")
	for _, name := range names {
		if err = add(name); err == nil {
			return name, nil
		}
	}
	return "", err
}
