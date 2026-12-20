package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

type todoFailureView struct {
	MemberID int64  `json:"memberId"`
	Message  string `json:"message"`
}

type financeLazyThrottle struct {
	mu   sync.Mutex
	last time.Time
}

func (t *financeLazyThrottle) allow(now time.Time, interval time.Duration) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if now.Sub(t.last) < interval {
		return false
	}
	t.last = now
	return true
}

func (s *Server) lazyFinanceMaintenance(ctx context.Context, today string) {
	if !s.financeLazy.allow(time.Now(), 30*time.Second) {
		return
	}
	if n, err := s.store.EnsureDueRecurring(ctx, today); err != nil {
		slog.Warn("finance.lazy.recurring_failed", "error", err)
	} else if n > 0 {
		slog.Info("finance.lazy.recurring_posted", "count", n, "today", today)
	}
	if err := s.store.EnsureDueSavings(ctx, today); err != nil {
		slog.Warn("finance.lazy.savings_failed", "error", err)
	}
}

func (s *Server) handleFinanceMeta(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	ctx := r.Context()
	monthRaw := strings.TrimSpace(r.URL.Query().Get("month"))
	today := s.today()
	s.lazyFinanceMaintenance(ctx, today)
	year, month := 0, 0
	if monthRaw != "" {
		t, err := time.Parse("2006-01", monthRaw)
		if err != nil {
			writeError(w, badRequest("month 格式需为 YYYY-MM"))
			return
		}
		year, month = t.Year(), int(t.Month())
	} else {
		now, _ := time.Parse("2006-01-02", today)
		year, month = now.Year(), int(now.Month())
	}
	months, err := s.store.GetBudgetYear(ctx, year, &u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if month < 1 || month > 12 {
		writeError(w, badRequest("month 格式需为 YYYY-MM"))
		return
	}
	bm := months[month-1]
	type metaFestival struct {
		FestivalKey string `json:"festivalKey"`
		Name        string `json:"name"`
		Enabled     bool   `json:"enabled"`
		AmountCents int64  `json:"amountCents"`
		Month       int    `json:"month"`
	}
	yearFestivals := make([]metaFestival, 0)
	for _, m := range months {
		for _, f := range m.Festivals {
			yearFestivals = append(yearFestivals, metaFestival{
				FestivalKey: f.FestivalKey, Name: f.Name, Enabled: f.Enabled, AmountCents: f.AmountCents, Month: m.Month,
			})
		}
	}
	cats, err := s.store.ListFinanceCategories(ctx, u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	pinnedIDs, err := s.store.PinnedCategoryIDs(ctx, u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	tags, err := s.store.ListFinanceTags(ctx, u.ID, isAdminUser(u))
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	members, err := s.store.ListUsers(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	payments := make([]map[string]string, 0, len(finance.PaymentMethods))
	for _, key := range []string{"wechat", "alipay", "unionpay", "debit", "credit", "huabei", "cash", "other"} {
		payments = append(payments, map[string]string{"key": key, "label": finance.PaymentLabels[key]})
	}
	settings, err := s.store.GetBudgetSettings(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"month":               fmt.Sprintf("%04d-%02d", bm.Year, bm.Month),
		"today":               today,
		"range":               map[string]int{"year": year, "month": month},
		"categories":          cats,
		"pinnedCategoryIds":   pinnedIDs,
		"tags":                tags,
		"paymentMethods":      payments,
		"festivals":           bm.Festivals,
		"yearFestivals":       yearFestivals,
		"budgetEnabled":       settings.Enabled,
		"members":             members,
		"canManageCategories": canManageCategory(u),
		"canDeleteCategories": canDeleteCategory(u),
		"canManageBudget":     canManageBudget(u),
		"canViewHousehold":    isFinanceViewer(u),
		"isAdmin":             isAdminUser(u),
		"defaultPreferences":  map[string]any{"bookType": "personal", "domain": "family", "direction": "expense"},
	})
}

func (s *Server) handleFinanceEntriesList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query()
	domain := strings.TrimSpace(q.Get("domain"))
	if domain == "" {
		domain = "family"
	}
	cursorDate, cursorID := store.DecodeEntryCursor(q.Get("cursor"))
	f := store.FinanceEntryFilter{
		ViewerID:   u.ID,
		IsAdmin:    isAdminUser(u),
		Book:       q.Get("book"),
		Domain:     domain,
		Direction:  q.Get("direction"),
		CategoryID: queryInt(q.Get("categoryId")),
		MemberID:   queryInt(q.Get("memberId")),
		MemberBy:   q.Get("memberBy"),
		Tag:        q.Get("tag"),
		ObjectType: q.Get("objectType"),
		ObjectID:   queryInt(q.Get("objectId")),
		Festival:   q.Get("festival"),
		From:       q.Get("from"),
		To:         q.Get("to"),
		Keyword:    q.Get("keyword"),
		CursorDate: cursorDate,
		CursorID:   cursorID,
		Limit:      int(queryInt(q.Get("limit"))),
	}
	if f.From != "" && !finance.ValidDate(f.From) {
		writeError(w, badRequest("from 日期格式需为 YYYY-MM-DD"))
		return
	}
	if f.To != "" && !finance.ValidDate(f.To) {
		writeError(w, badRequest("to 日期格式需为 YYYY-MM-DD"))
		return
	}
	items, next, err := s.store.ListFinanceEntries(r.Context(), f)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "nextCursor": next})
}

func (s *Server) handleFinanceEntryCreate(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	stashRequestBody(r)
	var in model.FinanceEntryInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	s.writeIdempotent(w, r, u, func() (int, any, error) {
		return s.createFinanceEntry(r, u, &in)
	})
}

func (s *Server) createFinanceEntry(r *http.Request, u *model.User, in *model.FinanceEntryInput) (int, any, error) {
	ctx := r.Context()
	if in.EntryDate == "" {
		in.EntryDate = s.today()
	}
	if in.Domain == "" {
		in.Domain = "family"
	}
	if in.Direction == "" && in.Domain == "family" {
		in.Direction = "expense"
	}
	if in.BookType == "" {
		in.BookType = "personal"
	}
	entry := &model.FinanceEntry{
		BookType: in.BookType, Domain: in.Domain, Direction: in.Direction, Stance: in.Stance,
		CategoryID: in.CategoryID, AmountCents: in.AmountCents, RefundCents: in.RefundCents, RefundDate: in.RefundDate,
		EntryDate: in.EntryDate, EntryTime: in.EntryTime, PaymentMethod: in.PaymentMethod,
		BeneficiaryUserID: in.BeneficiaryUserID, Merchant: in.Merchant, Note: in.Note, FestivalKey: in.FestivalKey,
		ObjectType: in.ObjectType, ObjectID: in.ObjectID, FavorReason: in.FavorReason,
		CreatedBy: u.ID, Source: "manual",
	}
	if entry.BookType == "personal" {
		owner := u.ID
		entry.OwnerUserID = &owner
	}
	if apiErr := s.validateFinanceEntry(ctx, u, entry, false, nil); apiErr != nil {
		return 0, nil, apiErr
	}
	if apiErr := s.validateAllocInput(entry, in.SavingsAllocations); apiErr != nil {
		return 0, nil, apiErr
	}
	todoMembers, apiErr := s.validateTodoMembers(ctx, u, in.TodoMembers)
	if apiErr != nil {
		return 0, nil, apiErr
	}
	if len(todoMembers) > 0 && entry.Domain != "family" {
		return 0, nil, financeValidation("todoMembers", "只有家庭记账类别的账目可以生成待办")
	}
	tags, err := finance.NormalizeTags(in.Tags)
	if err != nil {
		return 0, nil, financeValidation("tags", err.Error())
	}
	id, err := s.store.CreateFinanceEntry(ctx, entry, tags, in.SavingsAllocations, u, nil)
	if err != nil {
		if errors.Is(err, store.ErrForbidden) {
			return 0, nil, financeErr(http.StatusForbidden, "finance_forbidden", "只能把收入存入自己的存钱目标")
		}
		return 0, nil, mapFinanceStoreError(err, "")
	}
	slog.Info("finance.entry.created", "user_id", u.ID, "entry_id", id, "book", entry.BookType, "domain", entry.Domain)
	failures := s.createEntryTodos(r, u, entry, todoMembers, in.TodoTitle, in.TodoDueDate, in.TodoDueTime)
	created, err := s.store.GetFinanceEntry(ctx, id)
	if err != nil {
		return 0, nil, serverError(err)
	}
	return http.StatusCreated, map[string]any{
		"entry":          created,
		"todoFailures":   failures,
		"budgetWarnings": []string{},
	}, nil
}

func (s *Server) validateAllocInput(entry *model.FinanceEntry, allocs []model.FinanceSavingsAlloc) *APIError {
	if len(allocs) == 0 {
		return nil
	}
	if entry.Domain != "family" || entry.Direction != "income" {
		return financeValidation("savingsAllocations", "只有家庭类别的收入可以存入存钱目标")
	}
	var sum int64
	for _, a := range allocs {
		if a.GoalID <= 0 || a.AmountCents <= 0 {
			return financeValidation("savingsAllocations", "存入金额必须大于 0")
		}
		sum += a.AmountCents
	}
	if sum > entry.AmountCents {
		return financeValidation("savingsAllocations", "存入合计不能超过收入金额")
	}
	return nil
}

func (s *Server) createEntryTodos(r *http.Request, u *model.User, entry *model.FinanceEntry, members []int64, titleOverride *string, dueDateOverride, dueTimeOverride *string) []todoFailureView {
	failures := make([]todoFailureView, 0)
	if len(members) == 0 {
		return failures
	}
	ctx := r.Context()
	today := s.today()
	categoryLabel := entry.CategoryName
	if categoryLabel == "" && entry.ObjectType != nil && entry.ObjectID != nil {
		if name, err := s.store.ValidateExchangeObject(ctx, *entry.ObjectType, *entry.ObjectID, true); err == nil {
			categoryLabel = name
		}
	}
	title := todoTitleFor(u.DisplayName, entry.AmountCents, categoryLabel)
	if titleOverride != nil && strings.TrimSpace(*titleOverride) != "" {
		title = strings.TrimSpace(*titleOverride)
	}
	if utf8.RuneCountInString(title) > 60 {
		title = string([]rune(title)[:60])
	}
	desc := todoDescFor(entry, categoryLabel, u.DisplayName)
	dueDate := entry.EntryDate
	if dueDate < today {
		dueDate = today
	}
	if dueDateOverride != nil && *dueDateOverride != "" {
		if !finance.ValidDate(*dueDateOverride) {
			dueDate = entry.EntryDate
		} else {
			dueDate = *dueDateOverride
		}
	}
	dueTime := "18:00"
	if dueTimeOverride != nil && *dueTimeOverride != "" && finance.ValidTime(*dueTimeOverride) {
		dueTime = *dueTimeOverride
	}
	for _, memberID := range members {
		_, _, err := s.store.CreateEntryTodoLink(ctx, entry, memberID, u.ID, title, desc, dueDate, dueTime)
		if err != nil {
			slog.Warn("finance.todo.link_failed", "entry_id", entry.ID, "member_id", memberID, "error", err)
			failures = append(failures, todoFailureView{MemberID: memberID, Message: "待办创建失败，可稍后重试"})
		}
	}
	return failures
}

func (s *Server) handleFinanceEntryGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	deposits, err := s.store.ListEntryDeposits(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	viewingOther := entry.BookType == "personal" && entry.OwnerUserID != nil && *entry.OwnerUserID != u.ID
	if viewingOther {
		slog.Info("finance.admin_view_personal_entry", "user_id", u.ID, "entry_id", id, "owner_id", *entry.OwnerUserID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entry":                entry,
		"savingsDeposits":      deposits,
		"viewingOtherPersonal": viewingOther,
		"ownerName":            entry.OwnerName,
	})
}

type financeEntryPatchInput struct {
	AmountCents          *int64    `json:"amountCents"`
	RefundCents          *int64    `json:"refundCents"`
	RefundDate           *string   `json:"refundDate"`
	EntryDate            *string   `json:"entryDate"`
	EntryTime            *string   `json:"entryTime"`
	CategoryID           *int64    `json:"categoryId"`
	PaymentMethod        *string   `json:"paymentMethod"`
	BeneficiaryUserID    *int64    `json:"beneficiaryUserId"`
	Merchant             *string   `json:"merchant"`
	Note                 *string   `json:"note"`
	FestivalKey          *string   `json:"festivalKey"`
	ObjectType           *string   `json:"objectType"`
	ObjectID             *int64    `json:"objectId"`
	FavorReason          *string   `json:"favorReason"`
	Tags                 *[]string `json:"tags"`
	UpdateTemplateAmount bool      `json:"updateTemplateAmount"`
}

func (s *Server) handleFinanceEntryPatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	stashRequestBody(r)
	var in financeEntryPatchInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	s.writeIdempotent(w, r, u, func() (int, any, error) {
		return s.patchFinanceEntry(r, u, id, &in)
	})
}

func (s *Server) patchFinanceEntry(r *http.Request, u *model.User, id int64, in *financeEntryPatchInput) (int, any, error) {
	ctx := r.Context()
	entry, err := s.store.GetFinanceEntry(ctx, id)
	if err != nil {
		return 0, nil, mapFinanceStoreError(err, "账目不存在")
	}
	if !canReadEntry(u, entry) {
		return 0, nil, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在")
	}
	if !canEditEntry(u, entry) {
		return 0, nil, financeErr(http.StatusForbidden, "finance_forbidden", "没有编辑该账目的权限")
	}
	prev := *entry
	if in.AmountCents != nil {
		entry.AmountCents = *in.AmountCents
	}
	if in.RefundCents != nil {
		entry.RefundCents = *in.RefundCents
	}
	if in.RefundDate != nil {
		entry.RefundDate = trimPtr(in.RefundDate)
	}
	dateChanged := false
	if in.EntryDate != nil && *in.EntryDate != entry.EntryDate {
		entry.EntryDate = strings.TrimSpace(*in.EntryDate)
		dateChanged = true
	}
	if in.EntryTime != nil {
		entry.EntryTime = trimPtr(in.EntryTime)
	}
	if in.CategoryID != nil {
		cid := *in.CategoryID
		entry.CategoryID = &cid
	}
	if in.PaymentMethod != nil {
		entry.PaymentMethod = trimPtr(in.PaymentMethod)
	}
	if in.BeneficiaryUserID != nil {
		if *in.BeneficiaryUserID <= 0 {
			entry.BeneficiaryUserID = nil
		} else {
			bid := *in.BeneficiaryUserID
			entry.BeneficiaryUserID = &bid
		}
	}
	if in.Merchant != nil {
		entry.Merchant = trimPtr(in.Merchant)
	}
	if in.Note != nil {
		entry.Note = trimPtr(in.Note)
	}
	if in.FavorReason != nil {
		entry.FavorReason = trimPtr(in.FavorReason)
	}
	warnings := []string{}
	if in.ObjectType != nil {
		entry.ObjectType = trimPtr(in.ObjectType)
	}
	if in.ObjectID != nil {
		oid := *in.ObjectID
		entry.ObjectID = &oid
	}
	if in.FestivalKey != nil {
		entry.FestivalKey = trimPtr(in.FestivalKey)
	} else if dateChanged && entry.FestivalKey != nil {
		year, month, ok := finance.MonthOf(entry.EntryDate)
		cleared := false
		if !ok {
			cleared = true
		} else if err := s.store.EnsureBudgetYear(ctx, year, &u.ID); err == nil {
			enabled, _ := s.store.FestivalEnabledInMonth(ctx, year, month, *entry.FestivalKey)
			cleared = !enabled
		}
		if cleared {
			entry.FestivalKey = nil
			warnings = append(warnings, "修改日期后原占用节日不在当月启用，已清空，请重新选择")
		}
	}
	if apiErr := s.validateFinanceEntry(ctx, u, entry, true, &prev); apiErr != nil {
		return 0, nil, apiErr
	}
	var tagsPtr *[]string
	if in.Tags != nil {
		tags, err := finance.NormalizeTags(*in.Tags)
		if err != nil {
			return 0, nil, financeValidation("tags", err.Error())
		}
		tagsPtr = &tags
	}
	var audit *store.AuditEntry
	objectChanged := (prev.ObjectType != nil) != (entry.ObjectType != nil) ||
		(prev.ObjectID != nil) != (entry.ObjectID != nil) ||
		(prev.ObjectType != nil && entry.ObjectType != nil && *prev.ObjectType != *entry.ObjectType) ||
		(prev.ObjectID != nil && entry.ObjectID != nil && *prev.ObjectID != *entry.ObjectID)
	if objectChanged || (in.UpdateTemplateAmount && entry.RecurringTemplateID != nil) {
		action := "finance.entry.update"
		if objectChanged {
			action = "finance.entry.object_change"
		}
		audit = &store.AuditEntry{
			ActorID: &u.ID, Action: action, TargetType: "finance_entry", TargetID: &id,
			Summary: "编辑账目", Metadata: map[string]any{
				"before": map[string]any{"amountCents": prev.AmountCents, "objectType": prev.ObjectType, "objectId": prev.ObjectID},
				"after":  map[string]any{"amountCents": entry.AmountCents, "objectType": entry.ObjectType, "objectId": entry.ObjectID},
			},
			RequestID: requestIDFrom(r),
		}
	}
	if err := s.store.UpdateFinanceEntry(ctx, entry, tagsPtr, in.UpdateTemplateAmount, audit); err != nil {
		if errors.Is(err, store.ErrValidation) {
			return 0, nil, financeValidation("amountCents", "金额不能低于已关联的存钱金额或退款金额")
		}
		return 0, nil, mapFinanceStoreError(err, "账目不存在")
	}
	slog.Info("finance.entry.updated", "user_id", u.ID, "entry_id", id)
	updated, err := s.store.GetFinanceEntry(ctx, id)
	if err != nil {
		return 0, nil, serverError(err)
	}
	return http.StatusOK, map[string]any{"entry": updated, "warnings": warnings}, nil
}

func (s *Server) handleFinanceEntryDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	if !canDeleteEntry(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有删除该账目的权限"))
		return
	}
	var body struct {
		ReasonCode string `json:"reasonCode"`
		ReasonText string `json:"reasonText"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, err)
			return
		}
	}
	auditRequired := u.Role == "admin" && entry.BookType == "personal" && entry.OwnerUserID != nil && *entry.OwnerUserID != u.ID
	if auditRequired && strings.TrimSpace(body.ReasonCode) == "" && strings.TrimSpace(body.ReasonText) == "" {
		writeError(w, financeValidation("reasonCode", "删除他人个人账目必须填写原因"))
		return
	}
	result, err := s.store.DeleteFinanceEntry(r.Context(), id, u, body.ReasonCode, body.ReasonText, requestIDFrom(r), auditRequired)
	if err != nil {
		if errors.Is(err, store.ErrValidation) {
			writeError(w, financeValidation("reasonCode", "删除他人个人账目必须填写原因"))
			return
		}
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	s.cleanupFinanceFiles(result)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cleanupFinanceFiles(result *store.EntryDeleteResult) {
	if result == nil {
		return
	}
	for _, key := range result.StorageKeys {
		if err := os.Remove(s.mediaPath(key)); err != nil && !os.IsNotExist(err) {
			slog.Error("finance.attachment.cleanup_failed", "key", key, "error", err)
		}
		_ = os.Remove(s.thumbPath(key))
	}
	for _, key := range result.TaskMediaKeys {
		if err := os.Remove(s.mediaPath(key)); err != nil && !os.IsNotExist(err) {
			slog.Error("finance.attachment.cleanup_failed", "key", key, "task_media", true, "error", err)
		}
		_ = os.Remove(s.thumbPath(key))
	}
}

func (s *Server) handleFinanceCategoriesList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	items, err := s.store.ListFinanceCategories(r.Context(), u.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleFinanceCategoryCreate(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canManageCategory(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理归类的权限"))
		return
	}
	var in model.FinanceCategoryInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 10 {
		writeError(w, financeValidation("name", "归类名称需为 1–10 个字"))
		return
	}
	c := &model.FinanceCategory{
		AppliesTo: in.AppliesTo, ParentID: in.ParentID, Name: name,
		Icon: trimPtr(in.Icon), Color: trimPtr(in.Color), SortOrder: in.SortOrder,
	}
	if c.ParentID != nil && *c.ParentID <= 0 {
		c.ParentID = nil
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.category.create", TargetType: "finance_category",
		Summary: "新增归类：" + name, Metadata: map[string]any{"appliesTo": c.AppliesTo, "parentId": c.ParentID}, RequestID: requestIDFrom(r),
	}
	id, err := s.store.CreateFinanceCategory(r.Context(), c, u.ID, audit)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "归类不存在"))
		return
	}
	created, err := s.store.GetFinanceCategory(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"category": created})
}

type financeCategoryPatchInput struct {
	Name       *string `json:"name"`
	Icon       *string `json:"icon"`
	Color      *string `json:"color"`
	SortOrder  *int    `json:"sortOrder"`
	IsDisabled *bool   `json:"isDisabled"`
	ParentID   *int64  `json:"parentId"`
}

func (s *Server) handleFinanceCategoryPatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canManageCategory(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理归类的权限"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	cur, err := s.store.GetFinanceCategory(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "归类不存在"))
		return
	}
	var in financeCategoryPatchInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || utf8.RuneCountInString(name) > 10 {
			writeError(w, financeValidation("name", "归类名称需为 1–10 个字"))
			return
		}
		cur.Name = name
	}
	if in.Icon != nil {
		cur.Icon = trimPtr(in.Icon)
	}
	if in.Color != nil {
		cur.Color = trimPtr(in.Color)
	}
	if in.SortOrder != nil {
		cur.SortOrder = *in.SortOrder
	}
	if in.IsDisabled != nil {
		cur.IsDisabled = *in.IsDisabled
	}
	if in.ParentID != nil {
		if *in.ParentID <= 0 {
			cur.ParentID = nil
		} else {
			pid := *in.ParentID
			cur.ParentID = &pid
		}
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.category.update", TargetType: "finance_category", TargetID: &id,
		Summary: "修改归类：" + cur.Name, Metadata: map[string]any{"name": cur.Name, "isDisabled": cur.IsDisabled}, RequestID: requestIDFrom(r),
	}
	if err := s.store.UpdateFinanceCategory(r.Context(), cur, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "归类不存在"))
		return
	}
	updated, err := s.store.GetFinanceCategory(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"category": updated})
}

func (s *Server) handleFinanceCategoryDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canDeleteCategory(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "只有管理员可以删除归类"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	var migrateTo *int64
	if v := queryInt(r.URL.Query().Get("migrateTo")); v > 0 {
		migrateTo = &v
	}
	if migrateTo == nil {
		entries, tpls, err := s.store.CountCategoryUsage(r.Context(), id)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		if entries > 0 || tpls > 0 {
			writeError(w, financeErr(http.StatusConflict, "finance_conflict",
				"该归类正在被使用（账目 "+jsonInt(entries)+" 笔、模板 "+jsonInt(tpls)+" 个），请先选择迁移目标"))
			return
		}
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.category.delete", TargetType: "finance_category", TargetID: &id,
		Summary: "删除归类", Metadata: map[string]any{"migrateTo": migrateTo}, RequestID: requestIDFrom(r),
	}
	affected, err := s.store.DeleteFinanceCategory(r.Context(), id, migrateTo, audit)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "归类不存在"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "migratedEntries": affected})
}

func (s *Server) handleFinanceCategoryPrefsPut(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	var in struct {
		Items []store.CategoryPref `json:"items"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.PutCategoryPrefs(r.Context(), u.ID, in.Items); err != nil {
		writeError(w, mapFinanceStoreError(err, ""))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleFinanceTodoRetry(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	if !canEditEntry(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有重新生成待办的权限"))
		return
	}
	var in struct {
		TodoMembers []int64 `json:"todoMembers"`
		TodoTitle   *string `json:"todoTitle"`
		TodoDueDate *string `json:"todoDueDate"`
		TodoDueTime *string `json:"todoDueTime"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if len(in.TodoMembers) == 0 {
		writeError(w, financeValidation("todoMembers", "请选择需要处理的家人"))
		return
	}
	members, apiErr := s.validateTodoMembers(r.Context(), u, in.TodoMembers)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	created := make([]int64, 0, len(members))
	failures := make([]todoFailureView, 0)
	for _, mid := range members {
		title := ""
		if in.TodoTitle != nil {
			title = strings.TrimSpace(*in.TodoTitle)
		}
		if title == "" {
			title = todoTitleFor(u.DisplayName, entry.AmountCents, entry.CategoryName)
		}
		if utf8.RuneCountInString(title) > 60 {
			title = string([]rune(title)[:60])
		}
		desc := todoDescFor(entry, entry.CategoryName, u.DisplayName)
		dueDate := entry.EntryDate
		if dueDate < s.today() {
			dueDate = s.today()
		}
		if in.TodoDueDate != nil && finance.ValidDate(*in.TodoDueDate) {
			dueDate = *in.TodoDueDate
		}
		dueTime := "18:00"
		if in.TodoDueTime != nil && finance.ValidTime(*in.TodoDueTime) {
			dueTime = *in.TodoDueTime
		}
		taskID, _, err := s.store.CreateEntryTodoLink(r.Context(), entry, mid, u.ID, title, desc, dueDate, dueTime)
		if err != nil {
			slog.Warn("finance.todo.retry_failed", "entry_id", id, "member_id", mid, "error", err)
			failures = append(failures, todoFailureView{MemberID: mid, Message: "待办创建失败，请稍后重试"})
			continue
		}
		slog.Info("finance.todo.retry", "entry_id", id, "member_id", mid, "task_id", taskID)
		created = append(created, taskID)
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": updated, "createdTaskIds": created, "failures": failures})
}

func (s *Server) handleFinanceTodoLinkDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	linkID, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.DeleteEntryTodoLink(r.Context(), linkID, u.ID, isAdminUser(u)); err != nil {
		writeError(w, mapFinanceStoreError(err, "关联不存在"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleFinanceManualSettle(w http.ResponseWriter, r *http.Request, settled bool) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	if !canManualSettleEntry(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有该账目的结清权限"))
		return
	}
	if err := s.store.SetManualSettle(r.Context(), id, settled, u.ID, requestIDFrom(r)); err != nil {
		writeError(w, manualSettleError(err))
		return
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": updated})
}

func requestIDFrom(r *http.Request) string {
	if v, ok := r.Context().Value(ctxRequestID).(string); ok {
		return v
	}
	return ""
}

func jsonInt(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

var _ = context.Background
