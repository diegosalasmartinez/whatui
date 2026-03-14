package whatsapp

import (
	"context"
	"fmt"
	"sync"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// Client wraps whatsmeow and exposes a clean API to the rest of the app.
type Client struct {
	wac       *whatsmeow.Client
	eventsCh  chan Event
	store     *store
	nameCache sync.Map // types.JID.String() → string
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

	st, err := openStore("whatui-data.db")
	if err != nil {
		return nil, fmt.Errorf("open data store: %w", err)
	}

	wac := whatsmeow.NewClient(deviceStore, waLog.Noop)
	c := &Client{
		wac:      wac,
		eventsCh: make(chan Event, 64),
		store:    st,
	}
	c.wac.AddEventHandler(c.handleEvent)
	return c, nil
}

// LoadChats loads persisted chats from the local store and fires ChatsLoadedEvent.
func (c *Client) LoadChats(ctx context.Context) {
	chats, err := c.store.LoadChats(ctx)
	if err != nil || len(chats) == 0 {
		return
	}
	select {
	case c.eventsCh <- ChatsLoadedEvent{Chats: chats}:
	default:
	}
}

// LoadMessages loads persisted messages for a chat from the local store.
func (c *Client) LoadMessages(ctx context.Context, chatJID string) ([]Message, error) {
	return c.store.LoadMessages(ctx, chatJID, 200)
}

func (c *Client) Connect() error {
	return connectWithQR(c.wac)
}

func (c *Client) Disconnect() {
	c.wac.Disconnect()
	c.store.close()
}

// Events returns the channel that receives all incoming WhatsApp events.
func (c *Client) Events() <-chan Event {
	return c.eventsCh
}

// WAC exposes the underlying whatsmeow client for operations that need it directly.
func (c *Client) WAC() *whatsmeow.Client {
	return c.wac
}

// nameForJID returns the best display name for any JID, with caching.
// For DMs it checks the contact store. For groups it fetches the group subject.
// pushName is optional — pass the value from the message event for DMs, "" otherwise.
func (c *Client) nameForJID(jid types.JID, pushName string) string {
	if v, ok := c.nameCache.Load(jid.String()); ok {
		return v.(string)
	}

	var name string
	if jid.Server == types.GroupServer {
		info, err := c.wac.GetGroupInfo(context.Background(), jid)
		if err == nil {
			name = info.Name
		}
	} else {
		info, err := c.wac.Store.Contacts.GetContact(context.Background(), jid)
		if err == nil {
			for _, s := range []string{info.FullName, info.PushName, info.BusinessName} {
				if s != "" {
					name = s
					break
				}
			}
		}
		if name == "" {
			name = pushName
		}
	}
	if name == "" {
		name = jid.User
	}

	c.nameCache.Store(jid.String(), name)
	return name
}
