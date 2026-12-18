package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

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

// RemoveHealthReminderRecipient 移除提醒接收人，用于成员停用时清理。
func (s *Store) RemoveHealthReminderRecipient(ctx context.Context, userID int64) error {
	if _, err := s.DB.ExecContext(ctx,
		`DELETE FROM health_reminder_recipients WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("remove health reminder recipient: %w", err)
	}
	return nil
}
