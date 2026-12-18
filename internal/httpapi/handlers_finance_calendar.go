package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

func financeRangeLabel(u *model.User) string {
	if isAdminUser(u) {
		return "全家（含成员个人账本）"
	}
	return "家庭账本 + 我的"
}

func calendarBaseFilter(u *model.User, q map[string][]string, from, to string) store.FinanceEntryFilter {
	get := func(k string) string {
		if v, ok := q[k]; ok && len(v) > 0 {
			return v[0]
		}
		return ""
	}
	domain := get("domain")
	if domain == "" {
		domain = "family"
	}
	return store.FinanceEntryFilter{
		ViewerID:       u.ID,
		IsAdmin:        isAdminUser(u),
		Book:           get("book"),
		Domain:         domain,
		Direction:      get("direction"),
		CategoryID:     queryInt(get("categoryId")),
		CategoryIDs:    queryIDList(get("categoryIds")),
		MemberID:       queryInt(get("memberId")),
		MemberBy:       get("memberBy"),
		Tag:            get("tag"),
		Festival:       get("festival"),
		PaymentMethod:  get("paymentMethod"),
		Keyword:        get("keyword"),
		MinAmountCents: queryInt(get("minAmountCents")),
		MaxAmountCents: queryInt(get("maxAmountCents")),
		From:           from,
		To:             to,
	}
}

func calendarSelectedDomains(raw string) (family, loan, favor bool) {
	switch strings.TrimSpace(raw) {
	case "", "family":
		return true, false, false
	case "all":
		return true, true, true
	}
	for _, part := range strings.Split(raw, ",") {
		switch strings.TrimSpace(part) {
		case "family":
			family = true
		case "loan":
			loan = true
		case "favor":
			favor = true
		case "all":
			return true, true, true
		}
	}
	if !family && !loan && !favor {
		family = true
	}
	return family, loan, favor
}

func (s *Server) calendarExchanges(r *http.Request, base store.FinanceEntryFilter, loan, favor bool, limit int) []model.FinanceEntry {
	exchanges := make([]model.FinanceEntry, 0)
	for _, sel := range []struct {
		domain string
		on     bool
	}{{"loan", loan}, {"favor", favor}} {
		if !sel.on {
			continue
		}
		ef := base
		ef.Domain = sel.domain
		ef.CategoryID = 0
		ef.CategoryIDs = nil
		ef.Festival = ""
		list, err := s.store.ListFinanceEntriesAll(r.Context(), ef, limit)
		if err == nil {
			exchanges = append(exchanges, list...)
		}
	}
	return exchanges
}

type calendarDayCell struct {
	Date         string `json:"date"`
	ExpenseCents int64  `json:"expenseCents"`
	IncomeCents  int64  `json:"incomeCents"`
	Count        int    `json:"count"`
}

type savingsMarker struct {
	GoalID        int64   `json:"goalId"`
	GoalName      string  `json:"goalName"`
	OwnerUserID   int64   `json:"ownerUserId"`
	OwnerName     string  `json:"ownerName"`
	Color         *string `json:"color"`
	Icon          *string `json:"icon"`
	Visibility    string  `json:"visibility"`
	PeriodKey     string  `json:"periodKey"`
	PeriodStart   string  `json:"periodStart"`
	PeriodEnd     string  `json:"periodEnd"`
	TargetCents   int64   `json:"targetCents"`
	SavedCents    int64   `json:"savedCents"`
	Status        string  `json:"status"`
	IsStart       bool    `json:"isStart"`
	IsEnd         bool    `json:"isEnd"`
	ViewingOthers bool    `json:"viewingOthers"`
}

func (s *Server) savingsMarkersForRange(r *http.Request, u *model.User, from, to string) ([]savingsMarker, error) {
	ctx := r.Context()
	goals, err := s.store.ListSavingsGoals(ctx, u.ID, isAdminUser(u))
	if err != nil {
		return nil, err
	}
	out := make([]savingsMarker, 0)
	for i := range goals {
		g := &goals[i]
		if g.Cycle == "once" {
			continue
		}
		if err := s.store.EnsureSavingsPeriods(ctx, g, s.today()); err != nil {
			continue
		}
		periods, err := s.store.ListSavingsPeriods(ctx, g.ID, nil)
		if err != nil {
			continue
		}
		for _, p := range periods {
			if p.PeriodEnd < from || p.PeriodStart > to {
				continue
			}
			out = append(out, savingsMarker{
				GoalID: g.ID, GoalName: g.Name, OwnerUserID: g.OwnerUserID, OwnerName: g.OwnerName,
				Color: g.Color, Icon: g.Icon, Visibility: g.Visibility, PeriodKey: p.PeriodKey,
				PeriodStart: p.PeriodStart, PeriodEnd: p.PeriodEnd, TargetCents: p.TargetCents, SavedCents: p.SavedCents,
				Status:        p.Status,
				IsStart:       p.PeriodStart >= from && p.PeriodStart <= to,
				IsEnd:         p.PeriodEnd >= from && p.PeriodEnd <= to,
				ViewingOthers: g.OwnerUserID != u.ID,
			})
		}
	}
	return out, nil
}

func (s *Server) handleFinanceCalendar(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	today := s.today()
	monthRaw := strings.TrimSpace(r.URL.Query().Get("month"))
	if monthRaw == "" {
		monthRaw = today[:7]
	}
	t, err := time.Parse("2006-01", monthRaw)
	if err != nil {
		writeError(w, badRequest("month 格式需为 YYYY-MM"))
		return
	}
	year, month := t.Year(), int(t.Month())
	from := fmt.Sprintf("%04d-%02d-01", year, month)
	to := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	f := calendarBaseFilter(u, r.URL.Query(), from, to)
	familySel, loanSel, favorSel := calendarSelectedDomains(r.URL.Query().Get("domain"))
	entries := make([]model.FinanceEntry, 0)
	if familySel {
		f.Domain = "family"
		entries, err = s.store.ListFinanceEntriesAll(r.Context(), f, 20000)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
	}
	dayMap := map[string]*calendarDayCell{}
	day := func(date string) *calendarDayCell {
		c := dayMap[date]
		if c == nil {
			c = &calendarDayCell{Date: date}
			dayMap[date] = c
		}
		return c
	}
	for _, e := range entries {
		if e.EntryDate >= from && e.EntryDate <= to {
			c := day(e.EntryDate)
			c.Count++
			switch e.Direction {
			case "expense":
				c.ExpenseCents += e.AmountCents
			case "income":
				c.IncomeCents += e.AmountCents
			}
		}
		if e.Direction == "expense" && e.RefundCents > 0 {
			rdate := e.EntryDate
			if e.RefundDate != nil && *e.RefundDate != "" {
				rdate = *e.RefundDate
			}
			if rdate >= from && rdate <= to {
				day(rdate).ExpenseCents -= e.RefundCents
			}
		}
	}
	days := make([]calendarDayCell, 0, len(dayMap))
	var totalExpense, totalIncome int64
	for _, c := range dayMap {
		days = append(days, *c)
		totalExpense += c.ExpenseCents
		totalIncome += c.IncomeCents
	}
	settings, err := s.store.GetBudgetSettings(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	budget := map[string]any{"enabled": settings.Enabled, "hasBudget": false}
	if settings.Enabled {
		bm, err := s.store.GetBudgetMonth(r.Context(), year, month, &u.ID)
		if err == nil {
			used := 0
			if bm.TotalBudgetCents > 0 && bm.TotalSpentCents > 0 {
				used = int(float64(bm.TotalSpentCents) / float64(bm.TotalBudgetCents) * 100)
			}
			budget = map[string]any{
				"enabled": true, "hasBudget": bm.TotalBudgetCents > 0,
				"year": bm.Year, "month": bm.Month,
				"baseCents": bm.BaseCents, "baseSpentCents": bm.BaseSpentCents,
				"festivalBudgetCents": bm.FestivalBudgetCents, "festivalSpentCents": bm.FestivalSpentCents,
				"totalBudgetCents": bm.TotalBudgetCents, "totalSpentCents": bm.TotalSpentCents,
				"remainingCents": bm.TotalBudgetCents - bm.TotalSpentCents,
				"usedPercent":    used, "overspent": bm.TotalSpentCents > bm.TotalBudgetCents,
				"festivals": bm.Festivals, "ignoredFestivalMarks": bm.IgnoredFestivalMarks,
				"isPast": bm.IsPast, "isFuture": bm.IsFuture, "canManage": canManageBudget(u),
			}
		}
	}
	savings, err := s.savingsMarkersForRange(r, u, from, to)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	resp := map[string]any{
		"month":      fmt.Sprintf("%04d-%02d", year, month),
		"from":       from,
		"to":         to,
		"today":      today,
		"rangeLabel": financeRangeLabel(u),
		"days":       days,
		"summary": map[string]int64{
			"expenseCents": totalExpense, "incomeCents": totalIncome, "balanceCents": totalIncome - totalExpense,
		},
		"budget":  budget,
		"savings": savings,
	}
	if r.URL.Query().Get("includeExchanges") == "1" && (loanSel || favorSel) {
		resp["exchanges"] = s.calendarExchanges(r, f, loanSel, favorSel, 5000)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleFinanceCalendarDay(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	date := strings.TrimSpace(r.URL.Query().Get("date"))
	if !finance.ValidDate(date) {
		writeError(w, badRequest("date 格式需为 YYYY-MM-DD"))
		return
	}
	f := calendarBaseFilter(u, r.URL.Query(), date, date)
	familySel, loanSel, favorSel := calendarSelectedDomains(r.URL.Query().Get("domain"))
	var err error
	entries := make([]model.FinanceEntry, 0)
	if familySel {
		f.Domain = "family"
		entries, err = s.store.ListFinanceEntriesAll(r.Context(), f, 5000)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
	}
	var expense, income int64
	for i := range entries {
		e := &entries[i]
		switch e.Direction {
		case "expense":
			expense += e.AmountCents
			if e.RefundCents > 0 {
				rdate := e.EntryDate
				if e.RefundDate != nil && *e.RefundDate != "" {
					rdate = *e.RefundDate
				}
				if rdate == date {
					expense -= e.RefundCents
				}
			}
		case "income":
			income += e.AmountCents
		}
	}
	savings, err := s.savingsMarkersForRange(r, u, date, date)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	resp := map[string]any{
		"date":         date,
		"entries":      entries,
		"expenseCents": expense,
		"incomeCents":  income,
		"balanceCents": income - expense,
		"savings":      savings,
		"rangeLabel":   financeRangeLabel(u),
	}
	if r.URL.Query().Get("includeExchanges") == "1" && (loanSel || favorSel) {
		resp["exchanges"] = s.calendarExchanges(r, f, loanSel, favorSel, 1000)
	}
	writeJSON(w, http.StatusOK, resp)
}
