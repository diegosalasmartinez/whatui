package whatsapp

import (
	"context"
	"fmt"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// Client wraps whatsmeow and exposes a clean API to the rest of the app.
type Client struct {
	wac      *whatsmeow.Client
	eventsCh chan Event
}

func NewClient() (*Client, error) {
	container, err := sqlstore.New(context.Background(), "sqlite3", "file:whatui.db?_foreign_keys=on", waLog.Noop)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(context.Background())
	if err != nil {
		return nil, fmt.Errorf("get device: %w", err)
	}

	wac := whatsmeow.NewClient(deviceStore, waLog.Noop)
	c := &Client{
		wac:      wac,
		eventsCh: make(chan Event, 64),
	}
	c.wac.AddEventHandler(c.handleEvent)
	return c, nil
}

func (c *Client) Connect() error {
	return connectWithQR(c.wac)
}

func (c *Client) Disconnect() {
	c.wac.Disconnect()
}

// Events returns the channel that receives all incoming WhatsApp events.
func (c *Client) Events() <-chan Event {
	return c.eventsCh
}

// WAC exposes the underlying whatsmeow client for operations that need it directly.
func (c *Client) WAC() *whatsmeow.Client {
	return c.wac
}
