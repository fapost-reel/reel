package process

import "slices"

// Conversation is what the agent of a conversation about a project is told. As with Dialog, a
// project cannot replace it: it says what the agent may do.
func Conversation() []byte { return slices.Clone(defaultText("conversation.md")) }
