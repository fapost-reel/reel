package notices

import "context"

// Outcome is what is known of a message that was to be carried.
type Outcome string

const (
	Sent Outcome = "sent"
	// Failed is a message that certainly did not go.
	Failed Outcome = "failed"
	// Unknown is one of which that cannot be told: it left the machine and no answer says what became
	// of it. It is never sent again.
	Unknown Outcome = "unknown"
)

// Ended is how a message ended, and why when it did not go: a sentence in the adapter's own words that
// may be kept and shown.
type Ended struct {
	Outcome Outcome
	Why     string
}

// Chat is one that wrote to the bot, with a name a person knows it by.
type Chat struct{ ID, Name string }

// Telegram speaks to the Bot API.
//
// Send sends one plain text once, with no retry, and takes at most 10 seconds. It answers Sent only for
// Telegram's own yes, Failed when the request never left or Telegram refused it, Unknown for all else.
// Chats lists the chats that wrote to the bot and marks nothing as read. Neither puts the token, or
// anything the HTTP client said, into an answer or an error. The token is the caller's to clear.
type Telegram interface {
	Send(ctx context.Context, token []byte, chat, text string) Ended
	Chats(ctx context.Context, token []byte) ([]Chat, error)
}

// Alert is one notification of the desktop. URL is the page of Reel a press opens, "" for none.
type Alert struct{ Title, Body, URL string }

// Desktop shows a notification of this machine.
//
// It answers Sent when the system took it, which does not say that it was seen, and Failed with what to
// do when it may not show one. What it is given reaches programs as arguments that cannot be read as
// options, and it opens no address but one of this machine.
type Desktop interface {
	Show(context.Context, Alert) Ended
}
