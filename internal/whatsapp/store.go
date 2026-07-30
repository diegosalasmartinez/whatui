package whatsapp

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// MessageLimit is the maximum number of messages kept per chat in the DB and loaded by the UI.
const MessageLimit = 100

// store persists chats and messages to SQLite.
type store struct {
	db *sql.DB
}

func openStore(path string) (*store, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	s := &store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *store) migrate() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS chats (
			jid              TEXT PRIMARY KEY,
			name             TEXT NOT NULL DEFAULT '',
			last_message     TEXT NOT NULL DEFAULT '',
			last_message_at  INTEGER NOT NULL DEFAULT 0,
			unread_count     INTEGER NOT NULL DEFAULT 0
		);

		CREATE TABLE IF NOT EXISTS messages (
			id             TEXT,
			chat_jid       TEXT NOT NULL,
			sender         TEXT NOT NULL,
			sender_name    TEXT NOT NULL DEFAULT '',
			content        TEXT NOT NULL,
			timestamp      INTEGER NOT NULL,
			is_from_me     INTEGER NOT NULL,
			quoted_id      TEXT NOT NULL DEFAULT '',
			quoted_content TEXT NOT NULL DEFAULT '',
			quoted_sender  TEXT NOT NULL DEFAULT '',
			media_type     TEXT NOT NULL DEFAULT '',
			media_proto    BLOB,
			status         INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (id, chat_jid)
		);
		CREATE INDEX IF NOT EXISTS messages_chat_jid ON messages(chat_jid, timestamp);

		CREATE TABLE IF NOT EXISTS reactions (
			message_id TEXT NOT NULL,
			chat_jid   TEXT NOT NULL,
			sender     TEXT NOT NULL,
			emoji      TEXT NOT NULL,
			PRIMARY KEY (message_id, chat_jid, sender)
		);

		CREATE TABLE IF NOT EXISTS scheduled_messages (
			id         TEXT PRIMARY KEY,
			chat_jid   TEXT NOT NULL,
			text       TEXT NOT NULL,
			send_at    INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			attempts   INTEGER NOT NULL DEFAULT 0
		);
		CREATE INDEX IF NOT EXISTS scheduled_send_at ON scheduled_messages(send_at);
	`)
	if err != nil {
		return err
	}
	// Migrate: add columns for older schemas.
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN sender_name    TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN quoted_content TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN quoted_sender  TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN media_type     TEXT NOT NULL DEFAULT ''`)
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN media_proto    BLOB`)
	_, _ = s.db.Exec(`ALTER TABLE messages ADD COLUMN status         INTEGER NOT NULL DEFAULT 0`)

	// Remove story-only chats: no last message and no stored messages means the
	// conversation only had story views/reactions with no displayable text.
	_, _ = s.db.Exec(`
		DELETE FROM chats
		WHERE last_message = ''
		AND jid NOT IN (SELECT DISTINCT chat_jid FROM messages)`)

	// Backfill sender_name for DM messages saved with a bare phone number.
	// For a 1-on-1 chat the only incoming sender is the contact, so the chat name is correct.
	_, _ = s.db.Exec(`
		UPDATE messages
		SET sender_name = (SELECT name FROM chats WHERE jid = messages.chat_jid)
		WHERE is_from_me = 0
		  AND chat_jid NOT LIKE '%@g.us'
		  AND sender_name GLOB '[0-9]*'
		  AND (SELECT name FROM chats WHERE jid = messages.chat_jid) != ''
		  AND (SELECT name FROM chats WHERE jid = messages.chat_jid) NOT GLOB '[0-9]*'`)

	return nil
}

func (s *store) close() { s.db.Close() }

// skipJID returns true for JIDs that should never be stored or displayed:
// WhatsApp status broadcasts and newsletter channels (diffusion groups).
func skipJID(jid string) bool {
	return jid == "status@broadcast" || strings.HasSuffix(jid, "@newsletter")
}

// SaveChat upserts a chat record without requiring a message.
func (s *store) SaveChat(ctx context.Context, chat Chat) error {
	if skipJID(chat.JID) {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chats (jid, name, last_message, last_message_at, unread_count)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			name         = CASE WHEN excluded.name != '' THEN excluded.name ELSE chats.name END,
			unread_count = excluded.unread_count`,
		chat.JID, chat.Name, chat.LastMessage, chat.LastMessageAt.Unix(), chat.UnreadCount,
	)
	return err
}

// SaveMessage inserts or ignores a message, then upserts the parent chat.
func (s *store) SaveMessage(ctx context.Context, msg Message, chatName string) error {
	if skipJID(msg.ChatJID) {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO messages (id, chat_jid, sender, sender_name, content, timestamp, is_from_me, quoted_id, quoted_content, quoted_sender, media_type, media_proto, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ChatJID, msg.Sender, msg.SenderName, msg.Content,
		msg.Timestamp.Unix(), boolToInt(msg.IsFromMe), msg.QuotedID,
		msg.QuotedContent, msg.QuotedSender, msg.MediaType, msg.MediaProto, msg.Status,
	)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO chats (jid, name, last_message, last_message_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			name            = CASE WHEN excluded.name != '' THEN excluded.name ELSE chats.name END,
			last_message    = excluded.last_message,
			last_message_at = excluded.last_message_at
		WHERE excluded.last_message_at >= chats.last_message_at`,
		msg.ChatJID, chatName, msg.Content, msg.Timestamp.Unix(),
	)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `
		DELETE FROM messages
		WHERE chat_jid = ? AND id NOT IN (
			SELECT id FROM messages WHERE chat_jid = ? ORDER BY timestamp DESC LIMIT ?
		)`, msg.ChatJID, msg.ChatJID, MessageLimit)
	if err != nil {
		return err
	}

	// Clean up reactions for messages that were just pruned.
	_, err = tx.ExecContext(ctx, `
		DELETE FROM reactions
		WHERE chat_jid = ? AND message_id NOT IN (SELECT id FROM messages WHERE chat_jid = ?)`,
		msg.ChatJID, msg.ChatJID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

// SaveReaction upserts a reaction. An empty emoji deletes the reaction (removal).
func (s *store) SaveReaction(ctx context.Context, messageID, chatJID, sender, emoji string) error {
	if emoji == "" {
		_, err := s.db.ExecContext(ctx,
			`DELETE FROM reactions WHERE message_id = ? AND chat_jid = ? AND sender = ?`,
			messageID, chatJID, sender)
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO reactions (message_id, chat_jid, sender, emoji) VALUES (?, ?, ?, ?)`,
		messageID, chatJID, sender, emoji)
	return err
}

// LoadReactionsForChat returns aggregated emoji counts for all messages in a chat.
// Result: map[messageID]map[emoji]count
func (s *store) LoadReactionsForChat(ctx context.Context, chatJID string) (map[string]map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT message_id, emoji, COUNT(*) FROM reactions WHERE chat_jid = ? GROUP BY message_id, emoji`,
		chatJID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]map[string]int{}
	for rows.Next() {
		var msgID, emoji string
		var cnt int
		if err := rows.Scan(&msgID, &emoji, &cnt); err != nil {
			return nil, err
		}
		if result[msgID] == nil {
			result[msgID] = map[string]int{}
		}
		result[msgID][emoji] = cnt
	}
	return result, rows.Err()
}

// GroupSenderJIDs returns distinct sender JIDs in group chats whose stored
// sender_name is still a bare number — i.e. was never resolved to a contact.
func (s *store) GroupSenderJIDs(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT sender FROM messages
		WHERE chat_jid LIKE '%@g.us' AND is_from_me = 0
		  AND sender_name GLOB '[0-9]*'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var senders []string
	for rows.Next() {
		var sender string
		if err := rows.Scan(&sender); err != nil {
			return nil, err
		}
		senders = append(senders, sender)
	}
	return senders, rows.Err()
}

// UpdateSenderName sets the display name for every stored message from a sender.
func (s *store) UpdateSenderName(ctx context.Context, sender, name string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE messages SET sender_name = ? WHERE sender = ? AND sender_name != ?`,
		name, sender, name)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// LoadChats returns all chats sorted by most recent first.
func (s *store) LoadChats(ctx context.Context) ([]Chat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT jid, name, last_message, last_message_at, unread_count
		FROM chats
		ORDER BY last_message_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []Chat
	for rows.Next() {
		var c Chat
		var ts int64
		if err := rows.Scan(&c.JID, &c.Name, &c.LastMessage, &ts, &c.UnreadCount); err != nil {
			return nil, err
		}
		c.LastMessageAt = time.Unix(ts, 0)
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

// LoadMessages returns messages for a chat ordered oldest-first.
func (s *store) LoadMessages(ctx context.Context, chatJID string, limit int) ([]Message, error) {
	// Fetch the NEWEST `limit` rows (DESC), then re-sort ASC so the pane
	// renders oldest-at-top. The LEFT JOIN fills quoted_content/quoted_sender
	// from the sibling row for messages that were stored before those columns
	// existed (quoted_id set but quoted_content empty).
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.chat_jid, m.sender, m.sender_name, m.content, m.timestamp, m.is_from_me, m.quoted_id,
		       CASE WHEN m.quoted_content != '' THEN m.quoted_content ELSE COALESCE(q.content, '') END,
		       COALESCE(NULLIF(q.sender_name, ''), NULLIF(m.quoted_sender, ''), ''),
		       m.media_type, m.status
		FROM (
			SELECT id, chat_jid, sender, sender_name, content, timestamp, is_from_me,
			       quoted_id, quoted_content, quoted_sender, media_type, status
			FROM messages
			WHERE chat_jid = ?
			ORDER BY timestamp DESC
			LIMIT ?
		) m
		LEFT JOIN messages q ON q.id = m.quoted_id AND q.chat_jid = m.chat_jid
		ORDER BY m.timestamp ASC`, chatJID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var msgs []Message
	for rows.Next() {
		var m Message
		var ts int64
		var fromMe int
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.Sender, &m.SenderName, &m.Content, &ts, &fromMe,
			&m.QuotedID, &m.QuotedContent, &m.QuotedSender, &m.MediaType, &m.Status); err != nil {
			return nil, err
		}
		m.Timestamp = time.Unix(ts, 0)
		m.IsFromMe = fromMe == 1
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

// UpdateMessageStatus advances the delivery status (delivered/read) of the
// user's own sent messages named by ids, never downgrading. Incoming messages
// are left untouched — only outgoing messages carry a status the UI shows.
func (s *store) UpdateMessageStatus(ctx context.Context, chatJID string, ids []string, status int) error {
	if len(ids) == 0 {
		return nil
	}
	args := make([]any, 0, len(ids)+3)
	args = append(args, status, chatJID, status)
	placeholders := make([]string, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	q := `UPDATE messages SET status = ?
		WHERE chat_jid = ? AND is_from_me = 1 AND status < ?
		  AND id IN (` + strings.Join(placeholders, ",") + `)`
	_, err := s.db.ExecContext(ctx, q, args...)
	return err
}

// RecentSentTexts returns the text of the user's most recent outgoing messages
// across all chats, newest first, skipping empties and media placeholders. Used
// to learn the user's writing style.
func (s *store) RecentSentTexts(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT content FROM messages
		WHERE is_from_me = 1 AND content != '' AND media_type = ''
		ORDER BY timestamp DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var texts []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		texts = append(texts, c)
	}
	return texts, rows.Err()
}

// TopSentContacts returns the display names of the direct chats the user sends
// to most, ranked by the count of their own outgoing messages. Used to
// auto-watch reply reminders for the people the user actually talks to. Group
// chats are excluded — a reminder is about a person waiting on a reply — as are
// names carrying a long digit run (an unresolved phone number or LID), which are
// noise, not real contact names.
func (s *store) TopSentContacts(ctx context.Context, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.name, COUNT(*) AS sent
		FROM messages m
		JOIN chats c ON c.jid = m.chat_jid
		WHERE m.is_from_me = 1
		  AND c.name != ''
		  AND m.chat_jid NOT LIKE '%@g.us'
		  AND c.name NOT GLOB '*[0-9][0-9][0-9][0-9][0-9][0-9][0-9]*'
		GROUP BY m.chat_jid
		ORDER BY sent DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var name string
		var sent int
		if err := rows.Scan(&name, &sent); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// QuotedInfo returns the fields needed to quote a message in a reply: the
// sender JID (for ContextInfo.Participant), its display name, text content, and
// any stored media proto (used as the quoted message body when present).
func (s *store) QuotedInfo(ctx context.Context, chatJID, id string) (senderJID, senderName, content string, mediaProto []byte, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT sender, sender_name, content, media_proto FROM messages WHERE id = ? AND chat_jid = ?`,
		id, chatJID).Scan(&senderJID, &senderName, &content, &mediaProto)
	return
}

// MediaForMessage returns the stored media type and marshaled proto for a
// message, used to download the original media on demand.
func (s *store) MediaForMessage(ctx context.Context, chatJID, id string) (string, []byte, error) {
	var mediaType string
	var mediaProto []byte
	err := s.db.QueryRowContext(ctx,
		`SELECT media_type, media_proto FROM messages WHERE id = ? AND chat_jid = ?`,
		id, chatJID).Scan(&mediaType, &mediaProto)
	return mediaType, mediaProto, err
}

// MergeChatJID moves all messages from fromJID into toJID and deletes the
// fromJID chat. Used by CleanupLIDChats to consolidate LID-keyed duplicates.
func (s *store) MergeChatJID(ctx context.Context, fromJID, toJID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Copy messages that don't already exist under the target JID.
	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO messages (id, chat_jid, sender, sender_name, content, timestamp, is_from_me, quoted_id, quoted_content, quoted_sender)
		SELECT id, ?, sender, sender_name, content, timestamp, is_from_me, quoted_id, quoted_content, quoted_sender
		FROM messages WHERE chat_jid = ?`, toJID, fromJID)
	if err != nil {
		return err
	}

	// Ensure the target chat row exists (upsert from source if missing).
	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO chats (jid, name, last_message, last_message_at, unread_count)
		SELECT ?, name, last_message, last_message_at, unread_count FROM chats WHERE jid = ?`,
		toJID, fromJID)
	if err != nil {
		return err
	}

	// Delete source messages and chat.
	if _, err = tx.ExecContext(ctx, `DELETE FROM messages WHERE chat_jid = ?`, fromJID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM chats WHERE jid = ?`, fromJID); err != nil {
		return err
	}

	return tx.Commit()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
