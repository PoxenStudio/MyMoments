package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

// FinanceNotificationAllowed 判断用户是否开启了某类记账通知（缺省开启）。
func (s *Store) FinanceNotificationAllowed(ctx context.Context, userID int64, category string) (bool, error) {
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT notification_prefs FROM user_preferences WHERE user_id = ?`, userID).Scan(&raw)
	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return true, nil
	}
	var prefs map[string]any
	if err := json.Unmarshal([]byte(raw.String), &prefs); err != nil {
		return true, nil
	}
	fin, ok := prefs["finance"].(map[string]any)
	if !ok {
		return true, nil
	}
	v, ok := fin[category]
	if !ok {
		return true, nil
	}
	if b, ok := v.(bool); ok {
		return b, nil
	}
	return true, nil
}

// FinanceNotification 是财务通知的写入参数。
type FinanceNotification struct {
	UserID         int64
	SourceType     string
	SourceID       int64
	Summary        string
	ActorID        *int64
	OccurrenceDate *string
	IdempotencyKey string
	Category       string
}

// InsertFinanceNotification 按收件人偏好与幂等键写入通知，返回是否实际写入。
func (s *Store) InsertFinanceNotification(ctx context.Context, n FinanceNotification) (bool, error) {
	if n.Category != "" {
		allowed, err := s.FinanceNotificationAllowed(ctx, n.UserID, n.Category)
		if err != nil {
			return false, err
		}
		if !allowed {
			return false, nil
		}
	}
	return insertFinanceNotificationDB(ctx, s.DB, n)
}

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertFinanceNotificationDB(ctx context.Context, db execContexter, n FinanceNotification) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO inbox_notifications
		(user_id, source_type, source_id, summary, actor_id, occurrence_date, created_at, idempotency_key)
		VALUES (?, ?, ?, ?, ?, ?, strftime('%s','now'), ?) ON CONFLICT(idempotency_key) DO NOTHING`,
		n.UserID, n.SourceType, n.SourceID, n.Summary, nid(n.ActorID), ps2(n.OccurrenceDate), n.IdempotencyKey)
	if err != nil {
		return false, err
	}
	rows, _ := res.RowsAffected()
	return rows > 0, nil
}

func insertFinanceNotificationTx(ctx context.Context, tx *sql.Tx, n FinanceNotification) (bool, error) {
	return insertFinanceNotificationDB(ctx, tx, n)
}

// ActiveUserIDs 返回全部启用成员的 ID。
func (s *Store) ActiveUserIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM users WHERE status = 'active' ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
