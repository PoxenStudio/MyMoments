package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mymoments/internal/model"
)

func createSavingsDepositsTx(ctx context.Context, tx *sql.Tx, e *model.FinanceEntry, allocs []model.FinanceSavingsAlloc, actor *model.User) error {
	if len(allocs) == 0 {
		return nil
	}
	if e.Domain != "family" || e.Direction != "income" {
		return ErrInvalidAllocation
	}
	available := e.AmountCents - e.RefundCents
	var total int64
	type key struct {
		goalID   int64
		periodID int64
	}
	merged := make([]model.FinanceSavingsAlloc, 0, len(allocs))
	mergedBy := map[key]int{}
	for _, a := range allocs {
		if a.AmountCents <= 0 || a.GoalID <= 0 {
			return ErrInvalidAllocation
		}
		var ownerID int64
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT owner_user_id, status FROM finance_savings_goals WHERE id = ?`, a.GoalID).Scan(&ownerID, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInvalidAllocation
			}
			return err
		}
		if status != "active" {
			return ErrInvalidAllocation
		}
		if ownerID != actor.ID {
			if actor.Role != "admin" || e.BookType != "personal" || e.OwnerUserID == nil || *e.OwnerUserID != actor.ID {
				return ErrForbidden
			}
		}
		periodID := int64(0)
		if a.PeriodID != nil && *a.PeriodID > 0 {
			var locked sql.NullInt64
			var goalID int64
			if err := tx.QueryRowContext(ctx, `SELECT goal_id, locked_at FROM finance_savings_periods WHERE id = ?`, *a.PeriodID).Scan(&goalID, &locked); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return ErrInvalidAllocation
				}
				return err
			}
			if goalID != a.GoalID {
				return ErrInvalidAllocation
			}
			if locked.Valid {
				return ErrPeriodLocked
			}
			periodID = *a.PeriodID
		} else {
			var pid int64
			err := tx.QueryRowContext(ctx, `SELECT id FROM finance_savings_periods
				WHERE goal_id = ? AND period_start <= ? AND period_end >= ? AND locked_at IS NULL ORDER BY period_start DESC LIMIT 1`,
				a.GoalID, e.EntryDate, e.EntryDate).Scan(&pid)
			if err == nil {
				periodID = pid
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		k := key{a.GoalID, periodID}
		if idx, ok := mergedBy[k]; ok {
			merged[idx].AmountCents += a.AmountCents
			continue
		}
		var pidPtr *int64
		if periodID > 0 {
			p := periodID
			pidPtr = &p
		}
		mergedBy[k] = len(merged)
		merged = append(merged, model.FinanceSavingsAlloc{GoalID: a.GoalID, PeriodID: pidPtr, AmountCents: a.AmountCents})
	}
	for _, a := range merged {
		total += a.AmountCents
	}
	if total > available {
		return ErrValidation
	}
	now := time.Now().Unix()
	for _, a := range merged {
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_savings_deposits
			(goal_id, period_id, entry_id, depositor_user_id, amount_cents, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, a.GoalID, nid(a.PeriodID), e.ID, actor.ID, a.AmountCents, now); err != nil {
			return err
		}
		if a.PeriodID != nil {
			if err := recomputePeriodTx(ctx, tx, *a.PeriodID); err != nil {
				return err
			}
		}
	}
	return nil
}

// EntryDepositTotal 返回某账目已关联到存钱目标的金额合计。
func (s *Store) EntryDepositTotal(ctx context.Context, entryID int64) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM finance_savings_deposits WHERE entry_id = ?`, entryID).Scan(&n)
	return n, err
}

// EntryDepositRow 是账目详情中展示的存钱关联摘要。
type EntryDepositRow struct {
	ID            int64  `json:"id"`
	GoalID        int64  `json:"goalId"`
	GoalName      string `json:"goalName"`
	DepositorName string `json:"depositorName"`
	DepositorID   int64  `json:"depositorUserId"`
	AmountCents   int64  `json:"amountCents"`
	PeriodID      *int64 `json:"periodId"`
}

// ListEntryDeposits 返回某账目的存钱目标关联摘要。
func (s *Store) ListEntryDeposits(ctx context.Context, entryID int64) ([]EntryDepositRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT d.id, d.goal_id, COALESCE(g.name,''), d.depositor_user_id, COALESCE(u.display_name,''),
		d.amount_cents, d.period_id FROM finance_savings_deposits d
		LEFT JOIN finance_savings_goals g ON g.id = d.goal_id
		LEFT JOIN users u ON u.id = d.depositor_user_id
		WHERE d.entry_id = ? ORDER BY d.id`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EntryDepositRow, 0)
	for rows.Next() {
		var r EntryDepositRow
		var periodID sql.NullInt64
		if err := rows.Scan(&r.ID, &r.GoalID, &r.GoalName, &r.DepositorID, &r.DepositorName, &r.AmountCents, &periodID); err != nil {
			return nil, err
		}
		if periodID.Valid {
			r.PeriodID = &periodID.Int64
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
