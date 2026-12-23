package whatsapp

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/diegosalasmartinez/whatui/internal/paths"
	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// Client wraps whatsmeow and exposes a clean API to the rest of the app.
type Client struct {
	wac       *whatsmeow.Client
	eventsCh  chan Event
	store     *store
	nameCache sync.Map // types.JID.String() → string
	sentIDs   sync.Map // message ID → struct{}: IDs we sent, to suppress WhatsApp echo
}

func NewClient() (*Client, error) {
	container, err := sqlstore.New(context.Background(), "sqlite3", "file:"+paths.Data("whatui.db")+"?_foreign_keys=on", waLog.Noop)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	deviceStore, err := container.GetFirstDevice(context.Background())
	if err != nil {
		return nil, fmt.Errorf("get device: %w", err)
	}

	st, err := openStore(paths.Data("whatui-data.db"))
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

// LoadChatsSync returns persisted chats directly without firing an event.
func (c *Client) LoadChatsSync(ctx context.Context) ([]Chat, error) {
	return c.store.LoadChats(ctx)
}

// LoadMessages loads persisted messages for a chat from the local store.
func (c *Client) LoadMessages(ctx context.Context, chatJID string) ([]Message, error) {
	return c.store.LoadMessages(ctx, chatJID, MessageLimit)
}

// LoadReactionsForChat returns aggregated emoji counts for all messages in a chat.
func (c *Client) LoadReactionsForChat(ctx context.Context, chatJID string) (map[string]map[string]int, error) {
	return c.store.LoadReactionsForChat(ctx, chatJID)
}

// RecentSentTexts returns the user's most recent outgoing message texts, newest
// first, for learning their writing style.
func (c *Client) RecentSentTexts(ctx context.Context, limit int) ([]string, error) {
	return c.store.RecentSentTexts(ctx, limit)
}

// TopSentContacts returns the display names of the direct chats the user sends
// to most, for auto-watching reply reminders.
func (c *Client) TopSentContacts(ctx context.Context, limit int) ([]string, error) {
	return c.store.TopSentContacts(ctx, limit)
}

// SendPresenceAvailable broadcasts that the user is online. WhatsApp only
// forwards other users' presence once you've shared your own, so this is a
// prerequisite for receiving typing and online events.
func (c *Client) SendPresenceAvailable(ctx context.Context) error {
	return c.wac.SendPresence(ctx, types.PresenceAvailable)
}

// SubscribePresence asks to receive a contact's presence (online/last-seen and
// typing) updates.
func (c *Client) SubscribePresence(ctx context.Context, chatJID string) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	return c.wac.SubscribePresence(ctx, jid)
}

// SendTyping broadcasts the user's own composing/paused state in a chat.
func (c *Client) SendTyping(ctx context.Context, chatJID string, composing bool) error {
	jid, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	state := types.ChatPresencePaused
	if composing {
		state = types.ChatPresenceComposing
	}
	return c.wac.SendChatPresence(ctx, jid, state, types.ChatPresenceMediaText)
}

// MarkChatRead sends read receipts for the incoming messages in a chat, grouped
// by sender so group chats mark each participant's messages correctly.
func (c *Client) MarkChatRead(ctx context.Context, chatJID string) error {
	chat, err := types.ParseJID(chatJID)
	if err != nil {
		return err
	}
	msgs, err := c.store.LoadMessages(ctx, chatJID, MessageLimit)
	if err != nil {
		return err
	}
	bySender := map[string][]types.MessageID{}
	for _, m := range msgs {
		if m.IsFromMe {
			continue
		}
		bySender[m.Sender] = append(bySender[m.Sender], types.MessageID(m.ID))
	}
	for senderStr, ids := range bySender {
		sender, err := types.ParseJID(senderStr)
		if err != nil {
			continue
		}
		if err := c.wac.MarkRead(ctx, ids, time.Now(), chat, sender); err != nil {
			log.Printf("mark read %s: %v", chatJID, err)
		}
	}
	return nil
}

func (c *Client) IsPaired() bool {
	return c.wac.Store.ID != nil
}

func (c *Client) Connect() error {
	return c.connectWithQR()
}

func (c *Client) Disconnect() {
	c.wac.Disconnect()
	c.store.close()
}

// Events returns the channel that receives all incoming WhatsApp events.
func (c *Client) Events() <-chan Event {
	return c.eventsCh
}

// normalizeJID converts a LID (privacy-alias JID) to its canonical phone JID.
// WhatsApp assigns LIDs like 110187537018978@lid as aliases for contacts.
// Without normalization the same person appears as two separate chats — one
// from HistorySync (LID) and one from real-time messages (phone JID).
// Returns the original JID unchanged if no phone mapping is found.
func (c *Client) normalizeJID(ctx context.Context, jid types.JID) types.JID {
	if jid.Server == types.HiddenUserServer {
		if pn, err := c.wac.Store.LIDs.GetPNForLID(ctx, jid); err == nil && !pn.IsEmpty() {
			return pn
		}
	}
	return jid
}

// CleanupLIDChats merges any existing @lid chats in the DB into their
// canonical phone-JID counterparts. Called once at daemon startup to fix
// data that was saved before LID normalization was applied to HistorySync.
func (c *Client) CleanupLIDChats(ctx context.Context) {
	chats, err := c.store.LoadChats(ctx)
	if err != nil {
		log.Printf("cleanup LID chats: load: %v", err)
		return
	}
	for _, chat := range chats {
		jid, err := types.ParseJID(chat.JID)
		if err != nil || jid.Server != types.HiddenUserServer {
			continue
		}
		phoneJID := c.normalizeJID(ctx, jid)
		if phoneJID.String() == jid.String() {
			continue // couldn't resolve — leave as-is
		}
		log.Printf("cleanup: merging LID chat %s → %s (%s)", chat.JID, phoneJID.String(), chat.Name)
		if err := c.store.MergeChatJID(ctx, chat.JID, phoneJID.String()); err != nil {
			log.Printf("cleanup: merge %s: %v", chat.JID, err)
		}
	}
}

// BackfillGroupSenderNames re-resolves group sender names left as bare numbers
// by a history sync that ran before LID→phone→contact resolution existed. Runs
// once at startup, like CleanupLIDChats. Only overwrites a number with a real
// name (one containing a letter); senders that stay unresolved keep their number.
func (c *Client) BackfillGroupSenderNames(ctx context.Context) {
	senders, err := c.store.GroupSenderJIDs(ctx)
	if err != nil {
		log.Printf("backfill sender names: load: %v", err)
		return
	}
	updated := 0
	for _, sender := range senders {
		jid, err := types.ParseJID(sender)
		if err != nil {
			continue
		}
		name := c.nameForJID(jid, "")
		if strings.IndexFunc(name, unicode.IsLetter) < 0 {
			continue // still no real name — leave the number
		}
		n, err := c.store.UpdateSenderName(ctx, sender, name)
		if err != nil {
			log.Printf("backfill: update %s: %v", sender, err)
			continue
		}
		if n > 0 {
			updated++
			log.Printf("backfill: %s → %q (%d msgs)", sender, name, n)
		}
	}
	if updated > 0 {
		log.Printf("backfill: resolved %d group sender(s) to names", updated)
	}
}

// DownloadMediaToFile downloads the original media for a stored message,
// decrypts it, writes it to a short-lived file, and returns the path. The file
// is deleted a couple of minutes later — long enough for the viewer to load it,
// but the media is never kept permanently (re-opening re-downloads). The
// message's marshaled proto (kept at save time) carries the media keys and
// location needed to fetch it from WhatsApp's servers.
func (c *Client) DownloadMediaToFile(ctx context.Context, chatJID, msgID string) (string, error) {
	mediaType, rawProto, err := c.store.MediaForMessage(ctx, chatJID, msgID)
	if err != nil {
		return "", fmt.Errorf("load media: %w", err)
	}
	if len(rawProto) == 0 {
		return "", fmt.Errorf("no downloadable media stored for this message")
	}
	var m waE2E.Message
	if err := proto.Unmarshal(rawProto, &m); err != nil {
		return "", fmt.Errorf("decode media proto: %w", err)
	}

	var dl whatsmeow.DownloadableMessage
	var mime string
	switch mediaType {
	case "image":
		if img := m.GetImageMessage(); img != nil {
			dl, mime = img, img.GetMimetype()
		}
	case "video":
		if vid := m.GetVideoMessage(); vid != nil {
			dl, mime = vid, vid.GetMimetype()
		}
	}
	if dl == nil {
		return "", fmt.Errorf("unsupported or missing media (%q)", mediaType)
	}

	data, err := c.wac.Download(ctx, dl)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}

	dir := paths.Data("media")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, sanitizeFilename(msgID)+extForMedia(mime, mediaType))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", err
	}
	// The viewer loads the file into memory on open, so we don't keep it.
	time.AfterFunc(2*time.Minute, func() { _ = os.Remove(path) })
	return path, nil
}

// CleanupMedia removes any leftover downloaded media (e.g. from a previous run
// that exited before its files were deleted). Called once at daemon startup.
func (c *Client) CleanupMedia() {
	_ = os.RemoveAll(paths.Data("media"))
}

// sanitizeFilename keeps only characters safe for a filename, replacing the rest.
func sanitizeFilename(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, s)
}

// extForMedia picks a file extension from the MIME type, falling back by kind.
func extForMedia(mime, mediaType string) string {
	switch {
	case strings.Contains(mime, "png"):
		return ".png"
	case strings.Contains(mime, "webp"):
		return ".webp"
	case strings.Contains(mime, "gif"):
		return ".gif"
	case strings.Contains(mime, "mp4"):
		return ".mp4"
	case strings.Contains(mime, "jpeg"), strings.Contains(mime, "jpg"):
		return ".jpg"
	case mediaType == "video":
		return ".mp4"
	default:
		return ".jpg"
	}
}

// MarkSent records a message ID we sent so the incoming WhatsApp echo can be suppressed.
// The record auto-expires after 30 s — enough time for the echo to arrive.
func (c *Client) MarkSent(id string) {
	c.sentIDs.Store(id, struct{}{})
	go func() {
		time.Sleep(30 * time.Second)
		c.sentIDs.Delete(id)
	}()
}

func (c *Client) wasSentByUs(id string) bool {
	_, ok := c.sentIDs.Load(id)
	return ok
}

// enrichMessage resolves the quoted sender JID to a display name and replaces
// @phone mentions in the content with @name.
func (c *Client) enrichMessage(msg *Message, rawMsg *waE2E.Message) {
	if msg.QuotedSender != "" {
		if jid, err := types.ParseJID(msg.QuotedSender); err == nil {
			msg.QuotedSender = c.nameForJID(jid, "")
		}
	}
	for _, jidStr := range extractMentionedJIDs(rawMsg) {
		if jid, err := types.ParseJID(jidStr); err == nil {
			name := c.nameForJID(jid, "")
			msg.Content = strings.ReplaceAll(msg.Content, "@"+jid.User, "@"+name)
		}
	}
}

// SaveSentMessage persists a message we sent to the local store.
// Passes "" as the chat name so the existing chat name is preserved.
func (c *Client) SaveSentMessage(ctx context.Context, msg Message) error {
	return c.store.SaveMessage(ctx, msg, "")
}

// WAC exposes the underlying whatsmeow client for operations that need it directly.
func (c *Client) WAC() *whatsmeow.Client {
	return c.wac
}

// nameForJID returns the best display name for any JID, with caching.
// For DMs it checks the contact store. For groups it fetches the group subject.
// pushName is optional — pass the value from the message event for DMs, "" otherwise.
func (c *Client) nameForJID(jid types.JID, pushName string) string {
	// LIDs are privacy aliases; resolve to the phone JID first so the contact
	// store (keyed by phone number) can be consulted instead of falling back to
	// the opaque LID number.
	if jid.Server == types.HiddenUserServer {
		jid = c.normalizeJID(context.Background(), jid)
	}
	if v, ok := c.nameCache.Load(jid.String()); ok {
		if name, ok := v.(string); ok {
			return name
		}
	}

	var name string
	if jid.Server == types.GroupServer {
		info, err := c.wac.GetGroupInfo(context.Background(), jid)
		if err == nil {
			name = info.Name
		} else {
			log.Printf("nameForJID: GetGroupInfo(%s) failed: %v", jid, err)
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

	// Only cache real names — not the jid.User fallback. This lets a later call
	// retry the lookup (e.g. group name arrives after initial history sync).
	if name != jid.User {
		c.nameCache.Store(jid.String(), name)
	}
	return name
}
