package httpapi

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

// ---- 预算与存钱别名路由 ----

func (s *Server) handleBudgetYearGetQuery(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	year := int(queryInt(r.URL.Query().Get("year")))
	if year <= 0 {
		year, _, _ = finance.MonthOf(s.today())
	}
	months, err := s.store.GetBudgetYear(r.Context(), year, &u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"year": year, "months": months, "canManage": canManageBudget(u)})
}

func (s *Server) patchBudgetMonth(w http.ResponseWriter, r *http.Request, year, month int) {
	u, _ := currentUser(r)
	if !canManageBudget(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理家庭预算的权限"))
		return
	}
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

func (s *Server) handleBudgetMonthPatchByYM(w http.ResponseWriter, r *http.Request) {
	ym := r.PathValue("ym")
	parts := strings.SplitN(ym, "-", 2)
	if len(parts) != 2 {
		writeError(w, badRequest("年月格式需为 YYYY-MM"))
		return
	}
	year, err1 := strconv.Atoi(parts[0])
	month, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		writeError(w, badRequest("年月格式需为 YYYY-MM"))
		return
	}
	s.patchBudgetMonth(w, r, year, month)
}

func (s *Server) handleSavingsManualMark(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	goal, err := s.store.GetSavingsGoal(r.Context(), id)
	if err != nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "存钱目标不存在"))
		return
	}
	if !canEditSavingsGoal(u, goal) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有标记该期次的权限"))
		return
	}
	var body struct {
		PeriodKey string  `json:"periodKey"`
		Status    *string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if apiErr := s.applyPeriodMark(r, u, goal, body.PeriodKey, body.Status); apiErr != nil {
		writeError(w, apiErr)
		return
	}
	updated, err := s.store.GetSavingsGoal(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	s.shapeSavingsGoalForViewer(u, updated, true)
	writeJSON(w, http.StatusOK, map[string]any{"goal": updated})
}

// ---- 往来别名路由与对象选择器 ----

func (s *Server) settleExchangeCore(w http.ResponseWriter, r *http.Request, u *model.User, targetID int64, sourceIDs []int64) {
	entry, err := s.store.GetFinanceEntry(r.Context(), targetID)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	if !canSettleExchange(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有勾清该记录的权限"))
		return
	}
	if len(sourceIDs) == 0 {
		writeError(w, financeValidation("sourceEntryIds", "请选择用于勾清的记录"))
		return
	}
	warnings, err := s.store.CreateExchangeLinks(r.Context(), targetID, sourceIDs, u, requestIDFrom(r))
	if err != nil {
		if errors.Is(err, store.ErrValidation) {
			writeError(w, financeValidation("sourceEntryIds", "勾清对象与目标不匹配或记录类型不正确"))
			return
		}
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), targetID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"target": updated, "entry": updated, "warnings": warnings})
}

func (s *Server) handleExchangeSettleAlias(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	var in struct {
		TargetEntryID  int64   `json:"targetEntryId"`
		SourceEntryIds []int64 `json:"sourceEntryIds"`
		Manual         bool    `json:"manual"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.TargetEntryID <= 0 {
		writeError(w, financeValidation("targetEntryId", "请指定待勾清记录"))
		return
	}
	if in.Manual {
		if len(in.SourceEntryIds) > 0 {
			writeError(w, financeValidation("sourceEntryIds", "单边勾清时不能选择对方记录"))
			return
		}
		entry, err := s.store.GetFinanceEntry(r.Context(), in.TargetEntryID)
		if err != nil {
			writeError(w, mapFinanceStoreError(err, "记录不存在"))
			return
		}
		if !canReadEntry(u, entry) {
			writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "记录不存在"))
			return
		}
		if !canManualSettleEntry(u, entry) {
			writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有勾清该记录的权限"))
			return
		}
		if err := s.store.SetManualSettle(r.Context(), in.TargetEntryID, true, u.ID, requestIDFrom(r)); err != nil {
			writeError(w, manualSettleError(err))
			return
		}
		updated, err := s.store.GetFinanceEntry(r.Context(), in.TargetEntryID)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"target": updated, "entry": updated, "warnings": []string{}})
		return
	}
	s.settleExchangeCore(w, r, u, in.TargetEntryID, in.SourceEntryIds)
}

func (s *Server) handleExchangeLinksDeleteAlias(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	targetID, err := parseID(r, "targetEntryId")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), targetID)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	if !canSettleExchange(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有清除勾清的权限"))
		return
	}
	var sourceIDs []int64
	if v := queryInt(r.URL.Query().Get("sourceEntryId")); v > 0 {
		sourceIDs = []int64{v}
	} else if r.ContentLength != 0 {
		var in struct {
			SourceEntryIds []int64 `json:"sourceEntryIds"`
		}
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, err)
			return
		}
		sourceIDs = in.SourceEntryIds
	}
	if err := s.store.ClearExchangeLinks(r.Context(), targetID, sourceIDs, u, requestIDFrom(r)); err != nil {
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), targetID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"target": updated, "entry": updated})
}

func (s *Server) handleExchangeObjects(w http.ResponseWriter, r *http.Request) {
	users, contacts, err := s.store.SearchExchangeObjects(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "contacts": contacts})
}

func (s *Server) handleFinancePartySummary(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	objType := r.PathValue("type")
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if objType != "user" && objType != "contact" {
		writeError(w, badRequest("对象类型无效"))
		return
	}
	if objType == "contact" {
		c, err := s.store.GetContact(r.Context(), id)
		if err != nil || !canReadContact(u, c) {
			writeError(w, notFound("联系人不存在"))
			return
		}
	} else if _, err := s.store.GetUserByID(r.Context(), id); err != nil {
		writeError(w, notFound("成员不存在"))
		return
	}
	q := r.URL.Query()
	summary, err := s.store.ExchangePartySummary(r.Context(), objType, id, store.ExchangeFilter{
		Domain: q.Get("domain"), From: q.Get("from"), To: q.Get("to"),
	})
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary, "hasRecords": summary.HasRecords})
}

// ---- 审计与权限 ----

func (s *Server) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canViewAudit(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "只有管理员可以查看审计日志"))
		return
	}
	q := r.URL.Query()
	f := store.AuditFilter{
		Action:     q.Get("action"),
		TargetType: q.Get("targetType"),
		TargetID:   queryInt(q.Get("targetId")),
		ActorID:    queryInt(q.Get("actorId")),
		From:       q.Get("from"),
		To:         q.Get("to"),
		Limit:      int(queryInt(q.Get("limit"))),
		Offset:     int(queryInt(q.Get("offset"))),
	}
	if f.From != "" && !finance.ValidDate(f.From) {
		writeError(w, badRequest("from 日期格式需为 YYYY-MM-DD"))
		return
	}
	if f.To != "" && !finance.ValidDate(f.To) {
		writeError(w, badRequest("to 日期格式需为 YYYY-MM-DD"))
		return
	}
	items, total, err := s.store.ListAuditLogs(r.Context(), f)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *Server) handleMemberFinancePermission(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	if !isAdminUser(actor) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "只有管理员可以授予家庭财务查看权限"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	target, err := s.store.GetUserByID(r.Context(), id)
	if err != nil {
		writeError(w, notFound("成员不存在"))
		return
	}
	var in struct {
		ViewHousehold *bool `json:"viewHousehold"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.ViewHousehold == nil {
		writeError(w, financeValidation("viewHousehold", "请指定是否授予家庭财务查看权限"))
		return
	}
	if err := s.store.SetUserFinanceViewHousehold(r.Context(), id, *in.ViewHousehold); err != nil {
		writeError(w, serverError(err))
		return
	}
	target.FinanceViewHousehold = *in.ViewHousehold
	action := "finance.permission.revoke"
	summary := "收回家庭财务查看权限"
	if *in.ViewHousehold {
		action = "finance.permission.grant"
		summary = "授予家庭财务查看权限"
	}
	_ = s.store.WriteAudit(r.Context(), &actor.ID, action, "user", &id, summary,
		map[string]any{"targetUserId": id, "viewHousehold": *in.ViewHousehold}, requestIDFrom(r))
	writeJSON(w, http.StatusOK, map[string]any{"userId": id, "financeViewHousehold": *in.ViewHousehold})
}

// ---- 条目导出 CSV ----

func (s *Server) handleFinanceEntriesExportCSV(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query()
	f := store.FinanceEntryFilter{
		ViewerID:        u.ID,
		IsAdmin:         isAdminUser(u),
		Book:            q.Get("book"),
		Domain:          "family",
		Direction:       q.Get("direction"),
		CategoryID:      queryInt(q.Get("categoryId")),
		MemberID:        queryInt(q.Get("memberId")),
		MemberBy:        q.Get("memberBy"),
		Tag:             q.Get("tag"),
		Festival:        q.Get("festival"),
		From:            q.Get("from"),
		To:              q.Get("to"),
		Keyword:         q.Get("keyword"),
		ExcludeTransfer: q.Get("excludeTransfer") == "1",
		Limit:           50000,
	}
	const exportLimit = 50000
	items, err := s.store.ListFinanceEntriesAll(r.Context(), f, exportLimit+1)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if len(items) > exportLimit {
		writeError(w, financeErr(http.StatusUnprocessableEntity, "finance_export_too_large",
			fmt.Sprintf("导出数据超过 %d 条，请缩小时间或筛选范围后再导出", exportLimit)))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''finance-entries-"+s.today()+".csv")
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	_ = cw.Write([]string{"日期", "记账类别", "资金方向", "大类", "子类", "金额", "账本", "支付方式", "受益成员", "商家/对方", "备注", "标签", "占用节日", "来源", "记账人"})
	for _, e := range items {
		major, minor := e.CategoryName, ""
		if e.ParentCategoryName != "" {
			major, minor = e.ParentCategoryName, e.CategoryName
		}
		if major == "" && e.ObjectName != "" {
			major = e.ObjectName
		}
		payment := ""
		if e.PaymentMethod != nil {
			payment = finance.PaymentLabels[*e.PaymentMethod]
			if payment == "" {
				payment = *e.PaymentMethod
			}
		}
		festival := ""
		if e.FestivalKey != nil {
			if def, ok := finance.FestivalByKey(*e.FestivalKey); ok {
				festival = def.Name
			}
		}
		source := "手动"
		if e.Source == "recurring" {
			source = "周期自动"
		}
		_ = cw.Write(sanitizeCSVRow([]string{
			e.EntryDate, finance.DomainLabels[e.Domain], finance.DirectionLabels[e.Direction],
			major, minor, finance.FormatYuan(e.AmountCents), finance.BookLabels[e.BookType], payment,
			e.BeneficiaryName, strPtr(e.Merchant), strPtr(e.Note),
			strings.Join(e.Tags, " "), festival, source, e.CreatedByName,
		}))
	}
	cw.Flush()
	_ = s.store.WriteAudit(r.Context(), &u.ID, "finance.export.csv", "finance_entry", nil,
		"导出账目 CSV", map[string]any{"from": f.From, "to": f.To, "book": f.Book, "count": len(items)}, requestIDFrom(r))
	slog.Info("finance.entries.export", "user_id", u.ID, "count", len(items))
}

// ---- 搜索扩展 ----

func (s *Server) searchFinance(r *http.Request, u *model.User, q string, items *[]searchResult) {
	ctx := r.Context()
	var amountCents int64
	if v, err := strconv.ParseFloat(strings.TrimSpace(q), 64); err == nil && v > 0 {
		amountCents = int64(v*100 + 0.5)
	}
	entries, _, err := s.store.ListFinanceEntries(ctx, store.FinanceEntryFilter{
		ViewerID: u.ID, IsAdmin: isAdminUser(u), Domain: "all", Keyword: q, AmountCents: amountCents, Limit: 5,
	})
	if err == nil {
		for _, e := range entries {
			title := e.CategoryName
			if e.ParentCategoryName != "" {
				title = e.ParentCategoryName + "/" + e.CategoryName
			}
			if title == "" {
				title = e.ObjectName
			}
			date := e.EntryDate
			summary := finance.FormatYuanDisplay(e.AmountCents)
			if e.Merchant != nil && *e.Merchant != "" {
				summary = *e.Merchant + " · " + summary
			}
			*items = append(*items, searchResult{Type: "finance_entry", ID: e.ID, Title: title, Summary: &summary, Date: &date})
		}
	}
	if isFinanceViewer(u) {
		records, err := s.store.ListFinanceRecords(ctx, true, "", q, "")
		if err == nil {
			for i, rec := range records {
				if i >= 3 {
					break
				}
				masked := maskFinanceContent(rec.Content)
				*items = append(*items, searchResult{Type: "finance_record", ID: rec.ID, Title: rec.Name, Summary: &masked})
			}
		}
	}
	tpls, err := s.store.ListRecurringTemplates(ctx, u.ID, isAdminUser(u))
	if err == nil {
		lower := strings.ToLower(q)
		matched := 0
		for _, t := range tpls {
			if matched >= 3 {
				break
			}
			if !strings.Contains(strings.ToLower(t.Name), lower) {
				continue
			}
			summary := finance.FormatYuanDisplay(t.AmountCents) + " · " + t.CategoryName
			date := t.StartDate
			*items = append(*items, searchResult{Type: "finance_template", ID: t.ID, Title: t.Name, Summary: &summary, Date: &date})
			matched++
		}
	}
	users, contacts, err := s.store.SearchExchangeObjects(ctx, q)
	if err == nil {
		for i, o := range users {
			if i >= 3 {
				break
			}
			summary := "家庭成员"
			if o.Detail != nil && *o.Detail != "" {
				summary = "家庭成员 · " + *o.Detail
			}
			*items = append(*items, searchResult{Type: "finance_member", ID: o.ID, Title: o.Name, Summary: &summary})
		}
		for i, o := range contacts {
			if i >= 3 {
				break
			}
			summary := "联系人"
			if o.Detail != nil && *o.Detail != "" {
				summary = "联系人 · " + *o.Detail
			}
			*items = append(*items, searchResult{Type: "finance_contact", ID: o.ID, Title: o.Name, Summary: &summary})
		}
	}
	if tags, err := s.store.ListFinanceTags(ctx, u.ID, isAdminUser(u)); err == nil {
		lower := strings.ToLower(q)
		matched := 0
		for _, t := range tags {
			if matched >= 3 {
				break
			}
			if !strings.Contains(strings.ToLower(t.Tag), lower) {
				continue
			}
			summary := fmt.Sprintf("%d 笔账目", t.Count)
			*items = append(*items, searchResult{Type: "finance_tag", Title: "#" + t.Tag, Summary: &summary})
			matched++
		}
	}
}

func (s *Server) financeCardData(r *http.Request, u *model.User, today string) (any, error) {
	ctx := r.Context()
	year, month, _ := finance.MonthOf(today)
	from := fmt.Sprintf("%04d-%02d-01", year, month)
	t := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC)
	to := t.Format("2006-01-02")
	list, err := s.store.ListFinanceEntriesAll(ctx, store.FinanceEntryFilter{
		ViewerID: u.ID, IsAdmin: isAdminUser(u), Domain: "family", From: from, To: to, Limit: 5000,
	}, 5000)
	if err != nil {
		return nil, err
	}
	var expense, income int64
	for _, e := range list {
		switch e.Direction {
		case "expense":
			expense += e.AmountCents
			if e.RefundCents > 0 {
				rdate := e.EntryDate
				if e.RefundDate != nil && *e.RefundDate != "" {
					rdate = *e.RefundDate
				}
				if rdate >= from && rdate <= to {
					expense -= e.RefundCents
				}
			}
		case "income":
			income += e.AmountCents
		}
	}
	recent, _, err := s.store.ListFinanceEntries(ctx, store.FinanceEntryFilter{
		ViewerID: u.ID, IsAdmin: isAdminUser(u), Domain: "family", Limit: 3,
	})
	if err != nil {
		return nil, err
	}
	settings, err := s.store.GetBudgetSettings(ctx)
	if err != nil {
		return nil, err
	}
	budget := map[string]any{"enabled": settings.Enabled, "hasBudget": false}
	if settings.Enabled {
		bm, err := s.store.GetBudgetMonth(ctx, year, month, &u.ID)
		if err == nil && bm.TotalBudgetCents > 0 {
			used := 0
			if bm.TotalSpentCents > 0 {
				used = int(float64(bm.TotalSpentCents) / float64(bm.TotalBudgetCents) * 100)
			}
			budget = map[string]any{
				"enabled": true, "hasBudget": true,
				"totalBudgetCents": bm.TotalBudgetCents, "totalSpentCents": bm.TotalSpentCents,
				"remainingCents": bm.TotalBudgetCents - bm.TotalSpentCents,
				"usedPercent":    used, "overspent": bm.TotalSpentCents > bm.TotalBudgetCents,
			}
		}
	}
	return map[string]any{
		"month":            fmt.Sprintf("%04d-%02d", year, month),
		"expenseCents":     expense,
		"incomeCents":      income,
		"balanceCents":     income - expense,
		"recent":           recent,
		"budget":           budget,
		"canViewHousehold": isFinanceViewer(u),
	}, nil
}
