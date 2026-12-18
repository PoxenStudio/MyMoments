package httpapi

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

func savingsStatusLabel(status string) string {
	switch status {
	case "planned":
		return "计划中"
	case "active":
		return "进行中"
	case "achieved":
		return "已达成"
	case "exceeded":
		return "超额达成"
	case "missed":
		return "未达成"
	default:
		return status
	}
}

func (s *Server) validateSavingsGoalInput(r *http.Request, in *model.FinanceSavingsGoalInput, goal *model.FinanceSavingsGoal, ownerID int64) *APIError {
	ctx := r.Context()
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 20 {
		return financeValidation("name", "目标名称需为 1–20 个字")
	}
	if in.TargetCents <= 0 || in.TargetCents > finance.MaxAmountCents {
		return financeValidation("targetCents", "请输入 0.01 到 9,999,999.99 之间的目标金额")
	}
	switch in.Cycle {
	case "once", "weekly", "monthly", "yearly":
	default:
		return financeValidation("cycle", "周期无效")
	}
	perPeriod := in.PerPeriodCents
	if in.Cycle == "once" {
		perPeriod = in.TargetCents
	} else if perPeriod <= 0 || perPeriod > finance.MaxAmountCents {
		return financeValidation("perPeriodCents", "请输入每期目标金额")
	}
	if !finance.ValidDate(in.StartDate) {
		return financeValidation("startDate", "请选择有效的开始日期")
	}
	endType := in.EndType
	if endType == "" {
		endType = "target"
	}
	if endType != "target" && endType != "date" && endType != "never" {
		return financeValidation("endType", "结束条件无效")
	}
	var endDate *string
	if endType == "date" {
		if in.EndDate == nil || !finance.ValidDate(*in.EndDate) {
			return financeValidation("endDate", "请选择有效的结束日期")
		}
		if *in.EndDate < in.StartDate {
			return financeValidation("endDate", "结束日期不能早于开始日期")
		}
		endDate = in.EndDate
	}
	visibility := in.Visibility
	if visibility == "" {
		visibility = "private"
	}
	if visibility != "private" && visibility != "family" {
		return financeValidation("visibility", "可见性无效")
	}
	note := trimPtr(in.Note)
	if note != nil && utf8.RuneCountInString(*note) > 200 {
		return financeValidation("note", "备注最多 200 字")
	}
	if _, err := s.store.GetUserByID(ctx, ownerID); err != nil {
		return financeValidation("ownerUserId", "目标归属成员不存在")
	}
	goal.Name = name
	goal.OwnerUserID = ownerID
	goal.TargetCents = in.TargetCents
	goal.Cycle = in.Cycle
	goal.PerPeriodCents = perPeriod
	goal.StartDate = in.StartDate
	goal.EndType = endType
	goal.EndDate = endDate
	goal.Icon = trimPtr(in.Icon)
	goal.Color = trimPtr(in.Color)
	goal.Visibility = visibility
	goal.Note = note
	return nil
}

func (s *Server) shapeSavingsGoalForViewer(u *model.User, goal *model.FinanceSavingsGoal, includePeriods bool) (viewingOthers bool) {
	viewingOthers = goal.OwnerUserID != u.ID
	if !canViewSavingsDeposits(u, goal) {
		goal.Deposits = nil
		return true
	}
	if u.Role == "admin" {
		return viewingOthers
	}
	for i := range goal.Deposits {
		d := &goal.Deposits[i]
		if d.DepositorUserID != goal.OwnerUserID {
			d.EntryID = 0
			d.PeriodID = nil
			d.DepositorUserID = 0
			d.CreatedAt = 0
		}
	}
	return viewingOthers
}

func (s *Server) handleSavingsGoalsList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	items, err := s.store.ListSavingsGoals(r.Context(), u.ID, isAdminUser(u))
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	for i := range items {
		s.shapeSavingsGoalForViewer(u, &items[i], true)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleSavingsGoalCreate(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	stashRequestBody(r)
	var in model.FinanceSavingsGoalInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	s.writeIdempotent(w, r, u, func() (int, any, error) {
		ownerID := u.ID
		if in.OwnerUserID != nil && *in.OwnerUserID > 0 && *in.OwnerUserID != u.ID {
			if !isAdminUser(u) {
				return 0, nil, financeErr(http.StatusForbidden, "finance_forbidden", "只有管理员可以为其他成员创建目标")
			}
			ownerID = *in.OwnerUserID
		}
		goal := &model.FinanceSavingsGoal{CreatedBy: u.ID, Status: "active"}
		if apiErr := s.validateSavingsGoalInput(r, &in, goal, ownerID); apiErr != nil {
			return 0, nil, apiErr
		}
		action := "finance.savings.create"
		summary := "创建存钱目标：" + goal.Name
		if ownerID != u.ID {
			action = "finance.savings.proxy_create"
			summary = "为成员创建存钱目标：" + goal.Name
		}
		audit := &store.AuditEntry{
			ActorID: &u.ID, Action: action, TargetType: "finance_savings_goal",
			Summary: summary, Metadata: map[string]any{"ownerUserId": ownerID, "targetCents": goal.TargetCents, "cycle": goal.Cycle},
			RequestID: requestIDFrom(r),
		}
		id, err := s.store.CreateSavingsGoal(r.Context(), goal, audit)
		if err != nil {
			return 0, nil, mapFinanceStoreError(err, "")
		}
		created, err := s.store.GetSavingsGoal(r.Context(), id)
		if err != nil {
			return 0, nil, serverError(err)
		}
		s.shapeSavingsGoalForViewer(u, created, true)
		return http.StatusCreated, map[string]any{"goal": created}, nil
	})
}

func (s *Server) handleSavingsGoalGet(w http.ResponseWriter, r *http.Request) {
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
	if !canReadSavingsGoal(u, goal) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "存钱目标不存在"))
		return
	}
	viewingOthers := s.shapeSavingsGoalForViewer(u, goal, true)
	writeJSON(w, http.StatusOK, map[string]any{"goal": goal, "viewingOthers": viewingOthers})
}

func (s *Server) handleSavingsGoalPatch(w http.ResponseWriter, r *http.Request) {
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
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有编辑该存钱目标的权限"))
		return
	}
	var in model.FinanceSavingsGoalInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if apiErr := s.validateSavingsGoalInput(r, &in, goal, goal.OwnerUserID); apiErr != nil {
		writeError(w, apiErr)
		return
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.savings.update", TargetType: "finance_savings_goal", TargetID: &id,
		Summary: "编辑存钱目标：" + goal.Name, Metadata: map[string]any{"targetCents": goal.TargetCents, "perPeriodCents": goal.PerPeriodCents},
		RequestID: requestIDFrom(r),
	}
	if err := s.store.UpdateSavingsGoal(r.Context(), goal, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "存钱目标不存在"))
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

func (s *Server) handleSavingsGoalStatus(w http.ResponseWriter, r *http.Request, action string) {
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
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理该存钱目标的权限"))
		return
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.savings." + action, TargetType: "finance_savings_goal", TargetID: &id,
		Summary: "更新存钱目标状态：" + goal.Name, RequestID: requestIDFrom(r),
	}
	switch action {
	case "delete":
		if err := s.store.DeleteSavingsGoal(r.Context(), id, audit); err != nil {
			writeError(w, mapFinanceStoreError(err, "存钱目标不存在"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case "end":
		if err := s.store.SetSavingsGoalStatus(r.Context(), id, false, audit); err != nil {
			writeError(w, mapFinanceStoreError(err, "存钱目标不存在"))
			return
		}
	case "reopen":
		if err := s.store.SetSavingsGoalStatus(r.Context(), id, true, audit); err != nil {
			writeError(w, mapFinanceStoreError(err, "存钱目标不存在"))
			return
		}
	}
	updated, err := s.store.GetSavingsGoal(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	s.shapeSavingsGoalForViewer(u, updated, true)
	writeJSON(w, http.StatusOK, map[string]any{"goal": updated})
}

func (s *Server) handleSavingsPeriodMark(w http.ResponseWriter, r *http.Request) {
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
	periodKey := r.PathValue("periodKey")
	if periodKey == "" {
		var body struct {
			PeriodKey string  `json:"periodKey"`
			Status    *string `json:"status"`
		}
		if err := decodeJSON(r, &body); err != nil {
			writeError(w, err)
			return
		}
		periodKey = body.PeriodKey
		if apiErr := s.applyPeriodMark(r, u, goal, periodKey, body.Status); apiErr != nil {
			writeError(w, apiErr)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	var body struct {
		Status *string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if apiErr := s.applyPeriodMark(r, u, goal, periodKey, body.Status); apiErr != nil {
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

func (s *Server) applyPeriodMark(r *http.Request, u *model.User, goal *model.FinanceSavingsGoal, periodKey string, status *string) *APIError {
	if strings.TrimSpace(periodKey) == "" {
		return financeValidation("periodKey", "请指定期次")
	}
	var mark *string
	if status != nil && strings.TrimSpace(*status) != "" {
		v := strings.TrimSpace(*status)
		if v != "achieved" && v != "missed" {
			return financeValidation("status", "标记状态只能是已达成或未达成")
		}
		mark = &v
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.savings.mark", TargetType: "finance_savings_goal", TargetID: &goal.ID,
		Summary: "手动标记期次：" + periodKey, Metadata: map[string]any{"periodKey": periodKey, "status": mark}, RequestID: requestIDFrom(r),
	}
	if err := s.store.ManualMarkSavingsPeriod(r.Context(), goal.ID, periodKey, mark, u.ID, audit); err != nil {
		return mapFinanceStoreError(err, "期次不存在")
	}
	return nil
}

type savingsSummaryView struct {
	Year          int     `json:"year,omitempty"`
	PeriodsTotal  int     `json:"periodsTotal"`
	AchievedCount int     `json:"achievedCount"`
	ExceededCount int     `json:"exceededCount"`
	MissedCount   int     `json:"missedCount"`
	AchieveRate   float64 `json:"achieveRate"`
	LongestStreak int     `json:"longestStreak"`
	TargetCents   int64   `json:"targetCents"`
	SavedCents    int64   `json:"savedCents"`
}

func summarizeSavingsPeriods(periods []model.FinanceSavingsPeriod, year int) savingsSummaryView {
	out := savingsSummaryView{Year: year}
	// periods 按时间倒序返回，翻转为正序计算连续达成。
	ordered := make([]model.FinanceSavingsPeriod, len(periods))
	for i := range periods {
		ordered[len(periods)-1-i] = periods[i]
	}
	streak := 0
	for _, p := range ordered {
		if p.Status == "planned" {
			continue
		}
		out.PeriodsTotal++
		out.TargetCents += p.TargetCents
		out.SavedCents += p.SavedCents
		switch p.Status {
		case "achieved", "exceeded":
			out.AchievedCount++
			if p.Status == "exceeded" {
				out.ExceededCount++
			}
			streak++
			if streak > out.LongestStreak {
				out.LongestStreak = streak
			}
		case "missed":
			out.MissedCount++
			streak = 0
		default:
			streak = 0
		}
	}
	if out.PeriodsTotal > 0 {
		out.AchieveRate = float64(out.AchievedCount) / float64(out.PeriodsTotal)
	}
	return out
}

func (s *Server) handleSavingsPeriodsList(w http.ResponseWriter, r *http.Request) {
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
	if !canReadSavingsGoal(u, goal) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "存钱目标不存在"))
		return
	}
	year := int(queryInt(r.URL.Query().Get("year")))
	items := make([]model.FinanceSavingsPeriod, 0)
	for _, p := range goal.Periods {
		if year > 0 {
			if len(p.PeriodStart) < 4 || p.PeriodStart[:4] != strconv.Itoa(year) {
				continue
			}
		}
		items = append(items, p)
	}
	summary := summarizeSavingsPeriods(items, year)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "summary": summary, "goalId": id, "year": year})
}

func (s *Server) handleSavingsGoalExportCSV(w http.ResponseWriter, r *http.Request) {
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
	if !canReadSavingsGoal(u, goal) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "存钱目标不存在"))
		return
	}
	year := int(queryInt(r.URL.Query().Get("year")))
	if year <= 0 {
		year, _, _ = finance.MonthOf(s.today())
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlEscape(fmt.Sprintf("savings-%d-%d.csv", id, year)))
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"目标", "期次", "目标金额", "存入金额", "状态"})
	for _, p := range goal.Periods {
		if len(p.PeriodStart) < 4 || p.PeriodStart[:4] != strconv.Itoa(year) {
			continue
		}
		_ = cw.Write(sanitizeCSVRow([]string{goal.Name, p.PeriodKey, finance.FormatYuan(p.TargetCents), finance.FormatYuan(p.SavedCents), savingsStatusLabel(p.Status)}))
	}
	cw.Flush()
	_ = s.store.WriteAudit(r.Context(), &u.ID, "finance.export.csv", "finance_savings_goal", &id,
		"导出存钱年度达成 CSV", map[string]any{"year": year, "goalId": id}, requestIDFrom(r))
	slog.Info("finance.savings.export", "user_id", u.ID, "goal_id", id, "year", year)
}

func (s *Server) handleSavingsDepositDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.DeleteSavingsDeposit(r.Context(), id, u.ID, isAdminUser(u)); err != nil {
		writeError(w, mapFinanceStoreError(err, "存入记录不存在"))
		return
	}
	slog.Info("finance.savings.deposit_deleted", "user_id", u.ID, "deposit_id", id)
	w.WriteHeader(http.StatusNoContent)
}
