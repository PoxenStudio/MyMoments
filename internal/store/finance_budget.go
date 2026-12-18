package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

// BudgetSettingsInput 是保存预算设置的入参。
type BudgetSettingsInput struct {
	BaseBudgetCents     *int64
	Enabled             *bool
	RemindersEnabled    *bool
	FavorInStats        *bool
	ExcludedCategoryIDs *[]int64
	Festivals           []BudgetFestivalInput
}

// BudgetFestivalInput 是节日默认设置入参。
type BudgetFestivalInput struct {
	Key                string `json:"key"`
	Enabled            *bool  `json:"enabled"`
	DefaultAmountCents *int64 `json:"defaultAmountCents"`
}

// BudgetMonthInput 是逐月调整入参。
type BudgetMonthInput struct {
	BaseCents    *int64
	Festivals    []BudgetMonthFestivalInput
	Scope        string
	CopyPrevious bool
}

// BudgetMonthFestivalInput 是月份节日调整项。
type BudgetMonthFestivalInput struct {
	Key         string `json:"key"`
	Enabled     *bool  `json:"enabled"`
	AmountCents *int64 `json:"amountCents"`
}

// EnsureBudgetYear 物化指定年份的 12 个月快照与节日明细（幂等）。
func (s *Store) EnsureBudgetYear(ctx context.Context, year int, actorID *int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		return ensureBudgetYearTx(ctx, tx, year, actorID)
	})
}

func ensureBudgetYearTx(ctx context.Context, tx *sql.Tx, year int, actorID *int64) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_budget_months WHERE year = ?`, year).Scan(&exists); err != nil {
		return err
	}
	if exists >= 12 {
		return nil
	}
	var base int64
	if err := tx.QueryRowContext(ctx, `SELECT base_budget_cents FROM finance_budget_settings WHERE id = 1`).Scan(&base); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			base = 0
		} else {
			return err
		}
	}
	now := time.Now().Unix()
	for m := 1; m <= 12; m++ {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO finance_budget_months (year, month, base_cents, updated_by, updated_at)
			VALUES (?, ?, ?, ?, ?)`, year, m, base, nid(actorID), now); err != nil {
			return err
		}
	}
	type festRow struct {
		key     string
		enabled int
		amount  int64
	}
	rows, err := tx.QueryContext(ctx, `SELECT festival_key, enabled, default_amount_cents FROM finance_budget_festival_settings`)
	if err != nil {
		return err
	}
	fests := make([]festRow, 0)
	for rows.Next() {
		var f festRow
		if err := rows.Scan(&f.key, &f.enabled, &f.amount); err != nil {
			rows.Close()
			return err
		}
		fests = append(fests, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, f := range fests {
		month, err := finance.FestivalMonth(year, f.key)
		if err != nil || month <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO finance_budget_month_festivals
			(year, month, festival_key, enabled, amount_cents, updated_by, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			year, month, f.key, f.enabled, f.amount, nid(actorID), now); err != nil {
			return err
		}
	}
	return nil
}

// GetBudgetSettings 返回预算全局设置。
func (s *Store) GetBudgetSettings(ctx context.Context) (*model.FinanceBudgetSettings, error) {
	out := &model.FinanceBudgetSettings{Festivals: []model.FinanceBudgetFestivalSetting{}, ExcludedCategoryIDs: []int64{}}
	var enabled, reminders, favorInStats int
	err := s.DB.QueryRowContext(ctx, `SELECT base_budget_cents, enabled, reminders_enabled, favor_in_stats FROM finance_budget_settings WHERE id = 1`).
		Scan(&out.BaseBudgetCents, &enabled, &reminders, &favorInStats)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	out.Enabled = enabled != 0
	out.RemindersEnabled = reminders != 0
	out.FavorInStats = favorInStats != 0
	rows, err := s.DB.QueryContext(ctx, `SELECT festival_key, enabled, default_amount_cents FROM finance_budget_festival_settings`)
	if err != nil {
		return nil, err
	}
	byKey := map[string]model.FinanceBudgetFestivalSetting{}
	for rows.Next() {
		var f model.FinanceBudgetFestivalSetting
		var en int
		if err := rows.Scan(&f.FestivalKey, &en, &f.DefaultAmountCents); err != nil {
			rows.Close()
			return nil, err
		}
		f.Enabled = en != 0
		if def, ok := finance.FestivalByKey(f.FestivalKey); ok {
			f.Name = def.Name
			f.IsLunar = def.IsLunar
		}
		byKey[f.FestivalKey] = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, def := range finance.Festivals {
		if f, ok := byKey[def.Key]; ok {
			out.Festivals = append(out.Festivals, f)
		} else {
			out.Festivals = append(out.Festivals, model.FinanceBudgetFestivalSetting{FestivalKey: def.Key, Name: def.Name, IsLunar: def.IsLunar, Enabled: def.DefaultEnabled})
		}
	}
	erows, err := s.DB.QueryContext(ctx, `SELECT category_id FROM finance_budget_excluded_categories ORDER BY category_id`)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var id int64
		if err := erows.Scan(&id); err != nil {
			erows.Close()
			return nil, err
		}
		out.ExcludedCategoryIDs = append(out.ExcludedCategoryIDs, id)
	}
	erows.Close()
	return out, erows.Err()
}

// PutBudgetSettings 保存预算设置；基准与节日默认值只影响当前及未来月份。
func (s *Store) PutBudgetSettings(ctx context.Context, in BudgetSettingsInput, actorID int64, requestID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		before, err := budgetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		now := time.Now().Unix()
		base := before.BaseBudgetCents
		if in.BaseBudgetCents != nil {
			base = *in.BaseBudgetCents
		}
		enabled := before.Enabled
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		reminders := before.RemindersEnabled
		if in.RemindersEnabled != nil {
			reminders = *in.RemindersEnabled
		}
		favorInStats := before.FavorInStats
		if in.FavorInStats != nil {
			favorInStats = *in.FavorInStats
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO finance_budget_settings (id, base_budget_cents, enabled, reminders_enabled, favor_in_stats, updated_by, updated_at)
			VALUES (1, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO UPDATE SET base_budget_cents=excluded.base_budget_cents, enabled=excluded.enabled,
			reminders_enabled=excluded.reminders_enabled, favor_in_stats=excluded.favor_in_stats, updated_by=excluded.updated_by, updated_at=excluded.updated_at`,
			base, boolInt(enabled), boolInt(reminders), boolInt(favorInStats), actorID, now); err != nil {
			return err
		}
		if in.ExcludedCategoryIDs != nil {
			if _, err := tx.ExecContext(ctx, `DELETE FROM finance_budget_excluded_categories`); err != nil {
				return err
			}
			for _, cid := range *in.ExcludedCategoryIDs {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO finance_budget_excluded_categories (category_id, created_by, created_at) VALUES (?, ?, ?)`, cid, actorID, now); err != nil {
					return err
				}
			}
		}
		for _, f := range in.Festivals {
			def, ok := finance.FestivalByKey(f.Key)
			if !ok {
				return ErrValidation
			}
			_ = def
			var curEnabled int
			var curAmount int64
			_ = tx.QueryRowContext(ctx, `SELECT enabled, default_amount_cents FROM finance_budget_festival_settings WHERE festival_key = ?`, f.Key).Scan(&curEnabled, &curAmount)
			if f.Enabled != nil {
				curEnabled = boolInt(*f.Enabled)
			}
			if f.DefaultAmountCents != nil {
				curAmount = *f.DefaultAmountCents
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_budget_festival_settings (festival_key, enabled, default_amount_cents, updated_by, updated_at)
				VALUES (?, ?, ?, ?, ?) ON CONFLICT(festival_key) DO UPDATE SET enabled=excluded.enabled, default_amount_cents=excluded.default_amount_cents,
				updated_by=excluded.updated_by, updated_at=excluded.updated_at`, f.Key, curEnabled, curAmount, actorID, now); err != nil {
				return err
			}
		}
		loc := financeLocation()
		nowT := time.Now().In(loc)
		curYear, curMonth := nowT.Year(), int(nowT.Month())
		if err := ensureBudgetYearTx(ctx, tx, curYear, &actorID); err != nil {
			return err
		}
		if in.BaseBudgetCents != nil {
			if _, err := tx.ExecContext(ctx, `UPDATE finance_budget_months SET base_cents=?, updated_by=?, updated_at=?
				WHERE year=? AND month>=?`, base, actorID, now, curYear, curMonth); err != nil {
				return err
			}
		}
		for _, f := range in.Festivals {
			month, err := finance.FestivalMonth(curYear, f.Key)
			if err != nil || month < curMonth {
				continue
			}
			var curEnabled int
			var curAmount int64
			if err := tx.QueryRowContext(ctx, `SELECT enabled, default_amount_cents FROM finance_budget_festival_settings WHERE festival_key = ?`, f.Key).Scan(&curEnabled, &curAmount); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_budget_month_festivals (year, month, festival_key, enabled, amount_cents, updated_by, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(year, month, festival_key) DO UPDATE SET enabled=excluded.enabled, amount_cents=excluded.amount_cents,
				updated_by=excluded.updated_by, updated_at=excluded.updated_at`, curYear, month, f.Key, curEnabled, curAmount, actorID, now); err != nil {
				return err
			}
		}
		after, err := budgetSettingsTx(ctx, tx)
		if err != nil {
			return err
		}
		return writeAuditEntry(ctx, tx, &AuditEntry{
			ActorID: &actorID, Action: "finance.budget.settings.update", TargetType: "finance_budget", TargetID: ptrInt64(1),
			Summary: "更新家庭预算设置", Metadata: map[string]any{"before": before, "after": after}, RequestID: requestID,
		})
	})
}

func ptrInt64(v int64) *int64 { return &v }

func budgetSettingsTx(ctx context.Context, tx *sql.Tx) (*model.FinanceBudgetSettings, error) {
	out := &model.FinanceBudgetSettings{ExcludedCategoryIDs: []int64{}}
	var enabled, reminders, favorInStats int
	if err := tx.QueryRowContext(ctx, `SELECT base_budget_cents, enabled, reminders_enabled, favor_in_stats FROM finance_budget_settings WHERE id = 1`).
		Scan(&out.BaseBudgetCents, &enabled, &reminders, &favorInStats); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	out.Enabled = enabled != 0
	out.RemindersEnabled = reminders != 0
	out.FavorInStats = favorInStats != 0
	rows, err := tx.QueryContext(ctx, `SELECT category_id FROM finance_budget_excluded_categories ORDER BY category_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out.ExcludedCategoryIDs = append(out.ExcludedCategoryIDs, id)
	}
	rows.Close()
	return out, rows.Err()
}

// GetBudgetYear 返回某年 12 个月的预算与已花快照。
func (s *Store) GetBudgetYear(ctx context.Context, year int, actorID *int64) ([]model.FinanceBudgetMonth, error) {
	if err := s.EnsureBudgetYear(ctx, year, actorID); err != nil {
		return nil, err
	}
	excluded := map[int64]bool{}
	erows, err := s.DB.QueryContext(ctx, `SELECT category_id FROM finance_budget_excluded_categories`)
	if err != nil {
		return nil, err
	}
	for erows.Next() {
		var id int64
		if err := erows.Scan(&id); err != nil {
			erows.Close()
			return nil, err
		}
		excluded[id] = true
	}
	erows.Close()

	out := make([]model.FinanceBudgetMonth, 12)
	monthIndex := map[int]*model.FinanceBudgetMonth{}
	rows, err := s.DB.QueryContext(ctx, `SELECT month, base_cents FROM finance_budget_months WHERE year = ? ORDER BY month`, year)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m int
		var base int64
		if err := rows.Scan(&m, &base); err != nil {
			rows.Close()
			return nil, err
		}
		if m >= 1 && m <= 12 {
			out[m-1] = model.FinanceBudgetMonth{Year: year, Month: m, BaseCents: base, Festivals: []model.FinanceBudgetMonthFestival{}}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Month == 0 {
			out[i] = model.FinanceBudgetMonth{Year: year, Month: i + 1, Festivals: []model.FinanceBudgetMonthFestival{}}
		}
		out[i].Festivals = []model.FinanceBudgetMonthFestival{}
		monthIndex[i+1] = &out[i]
	}
	frows, err := s.DB.QueryContext(ctx, `SELECT month, festival_key, enabled, amount_cents FROM finance_budget_month_festivals
		WHERE year = ? ORDER BY month, festival_key`, year)
	if err != nil {
		return nil, err
	}
	for frows.Next() {
		var m int
		var key string
		var enabled int
		var amount int64
		if err := frows.Scan(&m, &key, &enabled, &amount); err != nil {
			frows.Close()
			return nil, err
		}
		bm := monthIndex[m]
		if bm == nil {
			continue
		}
		f := model.FinanceBudgetMonthFestival{FestivalKey: key, Enabled: enabled != 0, AmountCents: amount}
		if def, ok := finance.FestivalByKey(key); ok {
			f.Name = def.Name
		}
		bm.Festivals = append(bm.Festivals, f)
	}
	frows.Close()
	if err := frows.Err(); err != nil {
		return nil, err
	}

	from := fmt.Sprintf("%04d-01-01", year)
	to := fmt.Sprintf("%04d-12-31", year)
	erows2, err := s.DB.QueryContext(ctx, `SELECT e.id, e.entry_date, e.refund_cents, e.refund_date, e.category_id, e.amount_cents, e.festival_key
		FROM finance_entries e WHERE e.book_type='family' AND e.domain='family' AND e.direction='expense'
		AND ((e.entry_date BETWEEN ? AND ?) OR (e.refund_cents > 0 AND COALESCE(e.refund_date, e.entry_date) BETWEEN ? AND ?))`,
		from, to, from, to)
	if err != nil {
		return nil, err
	}
	type festivalRef struct {
		month int
		key   string
	}
	festivalEnabled := map[festivalRef]bool{}
	for _, bm := range out {
		for _, f := range bm.Festivals {
			festivalEnabled[festivalRef{bm.Month, f.FestivalKey}] = f.Enabled
		}
	}
	findFestival := func(bm *model.FinanceBudgetMonth, key string) *model.FinanceBudgetMonthFestival {
		if bm == nil || key == "" {
			return nil
		}
		for i := range bm.Festivals {
			if bm.Festivals[i].FestivalKey == key && bm.Festivals[i].Enabled {
				return &bm.Festivals[i]
			}
		}
		return nil
	}
	for erows2.Next() {
		var id, amount, refund int64
		var entryDate string
		var refundDate, festKey sql.NullString
		var categoryID sql.NullInt64
		if err := erows2.Scan(&id, &entryDate, &refund, &refundDate, &categoryID, &amount, &festKey); err != nil {
			erows2.Close()
			return nil, err
		}
		if !categoryID.Valid || excluded[categoryID.Int64] {
			continue
		}
		ey, em, ok := finance.MonthOf(entryDate)
		if ok && ey == year && em >= 1 && em <= 12 {
			bm := monthIndex[em]
			key := festKey.String
			if fest := findFestival(bm, key); fest != nil {
				fest.SpentCents += amount
				bm.FestivalSpentCents += amount
			} else {
				bm.BaseSpentCents += amount
				if key != "" {
					bm.IgnoredFestivalMarks++
				}
			}
			bm.TotalSpentCents += amount
		}
		if refund > 0 {
			rdate := entryDate
			if refundDate.Valid && refundDate.String != "" {
				rdate = refundDate.String
			}
			ry, rm, ok := finance.MonthOf(rdate)
			if ok && ry == year && rm >= 1 && rm <= 12 {
				bm := monthIndex[rm]
				key := festKey.String
				if fest := findFestival(bm, key); fest != nil {
					fest.SpentCents -= refund
					bm.FestivalSpentCents -= refund
				} else {
					bm.BaseSpentCents -= refund
				}
				bm.TotalSpentCents -= refund
			}
		}
	}
	erows2.Close()
	if err := erows2.Err(); err != nil {
		return nil, err
	}
	loc := financeLocation()
	nowT := time.Now().In(loc)
	curYear, curMonth := nowT.Year(), int(nowT.Month())
	for i := range out {
		bm := &out[i]
		var festBudget int64
		for _, f := range bm.Festivals {
			if f.Enabled {
				festBudget += f.AmountCents
			}
		}
		bm.FestivalBudgetCents = festBudget
		bm.TotalBudgetCents = bm.BaseCents + festBudget
		bm.TotalSpentCents = bm.BaseSpentCents + bm.FestivalSpentCents
		bm.IsPast = year < curYear || (year == curYear && bm.Month < curMonth)
		bm.IsFuture = year > curYear || (year == curYear && bm.Month > curMonth)
	}
	return out, nil
}

// GetBudgetMonth 返回单个指定月份的预算快照。
func (s *Store) GetBudgetMonth(ctx context.Context, year, month int, actorID *int64) (*model.FinanceBudgetMonth, error) {
	list, err := s.GetBudgetYear(ctx, year, actorID)
	if err != nil {
		return nil, err
	}
	if month < 1 || month > 12 {
		return nil, ErrValidation
	}
	return &list[month-1], nil
}

// UpdateBudgetMonth 逐月调整预算，支持复制上月与影响后续月份。
func (s *Store) UpdateBudgetMonth(ctx context.Context, year, month int, in BudgetMonthInput, actorID int64, requestID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		loc := financeLocation()
		nowT := time.Now().In(loc)
		curYear, curMonth := nowT.Year(), int(nowT.Month())
		if year < curYear || (year == curYear && month < curMonth) {
			return ErrPeriodLocked
		}
		if month < 1 || month > 12 {
			return ErrValidation
		}
		if err := ensureBudgetYearTx(ctx, tx, year, &actorID); err != nil {
			return err
		}
		before, err := budgetMonthTx(ctx, tx, year, month)
		if err != nil {
			return err
		}
		if in.CopyPrevious {
			py, pm := year, month-1
			if pm == 0 {
				py, pm = year-1, 12
				if err := ensureBudgetYearTx(ctx, tx, py, &actorID); err != nil {
					return err
				}
			}
			prev, err := budgetMonthTx(ctx, tx, py, pm)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE finance_budget_months SET base_cents=?, updated_by=?, updated_at=? WHERE year=? AND month=?`,
				prev.BaseCents, actorID, time.Now().Unix(), year, month); err != nil {
				return err
			}
			for _, pf := range prev.Festivals {
				if _, err := tx.ExecContext(ctx, `INSERT INTO finance_budget_month_festivals (year, month, festival_key, enabled, amount_cents, updated_by, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(year, month, festival_key) DO UPDATE SET enabled=excluded.enabled, amount_cents=excluded.amount_cents,
					updated_by=excluded.updated_by, updated_at=excluded.updated_at`, year, month, pf.FestivalKey, boolInt(pf.Enabled), pf.AmountCents, actorID, time.Now().Unix()); err != nil {
					return err
				}
			}
		}
		now := time.Now().Unix()
		if in.BaseCents != nil {
			if in.Scope == "month_and_future" {
				if _, err := tx.ExecContext(ctx, `UPDATE finance_budget_months SET base_cents=?, updated_by=?, updated_at=? WHERE year=? AND month>=?`,
					*in.BaseCents, actorID, now, year, month); err != nil {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE finance_budget_months SET base_cents=?, updated_by=?, updated_at=? WHERE year=? AND month=?`,
					*in.BaseCents, actorID, now, year, month); err != nil {
					return err
				}
			}
		}
		for _, f := range in.Festivals {
			if _, ok := finance.FestivalByKey(f.Key); !ok {
				return ErrValidation
			}
			var curEnabled int
			var curAmount int64
			err := tx.QueryRowContext(ctx, `SELECT enabled, amount_cents FROM finance_budget_month_festivals WHERE year=? AND month=? AND festival_key=?`,
				year, month, f.Key).Scan(&curEnabled, &curAmount)
			if errors.Is(err, sql.ErrNoRows) {
				curEnabled = 1
				curAmount = 0
			} else if err != nil {
				return err
			}
			if f.Enabled != nil {
				curEnabled = boolInt(*f.Enabled)
			}
			if f.AmountCents != nil {
				curAmount = *f.AmountCents
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO finance_budget_month_festivals (year, month, festival_key, enabled, amount_cents, updated_by, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(year, month, festival_key) DO UPDATE SET enabled=excluded.enabled, amount_cents=excluded.amount_cents,
				updated_by=excluded.updated_by, updated_at=excluded.updated_at`, year, month, f.Key, curEnabled, curAmount, actorID, now); err != nil {
				return err
			}
			if in.Scope == "month_and_future" {
				fm, err := finance.FestivalMonth(year, f.Key)
				if err == nil && fm >= month {
					if _, err := tx.ExecContext(ctx, `UPDATE finance_budget_month_festivals SET enabled=?, amount_cents=?, updated_by=?, updated_at=?
						WHERE year=? AND month=? AND festival_key=? AND NOT (month=? AND festival_key=?)`,
						curEnabled, curAmount, actorID, now, year, fm, f.Key, month, f.Key); err != nil {
						return err
					}
				}
			}
		}
		after, err := budgetMonthTx(ctx, tx, year, month)
		if err != nil {
			return err
		}
		return writeAuditEntry(ctx, tx, &AuditEntry{
			ActorID: &actorID, Action: "finance.budget.month.update", TargetType: "finance_budget_month", TargetID: ptrInt64(int64(year*100 + month)),
			Summary:   fmt.Sprintf("调整 %04d-%02d 预算", year, month),
			Metadata:  map[string]any{"scope": in.Scope, "copyPrevious": in.CopyPrevious, "before": before, "after": after},
			RequestID: requestID,
		})
	})
}

func budgetMonthTx(ctx context.Context, tx *sql.Tx, year, month int) (*model.FinanceBudgetMonth, error) {
	out := &model.FinanceBudgetMonth{Year: year, Month: month, Festivals: []model.FinanceBudgetMonthFestival{}}
	if err := tx.QueryRowContext(ctx, `SELECT base_cents FROM finance_budget_months WHERE year=? AND month=?`, year, month).Scan(&out.BaseCents); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT festival_key, enabled, amount_cents FROM finance_budget_month_festivals WHERE year=? AND month=? ORDER BY festival_key`, year, month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var f model.FinanceBudgetMonthFestival
		var en int
		if err := rows.Scan(&f.FestivalKey, &en, &f.AmountCents); err != nil {
			rows.Close()
			return nil, err
		}
		f.Enabled = en != 0
		if def, ok := finance.FestivalByKey(f.FestivalKey); ok {
			f.Name = def.Name
		}
		out.Festivals = append(out.Festivals, f)
	}
	rows.Close()
	return out, rows.Err()
}
