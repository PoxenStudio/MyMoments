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

// handleFinanceExchangeSummary 返回对象的往来汇总。
func (s *Server) handleFinanceExchangeSummary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ExchangeFilter{
		Domain:     q.Get("domain"),
		ObjectType: q.Get("objectType"),
		ObjectID:   queryInt(q.Get("objectId")),
		Status:     q.Get("status"),
		From:       q.Get("from"),
		To:         q.Get("to"),
	}
	if f.From != "" && !finance.ValidDate(f.From) {
		writeError(w, badRequest("from 日期格式需为 YYYY-MM-DD"))
		return
	}
	if f.To != "" && !finance.ValidDate(f.To) {
		writeError(w, badRequest("to 日期格式需为 YYYY-MM-DD"))
		return
	}
	items, err := s.store.ExchangeSummaries(r.Context(), f)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	var totalReceivable, totalPayable, totalFavor int64
	var favorCount int
	for _, p := range items {
		totalReceivable += p.PendingReceivableCents
		totalPayable += p.PendingPayableCents
		totalFavor += p.PendingFavorInCents
		favorCount += p.PendingFavorCount
	}
	year, _, _ := finance.MonthOf(s.today())
	loanStats, err := s.store.LoanYearStats(r.Context(), year)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": map[string]any{
			"pendingReceivableCents": totalReceivable,
			"pendingPayableCents":    totalPayable,
			"pendingFavorInCents":    totalFavor,
			"pendingFavorCount":      favorCount,
		},
		"loanYearStats": loanStats,
		"year":          year,
	})
}

// handleFinanceExchangeSettle 勾清目标记录。
func (s *Server) handleFinanceExchangeSettle(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	if !canSettleExchange(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有勾清该记录的权限"))
		return
	}
	var in struct {
		SourceEntryIds []int64 `json:"sourceEntryIds"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if len(in.SourceEntryIds) == 0 {
		writeError(w, financeValidation("sourceEntryIds", "请选择用于勾清的记录"))
		return
	}
	// 逐条按创建顺序需要勾清金额不能超过待勾清；调用方按 source 金额计划
	warnings, err := s.store.CreateExchangeLinks(r.Context(), id, in.SourceEntryIds, u, requestIDFrom(r))
	if err != nil {
		if errors.Is(err, store.ErrValidation) {
			writeError(w, financeValidation("sourceEntryIds", "勾清对象与目标不匹配或记录类型不正确"))
			return
		}
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	slog.Info("finance.exchange.settled", "user_id", u.ID, "target_entry_id", id, "source_ids", in.SourceEntryIds)
	writeJSON(w, http.StatusOK, map[string]any{"entry": updated, "warnings": warnings})
}

// handleFinanceExchangeClear 清除目标的勾清关系（含手动整体结清）。
func (s *Server) handleFinanceExchangeClear(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	if !canSettleExchange(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有清除勾清的权限"))
		return
	}
	var in struct {
		SourceEntryIds []int64 `json:"sourceEntryIds"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &in); err != nil {
			writeError(w, err)
			return
		}
	}
	if err := s.store.ClearExchangeLinks(r.Context(), id, in.SourceEntryIds, u, requestIDFrom(r)); err != nil {
		if errors.Is(err, store.ErrValidation) {
			writeError(w, financeValidation("sourceEntryIds", "勾清对象不匹配或记录类型不正确"))
			return
		}
		writeError(w, mapFinanceStoreError(err, "记录不存在"))
		return
	}
	updated, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	slog.Info("finance.exchange.cleared", "user_id", u.ID, "target_entry_id", id)
	writeJSON(w, http.StatusOK, map[string]any{"entry": updated})
}

func exchangeStatusLabel(e model.FinanceEntry) string {
	switch e.ExchangeState {
	case "settled":
		return "已勾清"
	case "partial":
		return "部分勾清"
	default:
		return "未勾清"
	}
}

func exchangeDirectionLabel(e model.FinanceEntry) string {
	if e.Domain == "loan" {
		if e.Direction == "borrow" {
			return "借"
		}
		return "还"
	}
	if e.Direction == "favor_in" {
		return "入"
	}
	return "还"
}

// handleFinanceExchangeExportCSV 导出往来台账 CSV。
func (s *Server) handleFinanceExchangeExportCSV(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query()
	f := store.ExchangeFilter{
		Domain:     q.Get("domain"),
		ObjectType: q.Get("objectType"),
		ObjectID:   queryInt(q.Get("objectId")),
		Status:     q.Get("status"),
		From:       q.Get("from"),
		To:         q.Get("to"),
	}
	items, err := s.store.ExchangeSummaries(r.Context(), f)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	ids := make([]int64, 0)
	for _, p := range items {
		for _, rec := range p.Records {
			ids = append(ids, rec.ID)
		}
	}
	settleTimes, err := s.store.GetExchangeSettleTimes(r.Context(), ids)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''exchanges-"+s.today()+".csv")
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"对方", "方向", "金额", "事由", "日期", "状态", "勾清时间"})
	loc := time.Local
	for _, p := range items {
		for _, e := range p.Records {
			reason := ""
			if e.FavorReason != nil {
				reason = *e.FavorReason
			} else if e.Note != nil {
				reason = *e.Note
			}
			settledAt := ""
			if e.ExchangeState == "settled" {
				if e.ManualSettledAt != nil {
					settledAt = time.Unix(*e.ManualSettledAt, 0).In(loc).Format("2006-01-02 15:04:05")
				} else if ts, ok := settleTimes[e.ID]; ok && ts > 0 {
					settledAt = time.Unix(ts, 0).In(loc).Format("2006-01-02 15:04:05")
				}
			}
			_ = cw.Write(sanitizeCSVRow([]string{p.ObjectName, exchangeDirectionLabel(e), finance.FormatYuan(e.AmountCents), reason, e.EntryDate, exchangeStatusLabel(e), settledAt}))
		}
	}
	cw.Flush()
	_ = s.store.WriteAudit(r.Context(), &u.ID, "finance.export.csv", "finance_exchange", nil,
		"导出来往台账 CSV", map[string]any{"domain": f.Domain, "status": f.Status, "from": f.From, "to": f.To}, requestIDFrom(r))
}

// handleMemberFinanceTab 返回成员详情页的财务信息页签数据。
func (s *Server) handleMemberFinanceTab(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.store.GetUserByID(r.Context(), id); err != nil {
		writeError(w, notFound("成员不存在"))
		return
	}
	q := r.URL.Query()
	today := s.today()
	year, _, _ := finance.MonthOf(today)
	from := q.Get("from")
	to := q.Get("to")
	if from == "" && to == "" {
		from = fmt.Sprintf("%04d-01-01", year)
		to = fmt.Sprintf("%04d-12-31", year)
	}
	if from != "" && !finance.ValidDate(from) {
		writeError(w, badRequest("from 日期格式需为 YYYY-MM-DD"))
		return
	}
	if to != "" && !finance.ValidDate(to) {
		writeError(w, badRequest("to 日期格式需为 YYYY-MM-DD"))
		return
	}
	summary, err := s.store.ExchangePartySummary(r.Context(), "user", id, store.ExchangeFilter{
		Domain: q.Get("domain"), From: from, To: to,
	})
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	_ = u
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary, "hasRecords": summary.HasRecords})
}

// handleContactFinanceTab 返回联系人详情页的财务信息页签数据。
func (s *Server) handleContactFinanceTab(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	c, err := s.store.GetContact(r.Context(), id)
	if err != nil || !canReadContact(u, c) {
		writeError(w, notFound("联系人不存在"))
		return
	}
	q := r.URL.Query()
	today := s.today()
	year, _, _ := finance.MonthOf(today)
	from := q.Get("from")
	to := q.Get("to")
	if from == "" && to == "" {
		from = fmt.Sprintf("%04d-01-01", year)
		to = fmt.Sprintf("%04d-12-31", year)
	}
	summary, err := s.store.ExchangePartySummary(r.Context(), "contact", id, store.ExchangeFilter{
		Domain: q.Get("domain"), From: from, To: to,
	})
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": summary, "hasRecords": summary.HasRecords})
}

func parsePathInt(v string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	return n
}
