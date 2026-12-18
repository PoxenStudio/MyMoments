package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

// CreateEntryTodoLink 为账目与成员创建待办及关联；已存在时返回已有待办 ID。
func (s *Store) CreateEntryTodoLink(ctx context.Context, entry *model.FinanceEntry, memberID, creatorID int64, title, desc, dueDate, dueTime string) (int64, bool, error) {
	var taskID int64
	already := false
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var existing int64
		err := tx.QueryRowContext(ctx, `SELECT task_id FROM finance_entry_todo_links WHERE entry_id=? AND member_user_id=?`, entry.ID, memberID).Scan(&existing)
		if err == nil {
			taskID = existing
			already = true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var status string
		if err := tx.QueryRowContext(ctx, `SELECT status FROM users WHERE id=?`, memberID).Scan(&status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrValidation
			}
			return err
		}
		if status != "active" {
			return ErrValidation
		}
		visibility := "household"
		if entry.BookType == "personal" {
			visibility = "selected"
		}
		visibilityPtr := visibility
		dueDatePtr := dueDate
		dueTimePtr := dueTime
		t := &model.Task{
			Title:       title,
			Description: &desc,
			Status:      "todo",
			Priority:    "normal",
			DueDate:     &dueDatePtr,
			DueTime:     &dueTimePtr,
			Visibility:  visibilityPtr,
			CreatedBy:   creatorID,
			Assignees:   []model.User{{ID: memberID}},
			Subtasks:    []model.Subtask{},
		}
		now := time.Now().Unix()
		id, err := insertTaskTx(ctx, tx, t, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_entry_todo_links (entry_id, member_user_id, task_id, created_at) VALUES (?, ?, ?, ?)`,
			entry.ID, memberID, id, now); err != nil {
			if err != nil {
				_, _ = tx.ExecContext(ctx, `DELETE FROM tasks WHERE id=?`, id)
			}
			return err
		}
		taskID = id
		return nil
	})
	return taskID, already, err
}

// DeleteEntryTodoLink 解除账目与待办的关联，保留待办本身。
func (s *Store) DeleteEntryTodoLink(ctx context.Context, linkID, actorID int64, isAdmin bool) error {
	var entryID, createdBy int64
	err := s.DB.QueryRowContext(ctx, `SELECT l.entry_id, e.created_by FROM finance_entry_todo_links l
		JOIN finance_entries e ON e.id = l.entry_id WHERE l.id = ?`, linkID).Scan(&entryID, &createdBy)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if actorID != createdBy && !isAdmin {
		return ErrForbidden
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM finance_entry_todo_links WHERE id = ?`, linkID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetManualSettle 手动结清或撤销手动结清账目。
func (s *Store) SetManualSettle(ctx context.Context, entryID int64, settled bool, actorID int64, requestID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		entry, err := loadExchangeEntryTx(ctx, tx, entryID)
		if err != nil {
			return err
		}
		isTarget := finance.IsExchangeTarget(entry.Domain, entry.Direction)
		isSource := finance.IsExchangeSource(entry.Domain, entry.Direction)
		if settled {
			if isSource {
				return ErrValidation
			}
			if isTarget {
				var linkCount int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_exchange_links WHERE target_entry_id=?`, entryID).Scan(&linkCount); err != nil {
					return err
				}
				if linkCount > 0 {
					return ErrAlreadySettled
				}
			} else {
				var todoCount int
				if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entry_todo_links WHERE entry_id=?`, entryID).Scan(&todoCount); err != nil {
					return err
				}
				if todoCount == 0 {
					return ErrValidation
				}
			}
		}
		now := time.Now().Unix()
		var res sql.Result
		if settled {
			res, err = tx.ExecContext(ctx, `UPDATE finance_entries SET manual_settled_at=?, manual_settled_by=?, updated_at=? WHERE id=?`, now, actorID, now, entryID)
		} else {
			res, err = tx.ExecContext(ctx, `UPDATE finance_entries SET manual_settled_at=NULL, manual_settled_by=NULL, updated_at=? WHERE id=?`, now, entryID)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		action := "finance.entry.manual_settle"
		summary := "手动整体结清待办账目"
		meta := map[string]any{"entryId": entryID, "manual": true}
		switch {
		case isTarget && settled:
			action = "finance.exchange.settle"
			summary = "单边勾清往来记录"
			meta["domain"] = entry.Domain
		case isTarget:
			action = "finance.exchange.clear"
			summary = "撤销往来手动勾清"
			meta["domain"] = entry.Domain
		case !settled:
			action = "finance.entry.manual_settle_clear"
			summary = "撤销手动结清标记"
		}
		return writeAuditEntry(ctx, tx, &AuditEntry{
			ActorID: &actorID, Action: action, TargetType: "finance_entry", TargetID: &entryID,
			Summary: summary, Metadata: meta, RequestID: requestID,
		})
	})
}

// FinanceLinkEntryByTask 返回任务关联的财务账目 ID。
func (s *Store) FinanceLinkEntryByTask(ctx context.Context, taskID int64) (int64, bool, error) {
	var entryID int64
	err := s.DB.QueryRowContext(ctx, `SELECT entry_id FROM finance_entry_todo_links WHERE task_id = ?`, taskID).Scan(&entryID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return entryID, true, nil
}
