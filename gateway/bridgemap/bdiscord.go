// +build !nodiscord

package bridgemap

import (
	bdiscord "github.com/42wim/matterbridge/bridge/discord"
)

func init() {
	FullMap["discord"] = bdiscord.New
	ReactionSupport["discord"] = struct{}{}
	UserTypingSupport["discord"] = struct{}{}
}
