// Package transport is the outbound notification sender.
package transport

import "context"

// Message is one rendered notification.
// HTML is the rich document.
// AvatarURL is empty when the img is absent or is the placeholder.
// Placeholder is true when the img is the embedded PNG.
type Message struct {
	HTML        string
	AvatarURL   string
	Placeholder bool
}

// Sender delivers one message to one destination.
// A second transport is a new type plus a schema value.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}
