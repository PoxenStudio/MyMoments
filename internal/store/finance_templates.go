package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

const recurringTemplateSelect = `SELECT t.id, t.name, t.book_type, t.owner_user_id, t.created_by, COALESCE(u.display_name, ''),
	t.direction, t.category_id, COALESCE(c.name, ''), t.amount_cents, t.payment_method, t.beneficiary_user_id,
	t.recur_unit, t.interval_n, t.weekday, t.day_of_month, t.month_of_year, t.start_date, t.end_type, t.end_date,
	t.max_occurrences, t.auto_post, t.reminder_offset_days, t.note, t.status, t.paused_at, t.resume_floor_date,
	t.last_error, t.last_attempt_at, t.created_at, t.updated_at
	FROM finance_recurring_templates t
	LEFT JOIN users u ON u.id = t.created_by
	LEFT JOIN finance_categories c ON c.id = t.category_id`

func scanRecurringTemplate(scanner interface{ Scan(...any) error }) (*model.FinanceRecurringTemplate, error) {
	var t model.FinanceRecurringTemplate
	var owner, beneficiary sql.NullInt64
	var payment, endDate, note, resumeFloor, lastError sql.NullString
	var weekday, dayOfMonth, monthOfYear, maxOcc, pausedAt, lastAttempt sql.NullInt64
	var autoPost int
	if err := scanner.Scan(&t.ID, &t.Name, &t.BookType, &owner, &t.CreatedBy, &t.CreatedByName,
		&t.Direction, &t.CategoryID, &t.CategoryName, &t.AmountCents, &payment, &beneficiary,
		&t.RecurUnit, &t.IntervalN, &weekday, &dayOfMonth, &monthOfYear, &t.StartDate, &t.EndType, &endDate,
		&maxOcc, &autoPost, &t.ReminderOffsetDays, &note, &t.Status, &pausedAt, &resumeFloor,
		&lastError, &lastAttempt, &t.CreatedAt, &t.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if owner.Valid {
		t.OwnerUserID = &owner.Int64
	}
	if beneficiary.Valid {
		t.BeneficiaryUserID = &beneficiary.Int64
	}
	t.PaymentMethod = ps(payment)
	t.EndDate = ps(endDate)
	t.Note = ps(note)
	t.ResumeFloorDate = ps(resumeFloor)
	t.LastError = ps(lastError)
	if weekday.Valid {
		v := int(weekday.Int64)
		t.Weekday = &v
	}
	if dayOfMonth.Valid {
		v := int(dayOfMonth.Int64)
		t.DayOfMonth = &v
	}
	if monthOfYear.Valid {
		v := int(monthOfYear.Int64)
		t.MonthOfYear = &v
	}
	if maxOcc.Valid {
		v := int(maxOcc.Int64)
		t.MaxOccurrences = &v
	}
	if pausedAt.Valid {
		t.PausedAt = &pausedAt.Int64
	}
	if lastAttempt.Valid {
		t.LastAttemptAt = &lastAttempt.Int64
	}
	t.AutoPost = autoPost != 0
	return &t, nil
}

// ListRecurringTemplates 返回当前用户可见的周期模板。
func (s *Store) ListRecurringTemplates(ctx context.Context, viewerID int64, isAdmin bool) ([]model.FinanceRecurringTemplate, error) {
	query := recurringTemplateSelect
	args := []any{}
	if !isAdmin {
		query += ` WHERE (t.book_type = 'family' OR t.owner_user_id = ? OR t.created_by = ?)`
		args = append(args, viewerID, viewerID)
	}
	query += ` ORDER BY t.status = 'paused', t.id DESC`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceRecurringTemplate, 0)
	for rows.Next() {
		t, err := scanRecurringTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetRecurringTemplate 读取周期模板。
func (s *Store) GetRecurringTemplate(ctx context.Context, id int64) (*model.FinanceRecurringTemplate, error) {
	row := s.DB.QueryRowContext(ctx, recurringTemplateSelect+` WHERE t.id = ?`, id)
	return scanRecurringTemplate(row)
}

// CreateRecurringTemplate 新建周期模板并立即补记到期期次。
func (s *Store) CreateRecurringTemplate(ctx context.Context, t *model.FinanceRecurringTemplate, audit *AuditEntry) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_recurring_templates
			(name, book_type, owner_user_id, created_by, direction, category_id, amount_cents, payment_method, beneficiary_user_id,
			recur_unit, interval_n, weekday, day_of_month, month_of_year, start_date, end_type, end_date, max_occurrences,
			auto_post, reminder_offset_days, note, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?)`,
			t.Name, t.BookType, nid(t.OwnerUserID), t.CreatedBy, t.Direction, t.CategoryID, t.AmountCents,
			ps2(t.PaymentMethod), nid(t.BeneficiaryUserID), t.RecurUnit, t.IntervalN, nint(t.Weekday), nint(t.DayOfMonth),
			nint(t.MonthOfYear), t.StartDate, t.EndType, ps2(t.EndDate), nint(t.MaxOccurrences), boolInt(t.AutoPost),
			t.ReminderOffsetDays, ps2(t.Note), now, now)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		t.ID = id
		if audit != nil {
			audit.TargetID = &id
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	t.ID = id
	return id, nil
}

// UpdateRecurringTemplate 更新周期模板；已生成账目一律不回改。
func (s *Store) UpdateRecurringTemplate(ctx context.Context, t *model.FinanceRecurringTemplate, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx, `UPDATE finance_recurring_templates SET name=?, book_type=?, owner_user_id=?,
			direction=?, category_id=?, amount_cents=?, payment_method=?, beneficiary_user_id=?, recur_unit=?, interval_n=?,
			weekday=?, day_of_month=?, month_of_year=?, start_date=?, end_type=?, end_date=?, max_occurrences=?, auto_post=?,
			reminder_offset_days=?, note=?, updated_at=? WHERE id=?`,
			t.Name, t.BookType, nid(t.OwnerUserID), t.Direction, t.CategoryID, t.AmountCents, ps2(t.PaymentMethod),
			nid(t.BeneficiaryUserID), t.RecurUnit, t.IntervalN, nint(t.Weekday), nint(t.DayOfMonth), nint(t.MonthOfYear),
			t.StartDate, t.EndType, ps2(t.EndDate), nint(t.MaxOccurrences), boolInt(t.AutoPost), t.ReminderOffsetDays,
			ps2(t.Note), now, t.ID); err != nil {
			return err
		}
		if audit != nil {
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteRecurringTemplate 删除模板并保留已生成账目。
func (s *Store) DeleteRecurringTemplate(ctx context.Context, id int64, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM finance_recurring_templates WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if audit != nil {
			tid := id
			audit.TargetID = &tid
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// SkipRecurringPeriod 跳过指定期次；若已入账则返回冲突。
func (s *Store) SkipRecurringPeriod(ctx context.Context, templateID int64, periodKey string, actorID int64, reason string, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE recurring_template_id=? AND recurring_period_key=?`,
			templateID, periodKey).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_recurring_skips (template_id, period_key, skipped_at, skipped_by, reason)
			VALUES (?, ?, ?, ?, ?) ON CONFLICT(template_id, period_key) DO NOTHING`, templateID, periodKey, time.Now().Unix(), actorID, reason); err != nil {
			return err
		}
		if audit != nil {
			tid := templateID
			audit.TargetID = &tid
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetRecurringTemplateStatus 暂停或恢复周期模板。
func (s *Store) SetRecurringTemplateStatus(ctx context.Context, id int64, pause bool, today string, actorID int64, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		if pause {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_recurring_templates SET status='paused', paused_at=?, updated_at=? WHERE id=?`, now, now, id); err != nil {
				return err
			}
		} else {
			floor := finance.AddDays(today, 1)
			if _, err := tx.ExecContext(ctx, `UPDATE finance_recurring_templates SET status='active', paused_at=NULL, resume_floor_date=?, updated_at=? WHERE id=?`, floor, now, id); err != nil {
				return err
			}
		}
		if audit != nil {
			tid := id
			audit.TargetID = &tid
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// PauseTemplatesByUser 停用成员时暂停其个人/创建的周期模板。
func (s *Store) PauseTemplatesByUser(ctx context.Context, userID int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE finance_recurring_templates SET status='paused', paused_at=?, updated_at=?
		WHERE status='active' AND (created_by=? OR owner_user_id=?)`, time.Now().Unix(), time.Now().Unix(), userID, userID)
	return err
}

// RecurringOccurrenceView 是周期模板某期次的状态视图。
type RecurringOccurrenceView struct {
	Date        string `json:"date"`
	PeriodKey   string `json:"periodKey"`
	AmountCents int64  `json:"amountCents"`
	Status      string `json:"status"`
	EntryID     *int64 `json:"entryId"`
	IsCurrent   bool   `json:"isCurrent"`
}

// TemplateOccurrences 计算模板在起止范围内的期次及入账/跳过状态。
func (s *Store) TemplateOccurrences(ctx context.Context, t *model.FinanceRecurringTemplate, from, to, today string) ([]RecurringOccurrenceView, error) {
	rc := finance.RecurTemplate{
		RecurUnit: t.RecurUnit, IntervalN: t.IntervalN, Weekday: t.Weekday, DayOfMonth: t.DayOfMonth,
		MonthOfYear: t.MonthOfYear, StartDate: t.StartDate, EndType: t.EndType, EndDate: t.EndDate, MaxOccurrences: t.MaxOccurrences,
	}
	occ := finance.GenerateOccurrences(rc, from, to)
	entries := map[string]int64{}
	rows, err := s.DB.QueryContext(ctx, `SELECT recurring_period_key, id FROM finance_entries WHERE recurring_template_id = ? AND recurring_period_key IS NOT NULL`, t.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			rows.Close()
			return nil, err
		}
		entries[key] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	skips := map[string]bool{}
	srows, err := s.DB.QueryContext(ctx, `SELECT period_key FROM finance_recurring_skips WHERE template_id = ?`, t.ID)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var key string
		if err := srows.Scan(&key); err != nil {
			srows.Close()
			return nil, err
		}
		skips[key] = true
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return nil, err
	}
	out := make([]RecurringOccurrenceView, 0, len(occ))
	for _, o := range occ {
		v := RecurringOccurrenceView{Date: o.Date, PeriodKey: o.PeriodKey, AmountCents: t.AmountCents, IsCurrent: o.Date <= today}
		if eid, ok := entries[o.PeriodKey]; ok {
			v.Status = "posted"
			id := eid
			v.EntryID = &id
		} else if skips[o.PeriodKey] {
			v.Status = "skipped"
		} else if t.Status == "paused" {
			v.Status = "paused"
		} else if o.Date > today {
			v.Status = "upcoming"
		} else {
			v.Status = "due"
		}
		out = append(out, v)
	}
	return out, nil
}
