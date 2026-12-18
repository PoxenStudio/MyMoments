package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

type exchangeEntryRow struct {
	ID         int64
	Domain     string
	Direction  string
	Stance     *string
	ObjectType string
	ObjectID   int64
	Amount     int64
	Refund     int64
}

func loadExchangeEntryTx(ctx context.Context, tx *sql.Tx, id int64) (*exchangeEntryRow, error) {
	var r exchangeEntryRow
	var stance, objType sql.NullString
	var objID sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT id, domain, direction, stance, object_type, object_id, amount_cents, refund_cents
		FROM finance_entries WHERE id = ?`, id).Scan(&r.ID, &r.Domain, &r.Direction, &stance, &objType, &objID, &r.Amount, &r.Refund)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Stance = ps(stance)
	r.ObjectType = objType.String
	r.ObjectID = objID.Int64
	return &r, nil
}

// CreateExchangeLinks 将还记录勾清到目标记录，金额超过剩余时按剩余核销。
func (s *Store) CreateExchangeLinks(ctx context.Context, targetID int64, sourceIDs []int64, actor *model.User, requestID string) ([]string, error) {
	warnings := make([]string, 0)
	if len(sourceIDs) == 0 {
		return warnings, ErrValidation
	}
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		target, err := loadExchangeEntryTx(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if !finance.IsExchangeTarget(target.Domain, target.Direction) {
			return ErrValidation
		}
		var settled int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents),0) FROM finance_exchange_links WHERE target_entry_id=?`, targetID).Scan(&settled); err != nil {
			return err
		}
		remaining := target.Amount - target.Refund - settled
		if remaining <= 0 {
			return ErrAlreadySettled
		}
		targetParty := finance.ExchangeTarget{
			ID: target.ID, Domain: target.Domain, Direction: target.Direction, Stance: target.Stance,
			ObjectType: target.ObjectType, ObjectID: target.ObjectID, AmountCents: target.Amount,
		}
		sources := make([]finance.ExchangeSource, 0, len(sourceIDs))
		sourceParties := map[int64]finance.ExchangeTarget{}
		seen := map[int64]bool{}
		for _, sid := range sourceIDs {
			if sid == targetID || seen[sid] {
				continue
			}
			seen[sid] = true
			src, err := loadExchangeEntryTx(ctx, tx, sid)
			if err != nil {
				return err
			}
			if !finance.IsExchangeSource(src.Domain, src.Direction) {
				return ErrValidation
			}
			linked := false
			var one int
			err = tx.QueryRowContext(ctx, `SELECT 1 FROM finance_exchange_links WHERE source_entry_id=?`, sid).Scan(&one)
			if err == nil {
				linked = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			srcParty := finance.ExchangeTarget{
				ID: src.ID, Domain: src.Domain, Direction: src.Direction, Stance: src.Stance,
				ObjectType: src.ObjectType, ObjectID: src.ObjectID, AmountCents: src.Amount,
			}
			if !finance.SameExchangeParty(targetParty, srcParty) {
				return ErrValidation
			}
			sourceParties[sid] = srcParty
			sources = append(sources, finance.ExchangeSource{
				ID: src.ID, Domain: src.Domain, Direction: src.Direction, Stance: src.Stance,
				ObjectType: src.ObjectType, ObjectID: src.ObjectID, AmountCents: src.Amount, Linked: linked,
			})
		}
		if len(sources) == 0 {
			return ErrValidation
		}
		plans, err := finance.PlanSettlement(remaining, sources)
		if err != nil {
			if strings.Contains(err.Error(), "已勾清") {
				return ErrAlreadySettled
			}
			return ErrValidation
		}
		now := time.Now().Unix()
		linksMeta := make([]map[string]any, 0, len(plans))
		for _, p := range plans {
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_exchange_links
				(target_entry_id, source_entry_id, amount_cents, is_manual, created_by, created_at)
				VALUES (?, ?, ?, 0, ?, ?)`, targetID, p.SourceID, p.AmountCents, actor.ID, now); err != nil {
				if strings.Contains(err.Error(), "UNIQUE") {
					return ErrAlreadySettled
				}
				return err
			}
			if p.Capped {
				warnings = append(warnings, "还金额高于待勾清金额，本次按剩余金额勾清")
			}
			linksMeta = append(linksMeta, map[string]any{"sourceEntryId": p.SourceID, "amountCents": p.AmountCents, "capped": p.Capped})
		}
		return writeAuditEntry(ctx, tx, &AuditEntry{
			ActorID: &actor.ID, Action: "finance.exchange.settle", TargetType: "finance_entry", TargetID: &targetID,
			Summary: fmt.Sprintf("勾清往来记录 #%d", targetID), Metadata: map[string]any{"links": linksMeta}, RequestID: requestID,
		})
	})
	return warnings, err
}

// ClearExchangeLinks 清除目标的勾清关联（含手动整体结清）。
func (s *Store) ClearExchangeLinks(ctx context.Context, targetID int64, sourceIDs []int64, actor *model.User, requestID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := loadExchangeEntryTx(ctx, tx, targetID); err != nil {
			return err
		}
		where := []string{"target_entry_id = ?"}
		args := []any{targetID}
		if len(sourceIDs) > 0 {
			ph := make([]string, 0, len(sourceIDs))
			for _, sid := range sourceIDs {
				ph = append(ph, "?")
				args = append(args, sid)
			}
			where = append(where, "source_entry_id IN ("+strings.Join(ph, ",")+")")
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, COALESCE(source_entry_id, 0), amount_cents, is_manual FROM finance_exchange_links WHERE `+strings.Join(where, " AND "), args...)
		if err != nil {
			return err
		}
		type removedLink struct {
			id       int64
			sourceID int64
			amount   int64
			manual   int
		}
		removed := make([]removedLink, 0)
		for rows.Next() {
			var l removedLink
			if err := rows.Scan(&l.id, &l.sourceID, &l.amount, &l.manual); err != nil {
				rows.Close()
				return err
			}
			removed = append(removed, l)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM finance_exchange_links WHERE `+strings.Join(where, " AND "), args...); err != nil {
			return err
		}
		if len(sourceIDs) == 0 {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_entries SET manual_settled_at=NULL, manual_settled_by=NULL, updated_at=? WHERE id=?`, time.Now().Unix(), targetID); err != nil {
				return err
			}
		}
		meta := make([]map[string]any, 0, len(removed))
		for _, l := range removed {
			meta = append(meta, map[string]any{"sourceEntryId": l.sourceID, "amountCents": l.amount, "manual": l.manual != 0})
		}
		return writeAuditEntry(ctx, tx, &AuditEntry{
			ActorID: &actor.ID, Action: "finance.exchange.clear", TargetType: "finance_entry", TargetID: &targetID,
			Summary: fmt.Sprintf("清除往来勾清 #%d", targetID), Metadata: map[string]any{"removed": meta}, RequestID: requestID,
		})
	})
}

// LoanYearStats 返回某年借出、收回、借入、归还合计。
func (s *Store) LoanYearStats(ctx context.Context, year int) (map[string]int64, error) {
	from := fmt.Sprintf("%04d-01-01", year)
	to := fmt.Sprintf("%04d-12-31", year)
	out := map[string]int64{"lent": 0, "collected": 0, "borrowed": 0, "repaid": 0}
	rows, err := s.DB.QueryContext(ctx, `SELECT direction, stance, COALESCE(SUM(amount_cents), 0) FROM finance_entries
		WHERE domain='loan' AND entry_date BETWEEN ? AND ? GROUP BY direction, stance`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var dir string
		var stance sql.NullString
		var sum int64
		if err := rows.Scan(&dir, &stance, &sum); err != nil {
			return nil, err
		}
		switch dir + ":" + stance.String {
		case "borrow:receivable":
			out["lent"] += sum
		case "return:receivable":
			out["collected"] += sum
		case "borrow:payable":
			out["borrowed"] += sum
		case "return:payable":
			out["repaid"] += sum
		}
	}
	return out, rows.Err()
}

// GetExchangeSettleTimes 返回各往来记录最近勾清时间（目标取关联时间，来源取关联时间）。
func (s *Store) GetExchangeSettleTimes(ctx context.Context, entryIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(entryIDs) == 0 {
		return out, nil
	}
	ph := make([]string, 0, len(entryIDs))
	args := make([]any, 0, len(entryIDs)*2)
	for _, id := range entryIDs {
		ph = append(ph, "?")
		args = append(args, id, id)
	}
	marks := strings.Join(ph, ",")
	rows, err := s.DB.QueryContext(ctx, `SELECT target_entry_id, COALESCE(source_entry_id, 0), created_at FROM finance_exchange_links
		WHERE target_entry_id IN (`+marks+`) OR source_entry_id IN (`+marks+`)`, append(args, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var targetID, sourceID, ts int64
		if err := rows.Scan(&targetID, &sourceID, &ts); err != nil {
			return nil, err
		}
		if ts > out[targetID] {
			out[targetID] = ts
		}
		if sourceID > 0 && ts > out[sourceID] {
			out[sourceID] = ts
		}
	}
	return out, rows.Err()
}

// ExchangeObject 是往来对象选择项。
type ExchangeObject struct {
	Type            string  `json:"type"`
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	Detail          *string `json:"detail,omitempty"`
	SameNameContact bool    `json:"sameNameContact,omitempty"`
}

// SearchExchangeObjects 返回可选往来对象：家庭成员在前，联系人按家庭可见且未删除。
func (s *Store) SearchExchangeObjects(ctx context.Context, q string) ([]ExchangeObject, []ExchangeObject, error) {
	like := "%" + strings.TrimSpace(q) + "%"
	users := make([]ExchangeObject, 0)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, display_name, relation FROM users
		WHERE status='active' AND (?='' OR display_name LIKE ?) ORDER BY sort_order, id LIMIT 50`, strings.TrimSpace(q), like)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var o ExchangeObject
		var relation sql.NullString
		if err := rows.Scan(&o.ID, &o.Name, &relation); err != nil {
			rows.Close()
			return nil, nil, err
		}
		o.Type = "user"
		if relation.Valid {
			o.Detail = &relation.String
		}
		users = append(users, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	contacts := make([]ExchangeObject, 0)
	crows, err := s.DB.QueryContext(ctx, `SELECT id, name, organization FROM contacts
		WHERE owner_scope='household' AND deleted_at IS NULL AND (?='' OR name LIKE ?) ORDER BY name, id LIMIT 50`, strings.TrimSpace(q), like)
	if err != nil {
		return nil, nil, err
	}
	contactNames := map[string]bool{}
	for crows.Next() {
		var o ExchangeObject
		var org sql.NullString
		if err := crows.Scan(&o.ID, &o.Name, &org); err != nil {
			crows.Close()
			return nil, nil, err
		}
		o.Type = "contact"
		if org.Valid {
			o.Detail = &org.String
		}
		contactNames[o.Name] = true
		contacts = append(contacts, o)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return nil, nil, err
	}
	for i := range users {
		if contactNames[users[i].Name] {
			users[i].SameNameContact = true
		}
	}
	return users, contacts, nil
}

// ExchangeFilter 是往来台账筛选条件。
type ExchangeFilter struct {
	Domain     string
	ObjectType string
	ObjectID   int64
	Status     string
	From       string
	To         string
}

// ExchangePartySummary 返回某对象的往来汇总。
func (s *Store) ExchangePartySummary(ctx context.Context, objectType string, objectID int64, f ExchangeFilter) (*model.FinancePartySummary, error) {
	list, err := s.ExchangeSummaries(ctx, ExchangeFilter{Domain: f.Domain, ObjectType: objectType, ObjectID: objectID, Status: f.Status, From: f.From, To: f.To})
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].ObjectType == objectType && list[i].ObjectID == objectID {
			return &list[i], nil
		}
	}
	name, status := s.exchangeObjectLabel(ctx, objectType, objectID)
	return &model.FinancePartySummary{
		ObjectType: objectType, ObjectID: objectID, ObjectName: name, ObjectStatus: status,
		Records: []model.FinanceEntry{},
	}, nil
}

func (s *Store) exchangeObjectLabel(ctx context.Context, objectType string, objectID int64) (string, string) {
	if objectType == "user" {
		var name, status string
		if err := s.DB.QueryRowContext(ctx, `SELECT display_name, status FROM users WHERE id=?`, objectID).Scan(&name, &status); err != nil {
			return "", ""
		}
		if status != "active" {
			return name, "disabled"
		}
		return name, "active"
	}
	if objectType == "contact" {
		var name string
		var deleted sql.NullInt64
		if err := s.DB.QueryRowContext(ctx, `SELECT name, deleted_at FROM contacts WHERE id=?`, objectID).Scan(&name, &deleted); err != nil {
			return "", ""
		}
		if deleted.Valid {
			return name, "deleted"
		}
		return name, "active"
	}
	return "", ""
}

// ExchangeSummaries 返回往来台账按对象的汇总列表。
func (s *Store) ExchangeSummaries(ctx context.Context, f ExchangeFilter) ([]model.FinancePartySummary, error) {
	where := []string{"e.domain IN ('loan','favor')"}
	args := []any{}
	if f.Domain == "loan" || f.Domain == "favor" {
		where = append(where, "e.domain = ?")
		args = append(args, f.Domain)
	}
	if f.ObjectType != "" && f.ObjectID > 0 {
		where = append(where, "e.object_type = ? AND e.object_id = ?")
		args = append(args, f.ObjectType, f.ObjectID)
	}
	if f.From != "" {
		where = append(where, "e.entry_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "e.entry_date <= ?")
		args = append(args, f.To)
	}
	rows, err := s.DB.QueryContext(ctx, financeEntrySelect+` WHERE `+strings.Join(where, " AND ")+` ORDER BY e.entry_date DESC, e.id DESC LIMIT 2500`, args...)
	if err != nil {
		return nil, err
	}
	entries := make([]*model.FinanceEntry, 0)
	for rows.Next() {
		e, err := scanFinanceEntry(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		entries = append(entries, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadEntryExtras(ctx, entries); err != nil {
		return nil, err
	}
	type partyKey struct {
		objType string
		objID   int64
	}
	order := make([]partyKey, 0)
	parties := map[partyKey]*model.FinancePartySummary{}
	for _, e := range entries {
		state := e.ExchangeState
		if f.Status == "unsettled" && state == "settled" {
			continue
		}
		if f.Status == "settled" && state != "settled" {
			continue
		}
		if e.ObjectType == nil || e.ObjectID == nil {
			continue
		}
		key := partyKey{*e.ObjectType, *e.ObjectID}
		p := parties[key]
		if p == nil {
			p = &model.FinancePartySummary{
				ObjectType: key.objType, ObjectID: key.objID, ObjectName: e.ObjectName, ObjectStatus: e.ObjectStatus,
				Records: []model.FinanceEntry{},
			}
			parties[key] = p
			order = append(order, key)
		}
		p.HasRecords = true
		p.Records = append(p.Records, *e)
		if e.ExchangeState == "settled" {
			p.SettledCount++
			continue
		}
		if e.ExchangeState == "unsettled" || e.ExchangeState == "partial" {
			if e.Domain == "loan" && e.Direction == "borrow" && e.Stance != nil {
				if *e.Stance == "receivable" {
					p.PendingReceivableCents += e.OutstandingCents
				} else {
					p.PendingPayableCents += e.OutstandingCents
				}
			} else if e.Domain == "favor" && e.Direction == "favor_in" {
				p.PendingFavorInCents += e.OutstandingCents
				p.PendingFavorCount++
			}
		}
	}
	out := make([]model.FinancePartySummary, 0, len(order))
	for _, k := range order {
		out = append(out, *parties[k])
	}
	return out, nil
}
