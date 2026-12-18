package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ErrHealthReminderNotFound 表示提醒日志不存在。
var ErrHealthReminderNotFound = errors.New("health reminder log not found")

// HealthReminderRecipient 是提醒接收成员。
type HealthReminderRecipient struct {
	UserID      int64
	DisplayName string
	Relation    *string
	Active      bool
}

// HealthReminderConfig 是家庭级超范围提醒配置。
type HealthReminderConfig struct {
	Enabled    bool
	Recipients []HealthReminderRecipient
	UpdatedBy  *int64
	UpdatedAt  int64
}

// HealthReminderLogInput 是提醒占位所需的快照。
type HealthReminderLogInput struct {
	MemberUserID        int64
	RecordID            *int64
	RecordDate          string
	OperatorUserID      int64
	ConfigVersion       string
	AbnormalMetrics     string
	NotificationSummary string
	RecipientIDs        []int64
}

// HealthReminderLog 是 health_reminder_logs 的读取结果。
type HealthReminderLog struct {
	ID                  int64
	MemberUserID        int64
	RecordID            *int64
	RecordDate          string
	TriggeredAt         int64
	OperatorUserID      int64
	ConfigVersion       string
	AbnormalMetrics     string
	NotificationSummary string
	RecipientIDs        []int64
	DeliveredIDs        []int64
	Status              string
	SkipReason          string
	Attempts            int
	LastError           string
}

// HealthReminderTarget 是通知点击后解析出的目标。
type HealthReminderTarget struct {
	MemberID     int64
	RecordDate   string
	MemberName   string
	MemberActive bool
}

// HealthReminderReconcile 汇总启动补偿结果。
type HealthReminderReconcile struct {
	Scanned   int
	Delivered int
	Skipped   int
	Failed    int
}

// GetHealthReminderConfig 读取提醒开关与接收人。
func (s *Store) GetHealthReminderConfig(ctx context.Context) (HealthReminderConfig, error) {
	cfg := HealthReminderConfig{Recipients: make([]HealthReminderRecipient, 0)}
	var enabled int
	var updatedBy sql.NullInt64
	err := s.DB.QueryRowContext(ctx,
		`SELECT enabled, updated_by, updated_at FROM health_reminder_settings WHERE id = 1`).
		Scan(&enabled, &updatedBy, &cfg.UpdatedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return cfg, fmt.Errorf("read health reminder settings: %w", err)
	}
	cfg.Enabled = enabled == 1
	if updatedBy.Valid {
		value := updatedBy.Int64
		cfg.UpdatedBy = &value
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.display_name, u.relation, u.status
		FROM health_reminder_recipients r
		JOIN users u ON u.id = r.user_id
		ORDER BY u.sort_order, u.id`)
	if err != nil {
		return cfg, fmt.Errorf("list health reminder recipients: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var recipient HealthReminderRecipient
		var relation sql.NullString
		var status string
		if err := rows.Scan(&recipient.UserID, &recipient.DisplayName, &relation, &status); err != nil {
			return cfg, fmt.Errorf("scan health reminder recipient: %w", err)
		}
		if relation.Valid {
			value := relation.String
			recipient.Relation = &value
		}
		recipient.Active = status == "active"
		cfg.Recipients = append(cfg.Recipients, recipient)
	}
	return cfg, rows.Err()
}

// SaveHealthReminderConfig 事务内保存开关并替换接收人。
func (s *Store) SaveHealthReminderConfig(ctx context.Context, enabled bool, recipientIDs []int64, actorID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin reminder config tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireHealthAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO health_reminder_settings (id, enabled, updated_by, updated_at)
		VALUES (1, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled,
		updated_by = excluded.updated_by, updated_at = excluded.updated_at`, boolInt(enabled), actorID, now); err != nil {
		return fmt.Errorf("save health reminder settings: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM health_reminder_recipients`); err != nil {
		return fmt.Errorf("clear health reminder recipients: %w", err)
	}
	seen := make(map[int64]bool, len(recipientIDs))
	for _, id := range recipientIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO health_reminder_recipients (user_id, created_at) VALUES (?, ?)`, id, now); err != nil {
			return fmt.Errorf("add health reminder recipient: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit reminder config: %w", err)
	}
	return nil
}

// RemoveHealthReminderRecipient 移除提醒接收人，用于成员停用时清理。
func (s *Store) RemoveHealthReminderRecipient(ctx context.Context, userID int64) error {
	if _, err := s.DB.ExecContext(ctx,
		`DELETE FROM health_reminder_recipients WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("remove health reminder recipient: %w", err)
	}
	return nil
}

// OccupyHealthReminderLog 按成员与日期原子占位；返回 false 表示当天已触发过。
func (s *Store) OccupyHealthReminderLog(ctx context.Context, input HealthReminderLogInput) (int64, bool, error) {
	now := time.Now().Unix()
	status := "pending"
	skipReason := ""
	attempts := 0
	if len(input.RecipientIDs) == 0 {
		status = "skipped"
		skipReason = "no_recipient"
		attempts = 0
	}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO health_reminder_logs
		(member_user_id, record_id, record_date, triggered_at, operator_user_id, config_version,
		 abnormal_metrics, notification_summary, recipient_ids, delivered_ids, status, skip_reason,
		 attempts, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?, ?, ?, ?)
		ON CONFLICT(member_user_id, record_date) DO NOTHING`,
		input.MemberUserID, input.RecordID, input.RecordDate, now, input.OperatorUserID, input.ConfigVersion,
		input.AbnormalMetrics, input.NotificationSummary, encodeInt64s(input.RecipientIDs), status, skipReason,
		attempts, now, now)
	if err != nil {
		return 0, false, fmt.Errorf("occupy health reminder log: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, false, fmt.Errorf("health reminder occupy rows: %w", err)
	}
	if affected == 0 {
		return 0, false, nil
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, false, fmt.Errorf("health reminder last id: %w", err)
	}
	return id, true, nil
}

// HealthReminderLogByID 读取一条提醒日志。
func (s *Store) HealthReminderLogByID(ctx context.Context, id int64) (*HealthReminderLog, error) {
	var log HealthReminderLog
	var recordID sql.NullInt64
	var skipReason, lastError sql.NullString
	var recipients, delivered string
	err := s.DB.QueryRowContext(ctx, `SELECT id, member_user_id, record_id, record_date, triggered_at,
		operator_user_id, config_version, abnormal_metrics, notification_summary,
		recipient_ids, delivered_ids, status, skip_reason, attempts, last_error
		FROM health_reminder_logs WHERE id = ?`, id).
		Scan(&log.ID, &log.MemberUserID, &recordID, &log.RecordDate, &log.TriggeredAt,
			&log.OperatorUserID, &log.ConfigVersion, &log.AbnormalMetrics, &log.NotificationSummary,
			&recipients, &delivered, &log.Status, &skipReason, &log.Attempts, &lastError)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read health reminder log: %w", err)
	}
	if recordID.Valid {
		value := recordID.Int64
		log.RecordID = &value
	}
	if skipReason.Valid {
		log.SkipReason = skipReason.String
	}
	if lastError.Valid {
		log.LastError = lastError.String
	}
	log.RecipientIDs = decodeInt64s(recipients)
	log.DeliveredIDs = decodeInt64s(delivered)
	return &log, nil
}

// DeliverHealthReminder 对未送达的接收人补投一次并更新状态。
func (s *Store) DeliverHealthReminder(ctx context.Context, id int64) error {
	log, err := s.HealthReminderLogByID(ctx, id)
	if err != nil {
		return err
	}
	if log == nil {
		return ErrHealthReminderNotFound
	}
	if log.Status == "delivered" || log.Status == "skipped" {
		return nil
	}
	return s.deliverHealthReminderLog(ctx, log)
}

func (s *Store) deliverHealthReminderLog(ctx context.Context, log *HealthReminderLog) error {
	now := time.Now().Unix()
	delivered := make(map[int64]bool, len(log.DeliveredIDs))
	for _, id := range log.DeliveredIDs {
		delivered[id] = true
	}
	pending := make([]int64, 0, len(log.RecipientIDs))
	for _, id := range log.RecipientIDs {
		if !delivered[id] {
			pending = append(pending, id)
		}
	}
	if len(pending) == 0 {
		return s.updateHealthReminderDelivery(ctx, log.ID, log.DeliveredIDs, "delivered", "", log.Attempts, now)
	}
	active, err := s.activeUserIDs(ctx, pending)
	if err != nil {
		return err
	}
	sent := make([]int64, 0, len(active))
	var lastError string
	for _, userID := range active {
		if err := s.insertHealthNotification(ctx, userID, log, now); err != nil {
			lastError = err.Error()
			continue
		}
		sent = append(sent, userID)
		delivered[userID] = true
	}
	deliveredIDs := make([]int64, 0, len(delivered))
	for id := range delivered {
		deliveredIDs = append(deliveredIDs, id)
	}
	sort.Slice(deliveredIDs, func(i, j int) bool { return deliveredIDs[i] < deliveredIDs[j] })
	attempts := log.Attempts + 1
	status := "pending"
	switch {
	case len(deliveredIDs) == len(log.RecipientIDs) && len(log.RecipientIDs) > 0:
		status = "delivered"
	case attempts >= 2:
		status = "failed"
	case len(sent) > 0:
		status = "partial"
	case len(active) == 0:
		status = "skipped"
		lastError = "no_active_recipient"
	}
	if status == "skipped" {
		if err := s.updateHealthReminderDeliveryWithSkip(ctx, log.ID, deliveredIDs, status, "no_active_recipient", attempts, lastError, now); err != nil {
			return err
		}
		return nil
	}
	return s.updateHealthReminderDelivery(ctx, log.ID, deliveredIDs, status, lastError, attempts, now)
}

func (s *Store) activeUserIDs(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids))
	for _, id := range ids {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM users WHERE status = 'active' AND id IN (`+strings.Join(placeholders, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("list active reminder recipients: %w", err)
	}
	defer rows.Close()
	active := make([]int64, 0, len(ids))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan active reminder recipient: %w", err)
		}
		active = append(active, id)
	}
	return active, rows.Err()
}

func (s *Store) insertHealthNotification(ctx context.Context, userID int64, log *HealthReminderLog, now int64) error {
	key := fmt.Sprintf("health:reminder:%d:%s:u%d", log.MemberUserID, log.RecordDate, userID)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO inbox_notifications
		(user_id, source_type, source_id, summary, actor_id, occurrence_date, created_at, idempotency_key)
		VALUES (?, 'health_reminder', ?, ?, NULL, ?, ?, ?)
		ON CONFLICT(idempotency_key) DO NOTHING`,
		userID, log.ID, log.NotificationSummary, log.RecordDate, now, key)
	if err != nil {
		return fmt.Errorf("insert health reminder notification: %w", err)
	}
	return nil
}

func (s *Store) updateHealthReminderDelivery(ctx context.Context, id int64, deliveredIDs []int64, status, lastError string, attempts int, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE health_reminder_logs
		SET delivered_ids = ?, status = ?, attempts = ?, last_error = ?, updated_at = ?
		WHERE id = ?`, encodeInt64s(deliveredIDs), status, attempts, nullableString(lastError), now, id)
	if err != nil {
		return fmt.Errorf("update health reminder delivery: %w", err)
	}
	return nil
}

func (s *Store) updateHealthReminderDeliveryWithSkip(ctx context.Context, id int64, deliveredIDs []int64, status, skipReason string, attempts int, lastError string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE health_reminder_logs
		SET delivered_ids = ?, status = ?, skip_reason = ?, attempts = ?, last_error = ?, updated_at = ?
		WHERE id = ?`, encodeInt64s(deliveredIDs), status, skipReason, attempts, nullableString(lastError), now, id)
	if err != nil {
		return fmt.Errorf("update health reminder skip: %w", err)
	}
	return nil
}

// ReconcileHealthReminders 扫描未完成提醒并补投一次，最多处理 limit 条。
func (s *Store) ReconcileHealthReminders(ctx context.Context, limit int) (HealthReminderReconcile, error) {
	result := HealthReminderReconcile{}
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM health_reminder_logs
		WHERE status IN ('pending', 'partial', 'failed') AND attempts < 2
		ORDER BY id LIMIT ?`, limit)
	if err != nil {
		return result, fmt.Errorf("list pending health reminders: %w", err)
	}
	ids := make([]int64, 0, limit)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return result, fmt.Errorf("scan pending health reminder: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return result, fmt.Errorf("close pending health reminders: %w", err)
	}
	result.Scanned = len(ids)
	var firstErr error
	for _, id := range ids {
		log, err := s.HealthReminderLogByID(ctx, id)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			result.Failed++
			continue
		}
		if log == nil {
			continue
		}
		if err := s.deliverHealthReminderLog(ctx, log); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			result.Failed++
			continue
		}
		updated, err := s.HealthReminderLogByID(ctx, id)
		if err != nil || updated == nil {
			continue
		}
		switch updated.Status {
		case "delivered", "partial":
			result.Delivered++
		case "skipped":
			result.Skipped++
		default:
			result.Failed++
		}
	}
	return result, firstErr
}

// HealthReminderTargetByLogID 解析通知点击目标，成员停用也返回。
func (s *Store) HealthReminderTargetByLogID(ctx context.Context, id int64) (*HealthReminderTarget, error) {
	var target HealthReminderTarget
	var status string
	err := s.DB.QueryRowContext(ctx, `SELECT l.member_user_id, l.record_date, u.display_name, u.status
		FROM health_reminder_logs l JOIN users u ON u.id = l.member_user_id WHERE l.id = ?`, id).
		Scan(&target.MemberID, &target.RecordDate, &target.MemberName, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read health reminder target: %w", err)
	}
	target.MemberActive = status == "active"
	return &target, nil
}

func encodeInt64s(values []int64) string {
	if values == nil {
		values = []int64{}
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeInt64s(raw string) []int64 {
	values := make([]int64, 0)
	if strings.TrimSpace(raw) == "" {
		return values
	}
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return []int64{}
	}
	return values
}

func nullableString(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
