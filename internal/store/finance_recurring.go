package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
)

func recurTemplateFromModel(t *model.FinanceRecurringTemplate) finance.RecurTemplate {
	return finance.RecurTemplate{
		RecurUnit: t.RecurUnit, IntervalN: t.IntervalN, Weekday: t.Weekday, DayOfMonth: t.DayOfMonth,
		MonthOfYear: t.MonthOfYear, StartDate: t.StartDate, EndType: t.EndType, EndDate: t.EndDate, MaxOccurrences: t.MaxOccurrences,
	}
}

// EnsureDueRecurring 生成到期周期账目并发送未自动入账提醒。
func (s *Store) EnsureDueRecurring(ctx context.Context, today string) (int, error) {
	tpls, err := s.ListRecurringTemplates(ctx, 0, true)
	if err != nil {
		return 0, err
	}
	created := 0
	for i := range tpls {
		tpl := &tpls[i]
		if tpl.Status != "active" {
			continue
		}
		n, err := s.processRecurringTemplate(ctx, tpl, today)
		if err != nil {
			slog.Warn("finance.recurring.error", "template_id", tpl.ID, "error", err)
			_, _ = s.DB.ExecContext(ctx, `UPDATE finance_recurring_templates SET last_error=?, last_attempt_at=? WHERE id=?`,
				err.Error(), time.Now().Unix(), tpl.ID)
			continue
		}
		created += n
		_, _ = s.DB.ExecContext(ctx, `UPDATE finance_recurring_templates SET last_error=NULL, last_attempt_at=? WHERE id=?`, time.Now().Unix(), tpl.ID)
	}
	return created, nil
}

func (s *Store) processRecurringTemplate(ctx context.Context, tpl *model.FinanceRecurringTemplate, today string) (int, error) {
	rc := recurTemplateFromModel(tpl)
	all := finance.GenerateOccurrences(rc, tpl.StartDate, today)
	floor := tpl.StartDate
	if tpl.ResumeFloorDate != nil && *tpl.ResumeFloorDate > floor {
		floor = *tpl.ResumeFloorDate
	}
	due := make([]finance.Occurrence, 0)
	for _, o := range all {
		if o.Date >= floor {
			due = append(due, o)
		}
	}
	created := 0
	if tpl.AutoPost {
		if len(due) > 12 {
			older := due[:len(due)-12]
			due = due[len(due)-12:]
			for _, o := range older {
				_, _ = s.DB.ExecContext(ctx, `INSERT INTO finance_recurring_skips (template_id, period_key, skipped_at, skipped_by, reason)
					VALUES (?, ?, ?, ?, 'pause_catchup') ON CONFLICT(template_id, period_key) DO NOTHING`, tpl.ID, o.PeriodKey, time.Now().Unix(), tpl.CreatedBy)
			}
		}
		for _, o := range due {
			ok, err := s.postRecurringOccurrence(ctx, tpl, o)
			if err != nil {
				return created, err
			}
			if ok {
				created++
			}
		}
	} else {
		for _, o := range due {
			if o.Date != today {
				continue
			}
			if err := s.notifyRecurringReminder(ctx, tpl, o); err != nil {
				return created, err
			}
		}
	}
	if tpl.ReminderOffsetDays > 0 && tpl.AutoPost {
		targetDate := finance.AddDays(today, tpl.ReminderOffsetDays)
		ahead := finance.GenerateOccurrences(rc, targetDate, targetDate)
		for _, o := range ahead {
			summary := fmt.Sprintf("「%s」将于 %s 自动入账 %s", tpl.Name, o.Date, finance.FormatYuanDisplay(tpl.AmountCents))
			key := fmt.Sprintf("finance:recurring:%d:%s:advance%d:u%d", tpl.ID, o.PeriodKey, tpl.ReminderOffsetDays, tpl.CreatedBy)
			date := o.Date
			if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
				UserID: tpl.CreatedBy, SourceType: "finance_recurring", SourceID: tpl.ID, Summary: summary,
				ActorID: &tpl.CreatedBy, OccurrenceDate: &date, IdempotencyKey: key, Category: "recurring",
			}); err != nil {
				return created, err
			}
		}
	}
	return created, nil
}

func (s *Store) postRecurringOccurrence(ctx context.Context, tpl *model.FinanceRecurringTemplate, o finance.Occurrence) (bool, error) {
	var entryID int64
	posted := false
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var skipped, existing int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_recurring_skips WHERE template_id=? AND period_key=?`, tpl.ID, o.PeriodKey).Scan(&skipped); err != nil {
			return err
		}
		if skipped > 0 {
			return nil
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM finance_entries WHERE recurring_template_id=? AND recurring_period_key=?`, tpl.ID, o.PeriodKey).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return nil
		}
		now := time.Now().Unix()
		owner := tpl.OwnerUserID
		if tpl.BookType == "personal" && owner == nil {
			c := tpl.CreatedBy
			owner = &c
		}
		if tpl.BookType == "family" {
			owner = nil
		}
		note := tpl.Name
		res, err := tx.ExecContext(ctx, `INSERT INTO finance_entries
			(book_type, owner_user_id, created_by, domain, direction, stance, category_id, amount_cents, refund_cents,
			entry_date, payment_method, beneficiary_user_id, note, source, recurring_template_id, recurring_period_key, created_at, updated_at)
			VALUES (?, ?, ?, 'family', ?, NULL, ?, ?, 0, ?, ?, ?, ?, 'recurring', ?, ?, ?, ?)`,
			tpl.BookType, nid(owner), tpl.CreatedBy, tpl.Direction, tpl.CategoryID, tpl.AmountCents,
			o.Date, ps2(tpl.PaymentMethod), nid(tpl.BeneficiaryUserID), note, tpl.ID, o.PeriodKey, now, now)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return nil
			}
			return err
		}
		entryID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		posted = true
		return nil
	})
	if err != nil || !posted {
		return false, err
	}
	summaries := fmt.Sprintf("%s %s 已自动记账（%s）", tpl.Name, finance.FormatYuanDisplay(tpl.AmountCents), tpl.CategoryName)
	users, err := s.ActiveUserIDs(ctx)
	if err != nil {
		return true, err
	}
	date := o.Date
	for _, uid := range users {
		key := fmt.Sprintf("finance:recurring:%d:%s:u%d", tpl.ID, o.PeriodKey, uid)
		if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
			UserID: uid, SourceType: "finance_recurring", SourceID: entryID, Summary: summaries,
			ActorID: &tpl.CreatedBy, OccurrenceDate: &date, IdempotencyKey: key, Category: "recurring",
		}); err != nil {
			slog.Warn("finance.recurring.notify_failed", "template_id", tpl.ID, "user_id", uid, "error", err)
		}
	}
	slog.Info("finance.recurring.posted", "template_id", tpl.ID, "period_key", o.PeriodKey, "entry_id", entryID)
	return true, nil
}

func (s *Store) notifyRecurringReminder(ctx context.Context, tpl *model.FinanceRecurringTemplate, o finance.Occurrence) error {
	users, err := s.ActiveUserIDs(ctx)
	if err != nil {
		return err
	}
	summary := fmt.Sprintf("该记一笔了：%s %s（%s）", tpl.Name, finance.FormatYuanDisplay(tpl.AmountCents), tpl.CategoryName)
	date := o.Date
	for _, uid := range users {
		key := fmt.Sprintf("finance:recurring:%d:%s:remind:u%d", tpl.ID, o.PeriodKey, uid)
		if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
			UserID: uid, SourceType: "finance_recurring", SourceID: tpl.ID, Summary: summary,
			ActorID: &tpl.CreatedBy, OccurrenceDate: &date, IdempotencyKey: key, Category: "recurring",
		}); err != nil {
			return err
		}
	}
	return nil
}

// GenerateTemplateDueNow 供创建/恢复/跳过等场景立即补记到期期次。
func (s *Store) GenerateTemplateDueNow(ctx context.Context, templateID int64, today string) (int, error) {
	tpl, err := s.GetRecurringTemplate(ctx, templateID)
	if err != nil {
		return 0, err
	}
	if tpl.Status != "active" || !tpl.AutoPost {
		return 0, nil
	}
	return s.processRecurringTemplate(ctx, tpl, today)
}

// EnsureDueSavings 刷新存钱期次状态并发送提醒/达成通知。
func (s *Store) EnsureDueSavings(ctx context.Context, today string) error {
	goals, err := s.SavingsPeriodsDue(ctx, today)
	if err != nil {
		return err
	}
	loc := financeLocation()
	nowT := time.Now().In(loc)
	for i := range goals {
		g := &goals[i]
		reminderDue := nowT.Hour() >= 20
		for _, p := range g.Periods {
			switch p.Status {
			case "achieved", "exceeded":
				summary := fmt.Sprintf("存够啦，「%s」已达成当期目标 %s", g.Name, finance.FormatYuanDisplay(p.SavedCents))
				key := fmt.Sprintf("finance:savings:%d:%s:achieved:u%d", g.ID, p.PeriodKey, g.OwnerUserID)
				date := p.PeriodEnd
				if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
					UserID: g.OwnerUserID, SourceType: "finance_savings", SourceID: g.ID, Summary: summary,
					ActorID: &g.OwnerUserID, OccurrenceDate: &date, IdempotencyKey: key, Category: "savings",
				}); err != nil {
					return err
				}
			case "missed":
				if p.LockedAt != nil {
					summary := fmt.Sprintf("「%s」%s 未达成当期目标，下期继续加油", g.Name, p.PeriodKey)
					key := fmt.Sprintf("finance:savings:%d:%s:missed:u%d", g.ID, p.PeriodKey, g.OwnerUserID)
					date := p.PeriodEnd
					if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
						UserID: g.OwnerUserID, SourceType: "finance_savings", SourceID: g.ID, Summary: summary,
						ActorID: &g.OwnerUserID, OccurrenceDate: &date, IdempotencyKey: key, Category: "savings",
					}); err != nil {
						return err
					}
				}
			}
			if reminderDue && today == finance.AddDays(p.PeriodEnd, -1) && p.SavedCents < p.TargetCents {
				summary := fmt.Sprintf("「%s」本期还差 %s，明天结束", g.Name, finance.FormatYuanDisplay(p.TargetCents-p.SavedCents))
				key := fmt.Sprintf("finance:savings:%d:%s:reminder:u%d", g.ID, p.PeriodKey, g.OwnerUserID)
				date := p.PeriodEnd
				if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
					UserID: g.OwnerUserID, SourceType: "finance_savings", SourceID: g.ID, Summary: summary,
					ActorID: &g.OwnerUserID, OccurrenceDate: &date, IdempotencyKey: key, Category: "savings",
				}); err != nil {
					return err
				}
			}
		}
		if g.Status != "active" {
			continue
		}
		if g.EndType == "target" && g.SavedCents >= g.TargetCents {
			if err := s.endSavingsGoal(ctx, g.ID); err == nil {
				summary := fmt.Sprintf("目标达成！「%s」已完成", g.Name)
				key := fmt.Sprintf("finance:savings:%d:completed:u%d", g.ID, g.OwnerUserID)
				if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
					UserID: g.OwnerUserID, SourceType: "finance_savings", SourceID: g.ID, Summary: summary,
					ActorID: &g.OwnerUserID, IdempotencyKey: key, Category: "savings",
				}); err != nil {
					return err
				}
			}
		} else if g.EndType == "date" && g.EndDate != nil && *g.EndDate != "" && today > *g.EndDate {
			_ = s.endSavingsGoal(ctx, g.ID)
		}
	}
	return nil
}

func (s *Store) endSavingsGoal(ctx context.Context, goalID int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE finance_savings_goals SET status='ended', ended_at=?, updated_at=? WHERE id=? AND status='active'`,
		time.Now().Unix(), time.Now().Unix(), goalID)
	return err
}

// EnsureBudgetNotifications 发送月度与节日预算阈值通知。
func (s *Store) EnsureBudgetNotifications(ctx context.Context, today string) error {
	settings, err := s.GetBudgetSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled || !settings.RemindersEnabled {
		return nil
	}
	year, month, ok := finance.MonthOf(today)
	if !ok {
		return nil
	}
	bm, err := s.GetBudgetMonth(ctx, year, month, nil)
	if err != nil {
		return err
	}
	users, err := s.ActiveUserIDs(ctx)
	if err != nil {
		return err
	}
	sourceID := int64(year*100 + month)
	date := today
	send := func(summary, keySuffix, category string) error {
		for _, uid := range users {
			key := fmt.Sprintf("finance:%s:%d%s:u%d", category, sourceID, keySuffix, uid)
			if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
				UserID: uid, SourceType: "finance_" + category, SourceID: sourceID, Summary: summary,
				ActorID: &uid, OccurrenceDate: &date, IdempotencyKey: key, Category: category,
			}); err != nil {
				return err
			}
		}
		return nil
	}
	if bm.TotalBudgetCents > 0 {
		if bm.TotalSpentCents*100 >= bm.TotalBudgetCents*80 && bm.TotalSpentCents < bm.TotalBudgetCents {
			remain := bm.TotalBudgetCents - bm.TotalSpentCents
			if err := send(fmt.Sprintf("本月预算已用 80%%，剩余 %s", finance.FormatYuanDisplay(remain)), ":budget80", "budget"); err != nil {
				return err
			}
		}
		if bm.TotalSpentCents >= bm.TotalBudgetCents {
			over := bm.TotalSpentCents - bm.TotalBudgetCents
			msg := "本月预算已用完"
			if over > 0 {
				msg = fmt.Sprintf("本月已超出预算 %s", finance.FormatYuanDisplay(over))
			}
			if err := send(msg, ":budget100", "budget"); err != nil {
				return err
			}
		}
	}
	for _, f := range bm.Festivals {
		if !f.Enabled || f.AmountCents <= 0 {
			continue
		}
		if f.SpentCents*100 >= f.AmountCents*80 {
			remain := f.AmountCents - f.SpentCents
			msg := fmt.Sprintf("%s预算已用 80%%，剩余 %s", f.Name, finance.FormatYuanDisplay(remain))
			if remain < 0 {
				msg = fmt.Sprintf("%s预算已用完", f.Name)
			}
			key := fmt.Sprintf("finance:festival:%d:%s:80:u", year, f.FestivalKey)
			for _, uid := range users {
				k := key + fmt.Sprintf("%d", uid)
				if _, err := s.InsertFinanceNotification(ctx, FinanceNotification{
					UserID: uid, SourceType: "finance_festival", SourceID: sourceID, Summary: msg,
					ActorID: &uid, OccurrenceDate: &date, IdempotencyKey: k, Category: "festival",
				}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

var _ = errors.Is
