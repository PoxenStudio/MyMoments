package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

func financeLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Local
	}
	return loc
}

func todayInFinance() string {
	return time.Now().In(financeLocation()).Format("2006-01-02")
}

// FinanceToday 返回家庭时区的今天日期。
func FinanceToday() string {
	return todayInFinance()
}

const savingsGoalSelect = `SELECT g.id, g.owner_user_id, g.created_by, g.name, g.target_cents, g.cycle, g.per_period_cents,
	g.start_date, g.end_type, g.end_date, g.icon, g.color, g.visibility, g.note, g.status, g.ended_at, g.created_at, g.updated_at,
	COALESCE(u.display_name, ''), COALESCE((SELECT SUM(d.amount_cents) FROM finance_savings_deposits d WHERE d.goal_id = g.id), 0)
	FROM finance_savings_goals g LEFT JOIN users u ON u.id = g.owner_user_id`

func scanSavingsGoal(scanner interface{ Scan(...any) error }) (*model.FinanceSavingsGoal, error) {
	var g model.FinanceSavingsGoal
	var endDate, icon, color, note sql.NullString
	var endedAt sql.NullInt64
	if err := scanner.Scan(&g.ID, &g.OwnerUserID, &g.CreatedBy, &g.Name, &g.TargetCents, &g.Cycle, &g.PerPeriodCents,
		&g.StartDate, &g.EndType, &endDate, &icon, &color, &g.Visibility, &note, &g.Status, &endedAt, &g.CreatedAt, &g.UpdatedAt,
		&g.OwnerName, &g.SavedCents); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	g.EndDate = ps(endDate)
	g.Icon = ps(icon)
	g.Color = ps(color)
	g.Note = ps(note)
	if endedAt.Valid {
		g.EndedAt = &endedAt.Int64
	}
	return &g, nil
}

// ListSavingsGoals 返回当前用户可见的存钱目标（含累计存入与本期）。
func (s *Store) ListSavingsGoals(ctx context.Context, viewerID int64, isAdmin bool) ([]model.FinanceSavingsGoal, error) {
	where := ` WHERE (g.owner_user_id = ? OR g.visibility = 'family'`
	args := []any{viewerID}
	if isAdmin {
		where += ` OR 1=1`
	}
	where += `)`
	rows, err := s.DB.QueryContext(ctx, savingsGoalSelect+where+` ORDER BY g.status = 'ended', g.created_at DESC, g.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceSavingsGoal, 0)
	for rows.Next() {
		g, err := scanSavingsGoal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	today := todayInFinance()
	for i := range out {
		if err := s.EnsureSavingsPeriods(ctx, &out[i], today); err != nil {
			return nil, err
		}
		period, _ := s.currentSavingsPeriod(ctx, out[i].ID, today)
		if period != nil {
			out[i].Periods = []model.FinanceSavingsPeriod{*period}
		}
	}
	return out, nil
}

// GetSavingsGoal 返回目标、期次与存入明细。
func (s *Store) GetSavingsGoal(ctx context.Context, id int64) (*model.FinanceSavingsGoal, error) {
	row := s.DB.QueryRowContext(ctx, savingsGoalSelect+` WHERE g.id = ?`, id)
	g, err := scanSavingsGoal(row)
	if err != nil {
		return nil, err
	}
	if err := s.EnsureSavingsPeriods(ctx, g, todayInFinance()); err != nil {
		return nil, err
	}
	periods, err := s.ListSavingsPeriods(ctx, g.ID, nil)
	if err != nil {
		return nil, err
	}
	g.Periods = periods
	deposits, err := s.ListSavingsDeposits(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	g.Deposits = deposits
	return g, nil
}

// CreateSavingsGoal 新建存钱目标并生成期次。
func (s *Store) CreateSavingsGoal(ctx context.Context, g *model.FinanceSavingsGoal, audit *AuditEntry) (int64, error) {
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var active int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_savings_goals WHERE owner_user_id=? AND status='active'`, g.OwnerUserID).Scan(&active); err != nil {
			return err
		}
		if active >= finance.MaxSavingsGoal {
			return ErrQuotaExceeded
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_savings_goals
			(owner_user_id, created_by, name, target_cents, cycle, per_period_cents, start_date, end_type, end_date,
			icon, color, visibility, note, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?)`,
			g.OwnerUserID, g.CreatedBy, g.Name, g.TargetCents, g.Cycle, g.PerPeriodCents, g.StartDate, g.EndType,
			ps2(g.EndDate), ps2(g.Icon), ps2(g.Color), g.Visibility, ps2(g.Note), now, now)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		g.ID = id
		if audit != nil {
			audit.TargetID = &id
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return ensureGoalPeriodsTx(ctx, tx, g, todayInFinance())
	})
	return id, err
}

// UpdateSavingsGoal 更新存钱目标，金额类变更只影响未开始的期次。
func (s *Store) UpdateSavingsGoal(ctx context.Context, g *model.FinanceSavingsGoal, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		if _, err := tx.ExecContext(ctx, `UPDATE finance_savings_goals SET name=?, target_cents=?, cycle=?, per_period_cents=?,
			start_date=?, end_type=?, end_date=?, icon=?, color=?, visibility=?, note=?, status=?, ended_at=?, updated_at=? WHERE id=?`,
			g.Name, g.TargetCents, g.Cycle, g.PerPeriodCents, g.StartDate, g.EndType, ps2(g.EndDate), ps2(g.Icon),
			ps2(g.Color), g.Visibility, ps2(g.Note), g.Status, nid(g.EndedAt), now, g.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finance_savings_periods SET target_cents=?, updated_at=?
			WHERE goal_id=? AND period_start > ? AND locked_at IS NULL`, g.PerPeriodCents, now, g.ID, todayInFinance()); err != nil {
			return err
		}
		if err := ensureGoalPeriodsTx(ctx, tx, g, todayInFinance()); err != nil {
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

// DeleteSavingsGoal 归档删除目标：保留存入与期次记录供历史查看。
func (s *Store) DeleteSavingsGoal(ctx context.Context, id int64, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `UPDATE finance_savings_goals SET status='ended', ended_at=COALESCE(ended_at, ?), updated_at=? WHERE id=?`, now, now, id)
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

// SetSavingsGoalStatus 手动结束或重新开启目标。
func (s *Store) SetSavingsGoalStatus(ctx context.Context, id int64, active bool, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		var res sql.Result
		var err error
		if active {
			res, err = tx.ExecContext(ctx, `UPDATE finance_savings_goals SET status='active', ended_at=NULL, updated_at=? WHERE id=?`, now, id)
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE finance_savings_goals SET status='ended', ended_at=COALESCE(ended_at, ?), updated_at=? WHERE id=?`, now, now, id)
		}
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

// EnsureSavingsPeriods 懒生成目标期次并刷新状态。
func (s *Store) EnsureSavingsPeriods(ctx context.Context, g *model.FinanceSavingsGoal, today string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		return ensureGoalPeriodsTx(ctx, tx, g, today)
	})
}

func ensureGoalPeriodsTx(ctx context.Context, tx *sql.Tx, g *model.FinanceSavingsGoal, today string) error {
	if g.Cycle == "once" {
		return nil
	}
	until := finance.AddDays(today, 365)
	if g.EndType == "date" && g.EndDate != nil && *g.EndDate != "" && *g.EndDate < until {
		until = *g.EndDate
	}
	if until < g.StartDate {
		until = g.StartDate
	}
	spans := finance.SavingsPeriods(g.Cycle, g.StartDate, g.StartDate, until)
	now := time.Now().Unix()
	for _, sp := range spans {
		var periodID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM finance_savings_periods WHERE goal_id=? AND period_key=?`, g.ID, sp.PeriodKey).Scan(&periodID)
		if errors.Is(err, sql.ErrNoRows) {
			status := finance.ComputePeriodStatus(sp, g.PerPeriodCents, 0, nil, today)
			res, err := tx.ExecContext(ctx, `INSERT INTO finance_savings_periods
				(goal_id, period_key, period_start, period_end, target_cents, status, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, g.ID, sp.PeriodKey, sp.PeriodStart, sp.PeriodEnd, g.PerPeriodCents, status, now, now)
			if err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					continue
				}
				return err
			}
			periodID, _ = res.LastInsertId()
		} else if err != nil {
			return err
		}
		if err := recomputePeriodTx(ctx, tx, periodID); err != nil {
			return err
		}
	}
	return nil
}

func recomputePeriodTx(ctx context.Context, tx *sql.Tx, periodID int64) error {
	var goalID int64
	var periodStart, periodEnd, status string
	var target int64
	var manual sql.NullString
	var locked sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT goal_id, period_start, period_end, target_cents, manual_status, status, locked_at
		FROM finance_savings_periods WHERE id=?`, periodID).Scan(&goalID, &periodStart, &periodEnd, &target, &manual, &status, &locked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	var saved int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents),0) FROM finance_savings_deposits WHERE period_id=?`, periodID).Scan(&saved); err != nil {
		return err
	}
	loc := financeLocation()
	today := time.Now().In(loc).Format("2006-01-02")
	span := finance.SavingsPeriodSpan{PeriodStart: periodStart, PeriodEnd: periodEnd}
	newStatus := finance.ComputePeriodStatus(span, target, saved, ps(manual), today)
	graceUntil := finance.PeriodGraceUntil(periodEnd, loc)
	var finalized, grace, lockedAt any
	if today > periodEnd {
		now := time.Now().Unix()
		finalized = now
		grace = graceUntil
		if time.Now().Unix() > graceUntil {
			if locked.Valid {
				lockedAt = locked.Int64
			} else {
				lockedAt = now
			}
		} else if locked.Valid {
			lockedAt = locked.Int64
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE finance_savings_periods SET status=?, finalized_at=COALESCE(finalized_at, ?),
		grace_until=COALESCE(grace_until, ?), locked_at=?, updated_at=? WHERE id=?`,
		newStatus, finalized, grace, lockedAt, time.Now().Unix(), periodID); err != nil {
		return err
	}
	return nil
}

// currentSavingsPeriod 返回今天所在的期次（或最近一期）。
func (s *Store) currentSavingsPeriod(ctx context.Context, goalID int64, today string) (*model.FinanceSavingsPeriod, error) {
	row := s.DB.QueryRowContext(ctx, savingsPeriodSelect+` WHERE p.goal_id = ? AND p.period_start <= ? ORDER BY p.period_start DESC LIMIT 1`, goalID, today)
	p, err := scanSavingsPeriod(row)
	if errors.Is(err, ErrNotFound) {
		row = s.DB.QueryRowContext(ctx, savingsPeriodSelect+` WHERE p.goal_id = ? ORDER BY p.period_start ASC LIMIT 1`, goalID)
		p, err = scanSavingsPeriod(row)
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

const savingsPeriodSelect = `SELECT p.id, p.goal_id, p.period_key, p.period_start, p.period_end, p.target_cents,
	COALESCE((SELECT SUM(d.amount_cents) FROM finance_savings_deposits d WHERE d.period_id = p.id), 0),
	p.status, p.manual_status, p.manual_by, p.manual_at, p.finalized_at, p.grace_until, p.locked_at, p.created_at, p.updated_at
	FROM finance_savings_periods p`

func scanSavingsPeriod(scanner interface{ Scan(...any) error }) (*model.FinanceSavingsPeriod, error) {
	var p model.FinanceSavingsPeriod
	var manual sql.NullString
	var manualBy, manualAt, finalized, grace, locked sql.NullInt64
	if err := scanner.Scan(&p.ID, &p.GoalID, &p.PeriodKey, &p.PeriodStart, &p.PeriodEnd, &p.TargetCents, &p.SavedCents,
		&p.Status, &manual, &manualBy, &manualAt, &finalized, &grace, &locked, &p.CreatedAt, &p.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.ManualStatus = ps(manual)
	if manualBy.Valid {
		p.ManualBy = &manualBy.Int64
	}
	if manualAt.Valid {
		p.ManualAt = &manualAt.Int64
	}
	if finalized.Valid {
		p.FinalizedAt = &finalized.Int64
	}
	if grace.Valid {
		p.GraceUntil = &grace.Int64
	}
	if locked.Valid {
		p.LockedAt = &locked.Int64
	}
	return &p, nil
}

// ListSavingsPeriods 返回目标的期次（可按年份过滤）。
func (s *Store) ListSavingsPeriods(ctx context.Context, goalID int64, year *int) ([]model.FinanceSavingsPeriod, error) {
	query := savingsPeriodSelect + ` WHERE p.goal_id = ?`
	args := []any{goalID}
	if year != nil && *year > 0 {
		query += ` AND p.period_start >= ? AND p.period_start <= ?`
		args = append(args, yearStart(*year), yearEnd(*year))
	}
	query += ` ORDER BY p.period_start DESC, p.id DESC LIMIT 500`
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceSavingsPeriod, 0)
	for rows.Next() {
		p, err := scanSavingsPeriod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func yearStart(year int) string {
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func yearEnd(year int) string {
	return time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

// ListSavingsDeposits 返回目标的存入明细（含来源收入摘要字段）。
func (s *Store) ListSavingsDeposits(ctx context.Context, goalID int64) ([]model.FinanceSavingsDeposit, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id, d.goal_id, d.period_id, d.entry_id, d.depositor_user_id,
		COALESCE(u.display_name, ''), d.amount_cents, COALESCE(e.entry_date, ''), COALESCE(c.name, ''), d.created_at
		FROM finance_savings_deposits d
		LEFT JOIN users u ON u.id = d.depositor_user_id
		LEFT JOIN finance_entries e ON e.id = d.entry_id
		LEFT JOIN finance_categories c ON c.id = e.category_id
		WHERE d.goal_id = ? ORDER BY d.created_at DESC, d.id DESC LIMIT 500`, goalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceSavingsDeposit, 0)
	for rows.Next() {
		var d model.FinanceSavingsDeposit
		var periodID sql.NullInt64
		if err := rows.Scan(&d.ID, &d.GoalID, &periodID, &d.EntryID, &d.DepositorUserID, &d.DepositorName,
			&d.AmountCents, &d.EntryDate, &d.CategoryName, &d.CreatedAt); err != nil {
			return nil, err
		}
		if periodID.Valid {
			d.PeriodID = &periodID.Int64
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ManualMarkSavingsPeriod 手动标记期次达成/未达成或清除标记。
func (s *Store) ManualMarkSavingsPeriod(ctx context.Context, goalID int64, periodKey string, mark *string, actorID int64, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var periodID int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM finance_savings_periods WHERE goal_id=? AND period_key=?`, goalID, periodKey).Scan(&periodID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		now := time.Now().Unix()
		if mark == nil || *mark == "" {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_savings_periods SET manual_status=NULL, manual_by=NULL, manual_at=NULL, updated_at=? WHERE id=?`, now, periodID); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_savings_periods SET manual_status=?, manual_by=?, manual_at=?, updated_at=? WHERE id=?`, *mark, actorID, now, now, periodID); err != nil {
				return err
			}
		}
		if err := recomputePeriodTx(ctx, tx, periodID); err != nil {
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

// DeleteSavingsDeposit 删除单条存入关联并重算期次。
func (s *Store) DeleteSavingsDeposit(ctx context.Context, depositID, actorID int64, isAdmin bool) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var goalID, depositorID int64
		var periodID sql.NullInt64
		var ownerID int64
		err := tx.QueryRowContext(ctx, `SELECT d.goal_id, d.depositor_user_id, d.period_id, g.owner_user_id
			FROM finance_savings_deposits d JOIN finance_savings_goals g ON g.id = d.goal_id WHERE d.id=?`, depositID).Scan(&goalID, &depositorID, &periodID, &ownerID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if actorID != ownerID && actorID != depositorID {
			return ErrForbidden
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM finance_savings_deposits WHERE id=?`, depositID); err != nil {
			return err
		}
		if periodID.Valid {
			if err := recomputePeriodTx(ctx, tx, periodID.Int64); err != nil {
				return err
			}
		}
		return nil
	})
}

// SavingsPeriodsDue 返回需要判定/提醒的活跃期次，供后台任务使用。
func (s *Store) SavingsPeriodsDue(ctx context.Context, today string) ([]model.FinanceSavingsGoal, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT g.id FROM finance_savings_goals g WHERE g.status='active' AND g.cycle <> 'once'`)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]model.FinanceSavingsGoal, 0, len(ids))
	for _, id := range ids {
		g, err := s.GetSavingsGoal(ctx, id)
		if err != nil {
			continue
		}
		out = append(out, *g)
	}
	return out, nil
}
