package whatsapp

import (
	"context"
	"time"
)

// ScheduledMessage is a message queued to be sent at a future time. It is
// persisted so pending sends survive a daemon restart.
type ScheduledMessage struct {
	ID       string
	ChatJID  string
	ChatName string
	Text     string
	SendAt   time.Time
	Attempts int
}

// SaveScheduled persists a message to be sent at sm.SendAt.
func (c *Client) SaveScheduled(ctx context.Context, sm ScheduledMessage) error {
	return c.store.saveScheduled(ctx, sm)
}

// ListScheduled returns all pending scheduled messages, soonest first.
func (c *Client) ListScheduled(ctx context.Context) ([]ScheduledMessage, error) {
	return c.store.listScheduled(ctx, time.Time{})
}

// DueScheduled returns scheduled messages whose send time has passed.
func (c *Client) DueScheduled(ctx context.Context, now time.Time) ([]ScheduledMessage, error) {
	return c.store.listScheduled(ctx, now)
}

// DeleteScheduled removes a scheduled message (after it is sent or cancelled).
func (c *Client) DeleteScheduled(ctx context.Context, id string) error {
	return c.store.deleteScheduled(ctx, id)
}

// IncrementScheduledAttempt records a failed send so the scheduler can give up
// after too many tries.
func (c *Client) IncrementScheduledAttempt(ctx context.Context, id string) error {
	return c.store.incrementScheduledAttempt(ctx, id)
}

func (s *store) saveScheduled(ctx context.Context, sm ScheduledMessage) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO scheduled_messages (id, chat_jid, text, send_at, created_at, attempts)
		VALUES (?, ?, ?, ?, ?, 0)`,
		sm.ID, sm.ChatJID, sm.Text, sm.SendAt.Unix(), time.Now().Unix())
	return err
}

// listScheduled returns pending messages ordered by send time. When due is
// non-zero only messages at or before that time are returned.
func (s *store) listScheduled(ctx context.Context, due time.Time) ([]ScheduledMessage, error) {
	query := `
		SELECT s.id, s.chat_jid, COALESCE(c.name, ''), s.text, s.send_at, s.attempts
		FROM scheduled_messages s
		LEFT JOIN chats c ON c.jid = s.chat_jid`
	args := []any{}
	if !due.IsZero() {
		query += ` WHERE s.send_at <= ?`
		args = append(args, due.Unix())
	}
	query += ` ORDER BY s.send_at ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScheduledMessage
	for rows.Next() {
		var sm ScheduledMessage
		var sendAt int64
		if err := rows.Scan(&sm.ID, &sm.ChatJID, &sm.ChatName, &sm.Text, &sendAt, &sm.Attempts); err != nil {
			return nil, err
		}
		sm.SendAt = time.Unix(sendAt, 0)
		out = append(out, sm)
	}
	return out, rows.Err()
}

func (s *store) deleteScheduled(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM scheduled_messages WHERE id = ?`, id)
	return err
}

func (s *store) incrementScheduledAttempt(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE scheduled_messages SET attempts = attempts + 1 WHERE id = ?`, id)
	return err
}
