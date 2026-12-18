package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mymoments/internal/model"
)

// AuditEntry 是业务事务内联写入的审计条目。
type AuditEntry struct {
	ActorID    *int64
	Action     string
	TargetType string
	TargetID   *int64
	Summary    string
	Metadata   any
	RequestID  string
}

func writeAuditEntry(ctx context.Context, tx *sql.Tx, a *AuditEntry) error {
	if a == nil {
		return nil
	}
	return WriteAuditTx(ctx, tx, a.ActorID, a.Action, a.TargetType, a.TargetID, a.Summary, a.Metadata, a.RequestID)
}

// WriteAuditTx 在业务事务内写入审计日志。
func WriteAuditTx(ctx context.Context, tx *sql.Tx, actorID *int64, action, targetType string, targetID *int64, summary string, metadata any, requestID string) error {
	now := time.Now().Unix()
	var meta any
	if metadata != nil {
		b, err := json.Marshal(metadata)
		if err != nil {
			return fmt.Errorf("marshal audit metadata: %w", err)
		}
		meta = string(b)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_logs
		(actor_user_id, action, target_type, target_id, summary, metadata, request_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		nid(actorID), action, targetType, nid(targetID), summary, meta, ps2(&requestID), now)
	if err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

// WriteAudit 独立写入审计日志。
func (s *Store) WriteAudit(ctx context.Context, actorID *int64, action, targetType string, targetID *int64, summary string, metadata any, requestID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		return WriteAuditTx(ctx, tx, actorID, action, targetType, targetID, summary, metadata, requestID)
	})
}

// AuditFilter 定义审计日志查询条件。
type AuditFilter struct {
	Action     string
	TargetType string
	TargetID   int64
	ActorID    int64
	From       string
	To         string
	Limit      int
	Offset     int
}

// ListAuditLogs 返回审计日志，仅管理员入口使用。
func (s *Store) ListAuditLogs(ctx context.Context, f AuditFilter) ([]model.AuditLog, int, error) {
	where := []string{"1=1"}
	args := []any{}
	if f.Action != "" {
		where = append(where, "a.action = ?")
		args = append(args, f.Action)
	}
	if f.TargetType != "" {
		where = append(where, "a.target_type = ?")
		args = append(args, f.TargetType)
	}
	if f.TargetID > 0 {
		where = append(where, "a.target_id = ?")
		args = append(args, f.TargetID)
	}
	if f.ActorID > 0 {
		where = append(where, "a.actor_user_id = ?")
		args = append(args, f.ActorID)
	}
	if f.From != "" {
		where = append(where, "a.created_at >= ?")
		args = append(args, dayStart(f.From))
	}
	if f.To != "" {
		where = append(where, "a.created_at < ?")
		args = append(args, dayStart(f.To)+86400)
	}
	clause := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM audit_logs a WHERE `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.actor_user_id, COALESCE(u.display_name, ''), a.action, a.target_type,
		a.target_id, COALESCE(a.summary, ''), a.metadata, a.request_id, a.created_at
		FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
		WHERE `+clause+` ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]model.AuditLog, 0)
	for rows.Next() {
		var it model.AuditLog
		var actor, target sql.NullInt64
		var meta, req sql.NullString
		if err := rows.Scan(&it.ID, &actor, &it.ActorName, &it.Action, &it.TargetType, &target, &it.Summary, &meta, &req, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		if actor.Valid {
			it.ActorUserID = &actor.Int64
		}
		if target.Valid {
			it.TargetID = &target.Int64
		}
		it.Metadata = ps(meta)
		it.RequestID = ps(req)
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// SetUserFinanceViewHousehold 设置成员的家庭财务查看权限。
func (s *Store) SetUserFinanceViewHousehold(ctx context.Context, userID int64, view bool) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE users SET finance_view_household=?, updated_at=? WHERE id=?`,
		boolInt(view), time.Now().Unix(), userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetUserBrief 返回成员基础信息，找不到时返回 ErrNotFound。
func (s *Store) GetUserBrief(ctx context.Context, id int64) (*model.User, error) {
	return s.GetUserByID(ctx, id)
}

func dayStart(date string) int64 {
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

var _ = errors.Is
