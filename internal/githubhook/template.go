package githubhook

import (
	"fmt"

	"service/internal/transport"
)

// Render returns the message for a route template.
// "" and "card" are the GitHub card from Message. image selects that card's picture.
// Any other name is an error that quotes that name only.
func Render(template string, image bool, event string, body []byte) (transport.Message, error) {
	switch template {
	case "", "card":
		return Message(event, body, image), nil
	default:
		return transport.Message{}, fmt.Errorf("unknown template %q", template)
	}
}
