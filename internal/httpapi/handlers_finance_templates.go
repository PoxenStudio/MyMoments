package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

type recurringTemplateInput struct {
	Name               string  `json:"name"`
	BookType           string  `json:"bookType"`
	Direction          string  `json:"direction"`
	CategoryID         *int64  `json:"categoryId"`
	AmountCents        int64   `json:"amountCents"`
	PaymentMethod      *string `json:"paymentMethod"`
	BeneficiaryUserID  *int64  `json:"beneficiaryUserId"`
	RecurUnit          string  `json:"recurUnit"`
	IntervalN          int     `json:"intervalN"`
	Weekday            *int    `json:"weekday"`
	DayOfMonth         *int    `json:"dayOfMonth"`
	MonthOfYear        *int    `json:"monthOfYear"`
	StartDate          string  `json:"startDate"`
	EndType            string  `json:"endType"`
	EndDate            *string `json:"endDate"`
	MaxOccurrences     *int    `json:"maxOccurrences"`
	AutoPost           bool    `json:"autoPost"`
	ReminderOffsetDays int     `json:"reminderOffsetDays"`
	Note               *string `json:"note"`
	Scope              string  `json:"scope"`
}

func (s *Server) validateRecurringTemplate(r *http.Request, u *model.User, in *recurringTemplateInput, tpl *model.FinanceRecurringTemplate, existing bool) *APIError {
	ctx := r.Context()
	trimmedName := strings.TrimSpace(in.Name)
	if trimmedName == "" || utf8.RuneCountInString(trimmedName) > 30 {
		return financeValidation("name", "名称需为 1–30 个字")
	}
	tpl.Name = trimmedName
	book := in.BookType
	if book == "" {
		book = "personal"
	}
	if book != "personal" && book != "family" {
		return financeValidation("bookType", "账本类型无效")
	}
	if in.Direction != "expense" && in.Direction != "income" && in.Direction != "transfer" {
		return financeValidation("direction", "资金方向只能是支出、收入或内部转账")
	}
	tpl.BookType = book
	tpl.Direction = in.Direction
	if book == "personal" {
		owner := u.ID
		tpl.OwnerUserID = &owner
	} else {
		tpl.OwnerUserID = nil
	}
	if in.AmountCents <= 0 || in.AmountCents > finance.MaxAmountCents {
		return financeValidation("amountCents", "请输入 0.01 到 9,999,999.99 之间的金额")
	}
	tpl.AmountCents = in.AmountCents
	if in.CategoryID == nil || *in.CategoryID <= 0 {
		return financeValidation("categoryId", "请选择归类")
	}
	cat, err := s.store.GetFinanceCategory(ctx, *in.CategoryID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return financeValidation("categoryId", "归类不存在")
		}
		return serverError(err)
	}
	if cat.AppliesTo != in.Direction {
		return financeValidation("categoryId", "归类与资金方向不匹配")
	}
	if cat.IsDisabled && (!existing || tpl.CategoryID != *in.CategoryID) {
		return financeValidation("categoryId", "该归类已停用，请重新选择")
	}
	tpl.CategoryID = *in.CategoryID
	tpl.CategoryName = cat.Name
	tpl.PaymentMethod = trimPtr(in.PaymentMethod)
	if tpl.PaymentMethod != nil && !finance.PaymentMethods[*tpl.PaymentMethod] {
		return financeValidation("paymentMethod", "支付方式无效")
	}
	if in.BeneficiaryUserID != nil && *in.BeneficiaryUserID > 0 {
		if _, err := s.store.GetUserByID(ctx, *in.BeneficiaryUserID); err != nil {
			return financeValidation("beneficiaryUserId", "受益成员不存在")
		}
		bid := *in.BeneficiaryUserID
		tpl.BeneficiaryUserID = &bid
	} else {
		tpl.BeneficiaryUserID = nil
	}
	switch in.RecurUnit {
	case "day", "week", "month", "quarter", "year":
	default:
		return financeValidation("recurUnit", "重复周期无效")
	}
	tpl.RecurUnit = in.RecurUnit
	if in.IntervalN <= 0 || in.IntervalN > 99 {
		return financeValidation("intervalN", "间隔需为 1–99")
	}
	tpl.IntervalN = in.IntervalN
	if in.Weekday != nil {
		if *in.Weekday < 0 || *in.Weekday > 6 {
			return financeValidation("weekday", "星期取值需为 0–6")
		}
		w := *in.Weekday
		tpl.Weekday = &w
	} else {
		tpl.Weekday = nil
	}
	if in.DayOfMonth != nil {
		if *in.DayOfMonth < 0 || *in.DayOfMonth > 31 {
			return financeValidation("dayOfMonth", "日期需为 1–31 或 0（月末）")
		}
		d := *in.DayOfMonth
		tpl.DayOfMonth = &d
	} else {
		tpl.DayOfMonth = nil
	}
	if in.MonthOfYear != nil {
		if *in.MonthOfYear < 1 || *in.MonthOfYear > 12 {
			return financeValidation("monthOfYear", "月份需为 1–12")
		}
		m := *in.MonthOfYear
		tpl.MonthOfYear = &m
	} else {
		tpl.MonthOfYear = nil
	}
	if !finance.ValidDate(in.StartDate) {
		return financeValidation("startDate", "请选择有效的开始日期")
	}
	tpl.StartDate = in.StartDate
	switch in.EndType {
	case "", "never":
		tpl.EndType = "never"
		tpl.EndDate = nil
		tpl.MaxOccurrences = nil
	case "until_date":
		if in.EndDate == nil || !finance.ValidDate(*in.EndDate) {
			return financeValidation("endDate", "请选择有效的结束日期")
		}
		if *in.EndDate < in.StartDate {
			return financeValidation("endDate", "结束日期不能早于开始日期")
		}
		tpl.EndType = "until_date"
		tpl.EndDate = in.EndDate
		tpl.MaxOccurrences = nil
	case "count":
		if in.MaxOccurrences == nil || *in.MaxOccurrences <= 0 || *in.MaxOccurrences > 600 {
			return financeValidation("maxOccurrences", "共几期需为 1–600")
		}
		tpl.EndType = "count"
		tpl.MaxOccurrences = in.MaxOccurrences
		tpl.EndDate = nil
	default:
		return financeValidation("endType", "结束方式无效")
	}
	tpl.AutoPost = in.AutoPost
	switch in.ReminderOffsetDays {
	case 0, 1, 3, 7:
	default:
		return financeValidation("reminderOffsetDays", "提前提醒只能选择关闭、1、3 或 7 天")
	}
	tpl.ReminderOffsetDays = in.ReminderOffsetDays
	tpl.Note = trimPtr(in.Note)
	if tpl.Note != nil && utf8.RuneCountInString(*tpl.Note) > 200 {
		return financeValidation("note", "备注最多 200 字")
	}
	return nil
}

func (s *Server) handleRecurringTemplatesList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	items, err := s.store.ListRecurringTemplates(r.Context(), u.ID, isAdminUser(u))
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleRecurringTemplateCreate(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	stashRequestBody(r)
	var in recurringTemplateInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	s.writeIdempotent(w, r, u, func() (int, any, error) {
		tpl := &model.FinanceRecurringTemplate{CreatedBy: u.ID}
		if apiErr := s.validateRecurringTemplate(r, u, &in, tpl, false); apiErr != nil {
			return 0, nil, apiErr
		}
		audit := &store.AuditEntry{
			ActorID: &u.ID, Action: "finance.recurring.create", TargetType: "finance_recurring_template",
			Summary: "新建周期收支：" + tpl.Name, Metadata: map[string]any{"amountCents": tpl.AmountCents, "unit": tpl.RecurUnit}, RequestID: requestIDFrom(r),
		}
		id, err := s.store.CreateRecurringTemplate(r.Context(), tpl, audit)
		if err != nil {
			return 0, nil, serverError(err)
		}
		generated, gerr := s.store.GenerateTemplateDueNow(r.Context(), id, s.today())
		if gerr != nil {
			generated = 0
		}
		created, err := s.store.GetRecurringTemplate(r.Context(), id)
		if err != nil {
			return 0, nil, serverError(err)
		}
		return http.StatusCreated, map[string]any{"template": created, "generatedCount": generated}, nil
	})
}

func (s *Server) handleRecurringTemplatePatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	if !canManageRecurringTemplate(u, tpl.CreatedBy) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有编辑该周期模板的权限"))
		return
	}
	var in recurringTemplateInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if apiErr := s.validateRecurringTemplate(r, u, &in, tpl, true); apiErr != nil {
		writeError(w, apiErr)
		return
	}
	if in.Scope == "" {
		in.Scope = "future"
	}
	if in.Scope != "future" && in.Scope != "current_and_future" {
		writeError(w, financeValidation("scope", "生效范围无效"))
		return
	}
	if in.Scope == "current_and_future" {
		occ, ok := finance.NextOccurrence(finance.RecurTemplate{
			RecurUnit: tpl.RecurUnit, IntervalN: tpl.IntervalN, Weekday: tpl.Weekday, DayOfMonth: tpl.DayOfMonth,
			MonthOfYear: tpl.MonthOfYear, StartDate: tpl.StartDate, EndType: tpl.EndType, EndDate: tpl.EndDate, MaxOccurrences: tpl.MaxOccurrences,
		}, finance.AddDays(s.today(), -400))
		if ok {
			var n int
			_ = s.store.DB.QueryRowContext(r.Context(), `SELECT COUNT(1) FROM finance_entries WHERE recurring_template_id=? AND recurring_period_key=?`, id, occ.PeriodKey).Scan(&n)
			if n > 0 && occ.Date <= s.today() {
				writeError(w, financeValidation("scope", "本期已入账，仅能影响未来期次"))
				return
			}
		}
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.recurring.update", TargetType: "finance_recurring_template", TargetID: &id,
		Summary: "编辑周期收支：" + tpl.Name, Metadata: map[string]any{"scope": in.Scope, "amountCents": tpl.AmountCents}, RequestID: requestIDFrom(r),
	}
	if err := s.store.UpdateRecurringTemplate(r.Context(), tpl, audit); err != nil {
		writeError(w, serverError(err))
		return
	}
	generated, _ := s.store.GenerateTemplateDueNow(r.Context(), id, s.today())
	updated, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": updated, "generatedCount": generated})
}

func (s *Server) handleRecurringTemplateDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	if !canManageRecurringTemplate(u, tpl.CreatedBy) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有删除该周期模板的权限"))
		return
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.recurring.delete", TargetType: "finance_recurring_template", TargetID: &id,
		Summary: "删除周期收支：" + tpl.Name, RequestID: requestIDFrom(r),
	}
	if err := s.store.DeleteRecurringTemplate(r.Context(), id, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRecurringTemplateOccurrences(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	if !(isAdminUser(u) || tpl.CreatedBy == u.ID || (tpl.BookType == "family")) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "周期模板不存在"))
		return
	}
	today := s.today()
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" {
		from = finance.AddDays(today, -30)
		if from < tpl.StartDate {
			from = tpl.StartDate
		}
	}
	if to == "" {
		to = finance.AddDays(today, 90)
	}
	if !finance.ValidDate(from) || !finance.ValidDate(to) || to < from {
		writeError(w, badRequest("from/to 日期范围无效"))
		return
	}
	items, err := s.store.TemplateOccurrences(r.Context(), tpl, from, to, today)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "from": from, "to": to})
}

func (s *Server) handleRecurringTemplateSkip(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	if !canManageRecurringTemplate(u, tpl.CreatedBy) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有跳过该期次的权限"))
		return
	}
	var in struct {
		PeriodKey string `json:"periodKey"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(in.PeriodKey) == "" {
		writeError(w, financeValidation("periodKey", "请指定要跳过的期次"))
		return
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.recurring.skip", TargetType: "finance_recurring_template", TargetID: &id,
		Summary: "跳过周期期次：" + in.PeriodKey, Metadata: map[string]any{"periodKey": in.PeriodKey}, RequestID: requestIDFrom(r),
	}
	if err := s.store.SkipRecurringPeriod(r.Context(), id, in.PeriodKey, u.ID, "manual_skip", audit); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, financeErr(http.StatusConflict, "finance_conflict", "本期已入账，请直接删除该账目"))
			return
		}
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleRecurringTemplatePause(w http.ResponseWriter, r *http.Request, pause bool) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	tpl, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	if !canManageRecurringTemplate(u, tpl.CreatedBy) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有该周期模板的管理权限"))
		return
	}
	action := "finance.recurring.pause"
	summary := "暂停周期收支：" + tpl.Name
	if !pause {
		action = "finance.recurring.resume"
		summary = "恢复周期收支：" + tpl.Name
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: action, TargetType: "finance_recurring_template", TargetID: &id,
		Summary: summary, RequestID: requestIDFrom(r),
	}
	if err := s.store.SetRecurringTemplateStatus(r.Context(), id, pause, s.today(), u.ID, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "周期模板不存在"))
		return
	}
	updated, err := s.store.GetRecurringTemplate(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": updated})
}

func (s *Server) handleBudgetSettingsGet(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetBudgetSettings(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleBudgetSettingsPut(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canManageBudget(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理家庭预算的权限"))
		return
	}
	var in store.BudgetSettingsInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.BaseBudgetCents != nil && (*in.BaseBudgetCents < 0 || *in.BaseBudgetCents > finance.MaxAmountCents) {
		writeError(w, financeValidation("baseBudgetCents", "预算金额需在 0 到 9,999,999.99 之间"))
		return
	}
	for i := range in.Festivals {
		if _, ok := finance.FestivalByKey(in.Festivals[i].Key); !ok {
			writeError(w, financeValidation("festivals", "节日无效"))
			return
		}
		if in.Festivals[i].DefaultAmountCents != nil && (*in.Festivals[i].DefaultAmountCents < 0 || *in.Festivals[i].DefaultAmountCents > finance.MaxAmountCents) {
			writeError(w, financeValidation("festivals", "节日预算金额无效"))
			return
		}
	}
	if in.ExcludedCategoryIDs != nil {
		for _, cid := range *in.ExcludedCategoryIDs {
			if _, err := s.store.GetFinanceCategory(r.Context(), cid); err != nil {
				writeError(w, financeValidation("excludedCategoryIds", fmt.Sprintf("排除归类 #%d 不存在", cid)))
				return
			}
		}
	}
	if err := s.store.PutBudgetSettings(r.Context(), in, u.ID, requestIDFrom(r)); err != nil {
		writeError(w, mapFinanceStoreError(err, ""))
		return
	}
	settings, err := s.store.GetBudgetSettings(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleBudgetYearGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	year := int(queryInt(r.PathValue("year")))
	if year < 2000 || year > 2100 {
		writeError(w, badRequest("年份无效"))
		return
	}
	months, err := s.store.GetBudgetYear(r.Context(), year, &u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"year": year, "months": months, "canManage": canManageBudget(u)})
}

func (s *Server) handleBudgetMonthGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	year := int(queryInt(r.PathValue("year")))
	month := int(queryInt(r.PathValue("month")))
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		writeError(w, badRequest("年月无效"))
		return
	}
	bm, err := s.store.GetBudgetMonth(r.Context(), year, month, &u.ID)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, ""))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": bm, "canManage": canManageBudget(u)})
}

func (s *Server) handleBudgetMonthPatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canManageBudget(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理家庭预算的权限"))
		return
	}
	year := int(queryInt(r.PathValue("year")))
	month := int(queryInt(r.PathValue("month")))
	if year < 2000 || year > 2100 || month < 1 || month > 12 {
		writeError(w, badRequest("年月无效"))
		return
	}
	var in store.BudgetMonthInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.BaseCents != nil && (*in.BaseCents < 0 || *in.BaseCents > finance.MaxAmountCents) {
		writeError(w, financeValidation("baseCents", "预算金额无效"))
		return
	}
	if in.Scope == "" {
		in.Scope = "month"
	}
	if in.Scope != "month" && in.Scope != "month_and_future" {
		writeError(w, financeValidation("scope", "生效范围无效"))
		return
	}
	for i := range in.Festivals {
		if _, ok := finance.FestivalByKey(in.Festivals[i].Key); !ok {
			writeError(w, financeValidation("festivals", "节日无效"))
			return
		}
		if in.Festivals[i].AmountCents != nil && (*in.Festivals[i].AmountCents < 0 || *in.Festivals[i].AmountCents > finance.MaxAmountCents) {
			writeError(w, financeValidation("festivals", "节日预算金额无效"))
			return
		}
	}
	if err := s.store.UpdateBudgetMonth(r.Context(), year, month, in, u.ID, requestIDFrom(r)); err != nil {
		writeError(w, mapFinanceStoreError(err, ""))
		return
	}
	bm, err := s.store.GetBudgetMonth(r.Context(), year, month, &u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": bm})
}
