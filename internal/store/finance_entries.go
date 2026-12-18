package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

var (
	ErrForbidden         = errors.New("forbidden")
	ErrValidation        = errors.New("validation")
	ErrAlreadySettled    = errors.New("already settled")
	ErrPeriodLocked      = errors.New("period locked")
	ErrQuotaExceeded     = errors.New("quota exceeded")
	ErrConflict          = errors.New("conflict")
	ErrEntryHasSavings   = errors.New("entry has savings deposits")
	ErrInvalidAllocation = errors.New("invalid allocation")
)

const financeEntrySelect = `SELECT e.id, e.book_type, e.owner_user_id, e.created_by, e.domain, e.direction, e.stance,
	e.category_id, e.amount_cents, e.refund_cents, e.refund_date, e.entry_date, e.entry_time, e.payment_method,
	e.beneficiary_user_id, e.merchant, e.note, e.festival_key, e.object_type, e.object_id, e.favor_reason,
	e.manual_settled_at, e.manual_settled_by, e.source, e.recurring_template_id, e.recurring_period_key,
	e.created_at, e.updated_at,
	COALESCE(ou.display_name, ''), COALESCE(cu.display_name, ''), COALESCE(bu.display_name, ''),
	COALESCE(c.name, ''), COALESCE(pc.name, ''), pc.id,
	COALESCE(CASE e.object_type WHEN 'user' THEN (SELECT display_name FROM users u WHERE u.id = e.object_id)
		WHEN 'contact' THEN (SELECT ct.name FROM contacts ct WHERE ct.id = e.object_id) END, ''),
	COALESCE(CASE e.object_type WHEN 'user' THEN (SELECT CASE WHEN u.status = 'active' THEN 'active' ELSE 'disabled' END FROM users u WHERE u.id = e.object_id)
		WHEN 'contact' THEN (SELECT CASE WHEN ct.deleted_at IS NULL THEN 'active' ELSE 'deleted' END FROM contacts ct WHERE ct.id = e.object_id) END, '')
	FROM finance_entries e
	LEFT JOIN users ou ON ou.id = e.owner_user_id
	LEFT JOIN users cu ON cu.id = e.created_by
	LEFT JOIN users bu ON bu.id = e.beneficiary_user_id
	LEFT JOIN finance_categories c ON c.id = e.category_id
	LEFT JOIN finance_categories pc ON pc.id = c.parent_id`

func scanFinanceEntry(scanner interface{ Scan(...any) error }) (*model.FinanceEntry, error) {
	var e model.FinanceEntry
	var owner, categoryID, beneficiary, manualAt, manualBy, tplID, parentCategoryID sql.NullInt64
	var stance, refundDate, entryTime, payment, merchant, note, festival, objType, objID, favorReason, periodKey sql.NullString
	var ownerName, creatorName, beneficiaryName, categoryName, parentCategoryName, objectName, objectState string
	if err := scanner.Scan(&e.ID, &e.BookType, &owner, &e.CreatedBy, &e.Domain, &e.Direction, &stance,
		&categoryID, &e.AmountCents, &e.RefundCents, &refundDate, &e.EntryDate, &entryTime, &payment,
		&beneficiary, &merchant, &note, &festival, &objType, &objID, &favorReason,
		&manualAt, &manualBy, &e.Source, &tplID, &periodKey, &e.CreatedAt, &e.UpdatedAt,
		&ownerName, &creatorName, &beneficiaryName, &categoryName, &parentCategoryName, &parentCategoryID, &objectName, &objectState); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if owner.Valid {
		e.OwnerUserID = &owner.Int64
	}
	if categoryID.Valid {
		e.CategoryID = &categoryID.Int64
	}
	if beneficiary.Valid {
		e.BeneficiaryUserID = &beneficiary.Int64
	}
	if manualAt.Valid {
		e.ManualSettledAt = &manualAt.Int64
	}
	if manualBy.Valid {
		e.ManualSettledBy = &manualBy.Int64
	}
	if tplID.Valid {
		e.RecurringTemplateID = &tplID.Int64
	}
	if parentCategoryID.Valid {
		e.ParentCategoryID = &parentCategoryID.Int64
	}
	e.Stance = ps(stance)
	e.RefundDate = ps(refundDate)
	e.EntryTime = ps(entryTime)
	e.PaymentMethod = ps(payment)
	e.Merchant = ps(merchant)
	e.Note = ps(note)
	e.FestivalKey = ps(festival)
	e.ObjectType = ps(objType)
	e.ObjectID = psInt64(objID)
	e.FavorReason = ps(favorReason)
	e.RecurringPeriodKey = ps(periodKey)
	e.OwnerName = ownerName
	e.CreatedByName = creatorName
	e.BeneficiaryName = beneficiaryName
	e.CategoryName = categoryName
	e.ParentCategoryName = parentCategoryName
	e.ObjectName = objectName
	e.ObjectStatus = objectState
	e.Tags = []string{}
	return &e, nil
}

func psInt64(v sql.NullString) *int64 {
	if !v.Valid {
		return nil
	}
	n, err := strconv.ParseInt(v.String, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// GetFinanceEntry 读取单条账目及标签、附件、待办链接与状态。
func (s *Store) GetFinanceEntry(ctx context.Context, id int64) (*model.FinanceEntry, error) {
	row := s.DB.QueryRowContext(ctx, financeEntrySelect+` WHERE e.id = ?`, id)
	e, err := scanFinanceEntry(row)
	if err != nil {
		return nil, err
	}
	list := []*model.FinanceEntry{e}
	if err := s.loadEntryExtras(ctx, list); err != nil {
		return nil, err
	}
	if err := s.loadEntryDetails(ctx, e); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *Store) loadEntryDetails(ctx context.Context, e *model.FinanceEntry) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, entry_id, storage_key, COALESCE(original_name, ''), mime_type, size_bytes, created_by, created_at
		FROM finance_entry_attachments WHERE entry_id = ? ORDER BY position, id`, e.ID)
	if err != nil {
		return err
	}
	atts := make([]model.FinanceAttachment, 0)
	for rows.Next() {
		var a model.FinanceAttachment
		var entryID int64
		if err := rows.Scan(&a.ID, &entryID, &a.StorageKey, &a.OriginalName, &a.MimeType, &a.SizeBytes, &a.CreatedBy, &a.CreatedAt); err != nil {
			rows.Close()
			return err
		}
		a.EntryID = &entryID
		a.URL = fmt.Sprintf("/api/v1/finance/attachments/%d", a.ID)
		atts = append(atts, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	e.Attachments = atts

	lrows, err := s.DB.QueryContext(ctx, `SELECT l.id, l.entry_id, l.member_user_id, COALESCE(u.display_name, ''), l.task_id,
		l.settled_by, l.settled_at, COALESCE(t.title, ''), COALESCE(t.status, '')
		FROM finance_entry_todo_links l
		LEFT JOIN users u ON u.id = l.member_user_id
		LEFT JOIN tasks t ON t.id = l.task_id
		WHERE l.entry_id = ? ORDER BY l.id`, e.ID)
	if err != nil {
		return err
	}
	links := make([]model.FinanceTodoLink, 0)
	for lrows.Next() {
		var l model.FinanceTodoLink
		var settledBy sql.NullInt64
		var settledAt sql.NullInt64
		if err := lrows.Scan(&l.ID, &l.EntryID, &l.MemberUserID, &l.MemberName, &l.TaskID, &settledBy, &settledAt, &l.TaskTitle, &l.TaskStatus); err != nil {
			lrows.Close()
			return err
		}
		if settledBy.Valid {
			l.SettledBy = &settledBy.Int64
		}
		if settledAt.Valid {
			l.SettledAt = &settledAt.Int64
		}
		links = append(links, l)
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return err
	}
	e.TodoLinks = links
	return nil
}

func (s *Store) loadEntryExtras(ctx context.Context, entries []*model.FinanceEntry) error {
	const batchSize = 500
	for start := 0; start < len(entries); start += batchSize {
		end := start + batchSize
		if end > len(entries) {
			end = len(entries)
		}
		if err := s.loadEntryExtrasBatch(ctx, entries[start:end]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadEntryExtrasBatch(ctx context.Context, entries []*model.FinanceEntry) error {
	if len(entries) == 0 {
		return nil
	}
	byID := map[int64]*model.FinanceEntry{}
	ids := make([]any, 0, len(entries))
	ph := make([]string, 0, len(entries))
	for _, e := range entries {
		byID[e.ID] = e
		if e.Tags == nil {
			e.Tags = []string{}
		}
		ids = append(ids, e.ID)
		ph = append(ph, "?")
	}
	in := strings.Join(ph, ",")

	trows, err := s.DB.QueryContext(ctx, `SELECT entry_id, tag FROM finance_entry_tags WHERE entry_id IN (`+in+`) ORDER BY tag`, ids...)
	if err != nil {
		return err
	}
	for trows.Next() {
		var eid int64
		var tag string
		if err := trows.Scan(&eid, &tag); err != nil {
			trows.Close()
			return err
		}
		if e := byID[eid]; e != nil {
			e.Tags = append(e.Tags, tag)
		}
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return err
	}

	arows, err := s.DB.QueryContext(ctx, `SELECT entry_id, COUNT(1) FROM finance_entry_attachments WHERE entry_id IN (`+in+`) GROUP BY entry_id`, ids...)
	if err != nil {
		return err
	}
	for arows.Next() {
		var eid int64
		var n int
		if err := arows.Scan(&eid, &n); err != nil {
			arows.Close()
			return err
		}
		if e := byID[eid]; e != nil {
			e.AttachmentCount = n
		}
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return err
	}

	type todoAgg struct {
		total   int
		settled int
	}
	todoByEntry := map[int64]todoAgg{}
	lrows, err := s.DB.QueryContext(ctx, `SELECT entry_id, COUNT(1),
		COALESCE(SUM(CASE WHEN settled_at IS NOT NULL THEN 1 ELSE 0 END), 0)
		FROM finance_entry_todo_links WHERE entry_id IN (`+in+`) GROUP BY entry_id`, ids...)
	if err != nil {
		return err
	}
	for lrows.Next() {
		var eid int64
		var agg todoAgg
		if err := lrows.Scan(&eid, &agg.total, &agg.settled); err != nil {
			lrows.Close()
			return err
		}
		todoByEntry[eid] = agg
	}
	lrows.Close()
	if err := lrows.Err(); err != nil {
		return err
	}

	targetAgg := map[int64]int64{}
	xrows, err := s.DB.QueryContext(ctx, `SELECT target_entry_id, COALESCE(SUM(amount_cents), 0)
		FROM finance_exchange_links WHERE target_entry_id IN (`+in+`) GROUP BY target_entry_id`, ids...)
	if err != nil {
		return err
	}
	for xrows.Next() {
		var eid, settled int64
		if err := xrows.Scan(&eid, &settled); err != nil {
			xrows.Close()
			return err
		}
		targetAgg[eid] = settled
	}
	xrows.Close()
	if err := xrows.Err(); err != nil {
		return err
	}
	sourceLinked := map[int64]bool{}
	srows, err := s.DB.QueryContext(ctx, `SELECT source_entry_id FROM finance_exchange_links WHERE source_entry_id IN (`+in+`)`, ids...)
	if err != nil {
		return err
	}
	for srows.Next() {
		var sid int64
		if err := srows.Scan(&sid); err != nil {
			srows.Close()
			return err
		}
		sourceLinked[sid] = true
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return err
	}

	for _, e := range entries {
		agg := todoByEntry[e.ID]
		e.TodoTotalCount = agg.total
		e.TodoSettledCount = agg.settled
		switch {
		case e.ManualSettledAt != nil:
			e.SettleState = "settled"
		case agg.total == 0:
			e.SettleState = ""
		case agg.settled >= agg.total:
			e.SettleState = "settled"
		case agg.settled > 0:
			e.SettleState = "partial"
		default:
			e.SettleState = "unsettled"
		}
		if finance.IsExchangeTarget(e.Domain, e.Direction) {
			settled := targetAgg[e.ID]
			manual := e.ManualSettledAt != nil
			if manual {
				settled = e.AmountCents
			}
			e.SettledCents = settled
			e.OutstandingCents = e.AmountCents - settled
			if e.OutstandingCents < 0 {
				e.OutstandingCents = 0
			}
			e.ExchangeState = finance.ExchangeState(e.AmountCents, settled, manual)
		} else if finance.IsExchangeSource(e.Domain, e.Direction) {
			if sourceLinked[e.ID] {
				e.ExchangeState = "settled"
			} else {
				e.ExchangeState = "unsettled"
			}
		}
	}
	return nil
}

// CreateFinanceEntry 创建账目、标签、存入关联并写审计。
func (s *Store) CreateFinanceEntry(ctx context.Context, e *model.FinanceEntry, tags []string, allocs []model.FinanceSavingsAlloc, actor *model.User, audit *AuditEntry) (int64, error) {
	if e.Source == "" {
		e.Source = "manual"
	}
	if e.BookType == "personal" && e.OwnerUserID == nil {
		owner := e.CreatedBy
		e.OwnerUserID = &owner
	}
	var id int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		if e.Domain == "loan" || e.Domain == "favor" {
			var count int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE domain IN ('loan','favor')`).Scan(&count); err != nil {
				return err
			}
			if count >= finance.MaxExchange {
				return ErrQuotaExceeded
			}
		}
		now := time.Now().Unix()
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_entries
			(book_type, owner_user_id, created_by, domain, direction, stance, category_id, amount_cents, refund_cents, refund_date,
			entry_date, entry_time, payment_method, beneficiary_user_id, merchant, note, festival_key, object_type, object_id,
			favor_reason, source, recurring_template_id, recurring_period_key, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.BookType, nid(e.OwnerUserID), e.CreatedBy, e.Domain, e.Direction, ps2(e.Stance), nid(e.CategoryID),
			e.AmountCents, e.RefundCents, ps2(e.RefundDate), e.EntryDate, ps2(e.EntryTime), ps2(e.PaymentMethod),
			nid(e.BeneficiaryUserID), ps2(e.Merchant), ps2(e.Note), ps2(e.FestivalKey), ps2(e.ObjectType), nid(e.ObjectID),
			ps2(e.FavorReason), e.Source, nid(e.RecurringTemplateID), ps2(e.RecurringPeriodKey), now, now)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		id, err = res.LastInsertId()
		if err != nil {
			return err
		}
		e.ID = id
		if err := replaceEntryTagsTx(ctx, tx, id, tags); err != nil {
			return err
		}
		if err := createSavingsDepositsTx(ctx, tx, e, allocs, actor); err != nil {
			return err
		}
		if audit != nil {
			audit.TargetID = &id
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

func replaceEntryTagsTx(ctx context.Context, tx *sql.Tx, entryID int64, tags []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM finance_entry_tags WHERE entry_id = ?`, entryID); err != nil {
		return err
	}
	for _, tag := range tags {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO finance_entry_tags (entry_id, tag) VALUES (?, ?)`, entryID, tag); err != nil {
			return err
		}
	}
	return nil
}

// UpdateFinanceEntry 更新账目与标签；updateTemplateAmount 时同步模板金额。
func (s *Store) UpdateFinanceEntry(ctx context.Context, e *model.FinanceEntry, tags *[]string, updateTemplateAmount bool, audit *AuditEntry) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		now := time.Now().Unix()
		var deposited int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents),0) FROM finance_savings_deposits WHERE entry_id=?`, e.ID).Scan(&deposited); err != nil {
			return err
		}
		if deposited > e.AmountCents-e.RefundCents {
			return ErrValidation
		}
		if _, err := tx.ExecContext(ctx, `UPDATE finance_entries SET stance=?, category_id=?, amount_cents=?, refund_cents=?, refund_date=?,
			entry_date=?, entry_time=?, payment_method=?, beneficiary_user_id=?, merchant=?, note=?, festival_key=?,
			object_type=?, object_id=?, favor_reason=?, updated_at=? WHERE id=?`,
			ps2(e.Stance), nid(e.CategoryID), e.AmountCents, e.RefundCents, ps2(e.RefundDate),
			e.EntryDate, ps2(e.EntryTime), ps2(e.PaymentMethod), nid(e.BeneficiaryUserID), ps2(e.Merchant), ps2(e.Note), ps2(e.FestivalKey),
			ps2(e.ObjectType), nid(e.ObjectID), ps2(e.FavorReason), now, e.ID); err != nil {
			return err
		}
		if tags != nil {
			if err := replaceEntryTagsTx(ctx, tx, e.ID, *tags); err != nil {
				return err
			}
		}
		if updateTemplateAmount && e.RecurringTemplateID != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_recurring_templates SET amount_cents=?, updated_at=? WHERE id=?`,
				e.AmountCents, now, *e.RecurringTemplateID); err != nil {
				return err
			}
		}
		if audit != nil {
			if err := writeAuditEntry(ctx, tx, audit); err != nil {
				return err
			}
		}
		return nil
	})
}

// EntryDeleteResult 汇总删除账目时需要清理的文件与受影响任务。
type EntryDeleteResult struct {
	StorageKeys    []string
	TaskMediaKeys  []string
	DeletedTaskIDs []int64
}

// DeleteFinanceEntry 删除账目并级联清理标签、勾清、存入关联、附件与未完成待办。
func (s *Store) DeleteFinanceEntry(ctx context.Context, id int64, actor *model.User, reasonCode, reasonText, requestID string, auditRequired bool) (*EntryDeleteResult, error) {
	row := s.DB.QueryRowContext(ctx, financeEntrySelect+` WHERE e.id = ?`, id)
	entry, err := scanFinanceEntry(row)
	if err != nil {
		return nil, err
	}
	if entry.BookType == "personal" && entry.OwnerUserID != nil && *entry.OwnerUserID != actor.ID && actor.Role != "admin" {
		return nil, ErrForbidden
	}
	if entry.BookType == "family" && entry.CreatedBy != actor.ID && actor.Role != "admin" {
		return nil, ErrForbidden
	}
	if auditRequired && strings.TrimSpace(reasonCode) == "" && strings.TrimSpace(reasonText) == "" {
		return nil, ErrValidation
	}
	result := &EntryDeleteResult{StorageKeys: []string{}, TaskMediaKeys: []string{}, DeletedTaskIDs: []int64{}}
	err = s.Tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT storage_key FROM finance_entry_attachments WHERE entry_id = ?`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var key string
			if err := rows.Scan(&key); err != nil {
				rows.Close()
				return err
			}
			result.StorageKeys = append(result.StorageKeys, key)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		lrows, err := tx.QueryContext(ctx, `SELECT l.task_id, COALESCE(t.status, '') FROM finance_entry_todo_links l
			LEFT JOIN tasks t ON t.id = l.task_id WHERE l.entry_id = ?`, id)
		if err != nil {
			return err
		}
		type linkTask struct {
			taskID int64
			status string
		}
		links := make([]linkTask, 0)
		for lrows.Next() {
			var lt linkTask
			if err := lrows.Scan(&lt.taskID, &lt.status); err != nil {
				lrows.Close()
				return err
			}
			links = append(links, lt)
		}
		lrows.Close()
		if err := lrows.Err(); err != nil {
			return err
		}
		for _, lt := range links {
			if lt.status == "completed" {
				if _, err := tx.ExecContext(ctx, `DELETE FROM finance_entry_todo_links WHERE entry_id = ? AND task_id = ?`, id, lt.taskID); err != nil {
					return err
				}
				continue
			}
			mrows, err := tx.QueryContext(ctx, `SELECT storage_key FROM task_media WHERE task_id = ?`, lt.taskID)
			if err != nil {
				return err
			}
			for mrows.Next() {
				var key string
				if err := mrows.Scan(&key); err != nil {
					mrows.Close()
					return err
				}
				result.TaskMediaKeys = append(result.TaskMediaKeys, key)
			}
			mrows.Close()
			if err := mrows.Err(); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM reminders WHERE source_type='task' AND source_id=?`, lt.taskID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, lt.taskID); err != nil {
				return err
			}
			result.DeletedTaskIDs = append(result.DeletedTaskIDs, lt.taskID)
		}
		if entry.Source == "recurring" && entry.RecurringTemplateID != nil && entry.RecurringPeriodKey != nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_recurring_skips (template_id, period_key, skipped_at, skipped_by, reason)
				VALUES (?, ?, ?, ?, 'user_delete') ON CONFLICT(template_id, period_key) DO NOTHING`,
				*entry.RecurringTemplateID, *entry.RecurringPeriodKey, time.Now().Unix(), actor.ID); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM finance_entries WHERE id = ?`, id); err != nil {
			return err
		}
		summary := fmt.Sprintf("删除账目 #%d（%s %s）", id, entry.CategoryName, finance.FormatYuanDisplay(entry.AmountCents))
		meta := map[string]any{
			"bookType": entry.BookType, "domain": entry.Domain, "direction": entry.Direction,
			"amountCents": entry.AmountCents, "entryDate": entry.EntryDate, "reasonCode": reasonCode, "reasonText": reasonText,
		}
		audit := &AuditEntry{
			ActorID: &actor.ID, Action: "finance.entry.delete", TargetType: "finance_entry", TargetID: &id,
			Summary: summary, Metadata: meta, RequestID: requestID,
		}
		return writeAuditEntry(ctx, tx, audit)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// FinanceEntryFilter 是明细流与导出共用的筛选条件。
type FinanceEntryFilter struct {
	ViewerID        int64
	IsAdmin         bool
	Book            string
	Domain          string
	Direction       string
	CategoryID      int64
	CategoryIDs     []int64
	MemberID        int64
	MemberBy        string
	Tag             string
	PaymentMethod   string
	AmountCents     int64
	MinAmountCents  int64
	MaxAmountCents  int64
	ObjectType      string
	ObjectID        int64
	Festival        string
	From            string
	To              string
	Keyword         string
	CursorDate      string
	CursorID        int64
	Limit           int
	ExcludeTransfer bool
	OnlyDir         string
}

// ListFinanceEntries 按权限与筛选条件返回账目列表与下一页游标。
func (s *Store) ListFinanceEntries(ctx context.Context, f FinanceEntryFilter) ([]model.FinanceEntry, string, error) {
	clause, args := entryWhere(f)
	where := []string{clause}
	limit := f.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	args = append(args, limit+1)
	query := financeEntrySelect + ` WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY e.entry_date DESC, e.id DESC LIMIT ?`
	_ = query
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]model.FinanceEntry, 0)
	for rows.Next() {
		e, err := scanFinanceEntry(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, *e)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	nextCursor := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		nextCursor = base64.StdEncoding.EncodeToString([]byte(last.EntryDate + "|" + strconv.FormatInt(last.ID, 10)))
	}
	ptrs := make([]*model.FinanceEntry, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	if err := s.loadEntryExtras(ctx, ptrs); err != nil {
		return nil, "", err
	}
	return out, nextCursor, nil
}

func entryWhere(f FinanceEntryFilter) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	switch f.Book {
	case "family":
		where = append(where, "e.book_type = 'family'")
	case "mine":
		where = append(where, "e.book_type = 'personal' AND e.owner_user_id = ?")
		args = append(args, f.ViewerID)
	case "household_all":
		// 家庭汇总口径：家庭账本 + 全部成员个人账本，调用方负责权限校验。
	default:
		if !f.IsAdmin {
			where = append(where, `(e.book_type = 'family' OR (e.book_type = 'personal' AND e.owner_user_id = ?)
				OR EXISTS (SELECT 1 FROM finance_entry_todo_links fl WHERE fl.entry_id = e.id AND fl.member_user_id = ?))`)
			args = append(args, f.ViewerID, f.ViewerID)
		}
	}
	if f.Domain != "" && f.Domain != "all" {
		domains := make([]string, 0, 3)
		for _, d := range strings.Split(f.Domain, ",") {
			if d = strings.TrimSpace(d); d != "" {
				domains = append(domains, d)
			}
		}
		if len(domains) == 1 {
			where = append(where, "e.domain = ?")
			args = append(args, domains[0])
		} else if len(domains) > 1 {
			where = append(where, "e.domain IN ("+strings.TrimSuffix(strings.Repeat("?,", len(domains)), ",")+")")
			for _, d := range domains {
				args = append(args, d)
			}
		}
	}
	if f.Direction != "" {
		where = append(where, "e.direction = ?")
		args = append(args, f.Direction)
	}
	if f.OnlyDir != "" {
		where = append(where, "e.direction = ?")
		args = append(args, f.OnlyDir)
	}
	if f.ExcludeTransfer {
		where = append(where, "e.direction <> 'transfer'")
	}
	if len(f.CategoryIDs) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(f.CategoryIDs)), ",")
		where = append(where, "(e.category_id IN ("+ph+") OR e.category_id IN (SELECT id FROM finance_categories WHERE parent_id IN ("+ph+")))")
		for _, id := range f.CategoryIDs {
			args = append(args, id)
		}
		for _, id := range f.CategoryIDs {
			args = append(args, id)
		}
	} else if f.CategoryID > 0 {
		where = append(where, "(e.category_id = ? OR e.category_id IN (SELECT id FROM finance_categories WHERE parent_id = ?))")
		args = append(args, f.CategoryID, f.CategoryID)
	}
	if f.MemberID > 0 {
		if f.MemberBy == "beneficiary" {
			where = append(where, "e.beneficiary_user_id = ?")
			args = append(args, f.MemberID)
		} else if f.MemberBy == "creator" {
			where = append(where, "(e.created_by = ? OR (e.book_type = 'personal' AND e.owner_user_id = ?))")
			args = append(args, f.MemberID, f.MemberID)
		} else {
			where = append(where, "(e.beneficiary_user_id = ? OR e.created_by = ? OR (e.book_type = 'personal' AND e.owner_user_id = ?))")
			args = append(args, f.MemberID, f.MemberID, f.MemberID)
		}
	}
	if f.Tag != "" {
		where = append(where, "EXISTS (SELECT 1 FROM finance_entry_tags ft WHERE ft.entry_id = e.id AND ft.tag = ?)")
		args = append(args, f.Tag)
	}
	if f.PaymentMethod != "" {
		where = append(where, "e.payment_method = ?")
		args = append(args, f.PaymentMethod)
	}
	if f.AmountCents > 0 {
		where = append(where, "e.amount_cents = ?")
		args = append(args, f.AmountCents)
	}
	if f.MinAmountCents > 0 {
		where = append(where, "e.amount_cents >= ?")
		args = append(args, f.MinAmountCents)
	}
	if f.MaxAmountCents > 0 {
		where = append(where, "e.amount_cents <= ?")
		args = append(args, f.MaxAmountCents)
	}
	if f.ObjectType != "" && f.ObjectID > 0 {
		where = append(where, "e.object_type = ? AND e.object_id = ?")
		args = append(args, f.ObjectType, f.ObjectID)
	}
	if f.Festival != "" {
		where = append(where, "e.festival_key = ?")
		args = append(args, f.Festival)
	}
	if f.From != "" {
		where = append(where, "e.entry_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "e.entry_date <= ?")
		args = append(args, f.To)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		where = append(where, `(e.merchant LIKE ? OR e.note LIKE ? OR e.favor_reason LIKE ?
			OR COALESCE(c.name, '') LIKE ? OR COALESCE(pc.name, '') LIKE ?
			OR EXISTS (SELECT 1 FROM finance_entry_tags ft WHERE ft.entry_id = e.id AND ft.tag LIKE ?)
			OR COALESCE(CASE e.object_type WHEN 'user' THEN (SELECT display_name FROM users u WHERE u.id = e.object_id)
				WHEN 'contact' THEN (SELECT ct.name FROM contacts ct WHERE ct.id = e.object_id) END, '') LIKE ?)`)
		args = append(args, like, like, like, like, like, like, like)
	}
	if f.CursorDate != "" {
		where = append(where, "(e.entry_date < ? OR (e.entry_date = ? AND e.id < ?))")
		args = append(args, f.CursorDate, f.CursorDate, f.CursorID)
	}
	return strings.Join(where, " AND "), args
}

// ListFinanceEntriesAll 返回用于统计/日历/导出的一次性查询结果（默认上限 20000 条）。
func (s *Store) ListFinanceEntriesAll(ctx context.Context, f FinanceEntryFilter, max int) ([]model.FinanceEntry, error) {
	if max <= 0 {
		max = 20000
	}
	clause, args := entryWhere(f)
	args = append(args, max)
	rows, err := s.DB.QueryContext(ctx, financeEntrySelect+` WHERE `+clause+` ORDER BY e.entry_date DESC, e.id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceEntry, 0)
	for rows.Next() {
		e, err := scanFinanceEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ptrs := make([]*model.FinanceEntry, len(out))
	for i := range out {
		ptrs[i] = &out[i]
	}
	if err := s.loadEntryExtras(ctx, ptrs); err != nil {
		return nil, err
	}
	return out, nil
}

// DecodeEntryCursor 解析明细流游标。
func DecodeEntryCursor(raw string) (string, int64) {
	if raw == "" {
		return "", 0
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", 0
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return "", 0
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", 0
	}
	return parts[0], id
}

// ListFinanceTags 返回当前用户可读账目的标签与使用次数。
func (s *Store) ListFinanceTags(ctx context.Context, viewerID int64, isAdmin bool) ([]model.FinanceTag, error) {
	where := ""
	args := []any{}
	if !isAdmin {
		where = ` WHERE e.book_type = 'family' OR (e.book_type = 'personal' AND e.owner_user_id = ?)
			OR EXISTS (SELECT 1 FROM finance_entry_todo_links fl WHERE fl.entry_id = e.id AND fl.member_user_id = ?)`
		args = append(args, viewerID, viewerID)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT ft.tag, COUNT(1) FROM finance_entry_tags ft
		JOIN finance_entries e ON e.id = ft.entry_id`+where+` GROUP BY ft.tag ORDER BY COUNT(1) DESC, ft.tag LIMIT 100`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.FinanceTag, 0)
	for rows.Next() {
		var t model.FinanceTag
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ValidateExchangeObject 校验往来对象有效性，返回对象名称。
func (s *Store) ValidateExchangeObject(ctx context.Context, objType string, objID int64, allowDisabled bool) (string, error) {
	switch objType {
	case "user":
		var name, status string
		if err := s.DB.QueryRowContext(ctx, `SELECT display_name, status FROM users WHERE id = ?`, objID).Scan(&name, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", ErrValidation
			}
			return "", err
		}
		if status != "active" && !allowDisabled {
			return "", ErrValidation
		}
		return name, nil
	case "contact":
		var name, scope string
		var deleted sql.NullInt64
		if err := s.DB.QueryRowContext(ctx, `SELECT name, owner_scope, deleted_at FROM contacts WHERE id = ?`, objID).Scan(&name, &scope, &deleted); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", ErrValidation
			}
			return "", err
		}
		if deleted.Valid || scope != "household" {
			return "", ErrValidation
		}
		return name, nil
	default:
		return "", ErrValidation
	}
}

// FestivalEnabledInMonth 检查某年某月某节日预算是否启用。
func (s *Store) FestivalEnabledInMonth(ctx context.Context, year, month int, key string) (bool, error) {
	var enabled int
	err := s.DB.QueryRowContext(ctx, `SELECT enabled FROM finance_budget_month_festivals WHERE year=? AND month=? AND festival_key=?`,
		year, month, key).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return enabled != 0, nil
}
