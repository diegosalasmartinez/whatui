package whatsapp

import (
	"go.mau.fi/whatsmeow/types/events"
)

// Event is the sum type of everything the UI cares about.
type Event interface{ isEvent() }

// MessageEvent wraps an incoming message.
type MessageEvent struct {
	Message Message
}

func (MessageEvent) isEvent() {}

// handleEvent is registered with whatsmeow and pipes relevant events into
// the channel.  Keep this non-blocking — drop if the channel is full.
func (c *Client) handleEvent(raw interface{}) {
	switch v := raw.(type) {
	case *events.Message:
		msg := messageFromEvent(v)
		select {
		case c.eventsCh <- MessageEvent{Message: msg}:
		default:
		}
	}
}
