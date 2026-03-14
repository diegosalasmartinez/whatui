package whatsapp

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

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
			id          TEXT,
			chat_jid    TEXT NOT NULL,
			sender      TEXT NOT NULL,
			content     TEXT NOT NULL,
			timestamp   INTEGER NOT NULL,
			is_from_me  INTEGER NOT NULL,
			quoted_id   TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (id, chat_jid)
		);
		CREATE INDEX IF NOT EXISTS messages_chat_jid ON messages(chat_jid, timestamp);
	`)
	return err
}

func (s *store) close() { s.db.Close() }

// SaveMessage inserts or ignores a message, then upserts the parent chat.
func (s *store) SaveMessage(ctx context.Context, msg Message, chatName string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO messages (id, chat_jid, sender, content, timestamp, is_from_me, quoted_id)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ChatJID, msg.Sender, msg.Content,
		msg.Timestamp.Unix(), boolToInt(msg.IsFromMe), msg.QuotedID,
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

	return tx.Commit()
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
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, chat_jid, sender, content, timestamp, is_from_me, quoted_id
		FROM messages
		WHERE chat_jid = ?
		ORDER BY timestamp ASC
		LIMIT ?`, chatJID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var msgs []Message
	for rows.Next() {
		var m Message
		var ts int64
		var fromMe int
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.Sender, &m.Content, &ts, &fromMe, &m.QuotedID); err != nil {
			return nil, err
		}
		m.Timestamp = time.Unix(ts, 0)
		m.IsFromMe = fromMe == 1
		msgs = append(msgs, m)
	}
	return msgs, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
