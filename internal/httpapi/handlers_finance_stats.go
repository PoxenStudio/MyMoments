package httpapi

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

type statRow struct {
	Date          string
	Direction     string // expense | income
	AmountCents   int64
	Count         bool
	CategoryID    int64
	CategoryName  string
	ParentID      int64
	ParentName    string
	CreatorID     int64
	CreatorName   string
	BeneficiaryID int64
	Beneficiary   string
	BookType      string
	PaymentMethod string
	Tags          []string
	Merchant      string
	Source        string
	EntryID       int64
	Note          string
}

func statCategoryLabel(e model.FinanceEntry) string {
	if e.ParentCategoryName != "" {
		return e.ParentCategoryName + "/" + e.CategoryName
	}
	if e.CategoryName != "" {
		return e.CategoryName
	}
	if e.ObjectName != "" {
		return e.ObjectName
	}
	return "未分类"
}

func mapStatDirection(e model.FinanceEntry, favorIncluded bool) string {
	switch e.Direction {
	case "expense":
		return "expense"
	case "income":
		return "income"
	case "favor_return":
		if favorIncluded {
			return "expense"
		}
	case "favor_in":
		if favorIncluded {
			return "income"
		}
	}
	return ""
}

func buildStatRows(entries []model.FinanceEntry, favorIncluded bool, from, to string) []statRow {
	rows := make([]statRow, 0, len(entries))
	for _, e := range entries {
		dir := mapStatDirection(e, favorIncluded)
		if dir == "" {
			continue
		}
		base := statRow{
			Direction: dir, CategoryID: entryCategoryID(e), CategoryName: e.CategoryName,
			ParentName: e.ParentCategoryName, CreatorID: e.CreatedBy, CreatorName: e.CreatedByName,
			BookType: e.BookType, Source: e.Source, EntryID: e.ID, Tags: e.Tags,
		}
		if e.BeneficiaryUserID != nil {
			base.BeneficiaryID = *e.BeneficiaryUserID
		}
		base.Beneficiary = e.BeneficiaryName
		if e.PaymentMethod != nil {
			base.PaymentMethod = *e.PaymentMethod
		}
		if e.Merchant != nil {
			base.Merchant = *e.Merchant
		} else if e.Note != nil {
			base.Merchant = *e.Note
		} else if e.ObjectName != "" {
			base.Merchant = e.ObjectName
		}
		base.ParentID = entryParentCategoryID(e)
		if e.EntryDate >= from && e.EntryDate <= to {
			row := base
			row.Date = e.EntryDate
			row.AmountCents = e.AmountCents
			row.Count = true
			rows = append(rows, row)
		}
		if dir == "expense" && e.RefundCents > 0 {
			rdate := e.EntryDate
			if e.RefundDate != nil && *e.RefundDate != "" {
				rdate = *e.RefundDate
			}
			if rdate >= from && rdate <= to {
				row := base
				row.Date = rdate
				row.AmountCents = -e.RefundCents
				row.Count = false
				rows = append(rows, row)
			}
		}
	}
	return rows
}

func entryCategoryID(e model.FinanceEntry) int64 {
	if e.CategoryID != nil {
		return *e.CategoryID
	}
	return 0
}

func entryParentCategoryID(e model.FinanceEntry) int64 {
	if e.ParentCategoryID != nil {
		return *e.ParentCategoryID
	}
	return 0
}

type statBreakdownItem struct {
	Key         string              `json:"key"`
	Name        string              `json:"name"`
	AmountCents int64               `json:"amountCents"`
	Count       int                 `json:"count"`
	AvgCents    int64               `json:"avgCents"`
	Percent     float64             `json:"percent"`
	Children    []statBreakdownItem `json:"children,omitempty"`
}

func percentOf(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	return float64(part) / float64(total)
}

func sortBreakdown(items []statBreakdownItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].AmountCents == items[j].AmountCents {
			return items[i].Name < items[j].Name
		}
		return items[i].AmountCents > items[j].AmountCents
	})
}

func buildBreakdown(rows []statRow, dimension, memberBy string) ([]statBreakdownItem, int64) {
	type agg struct {
		amount int64
		count  int
		sub    map[string]*statBreakdownItem
	}
	groups := map[string]*agg{}
	names := map[string]string{}
	for _, r := range rows {
		if !r.Count {
			// 退款负项仍计入金额，不计笔数。
		}
		if dimension == "tag" {
			if len(r.Tags) == 0 {
				continue
			}
			for _, tag := range r.Tags {
				g := groups[tag]
				if g == nil {
					g = &agg{sub: map[string]*statBreakdownItem{}}
					groups[tag] = g
					names[tag] = "#" + tag
				}
				g.amount += r.AmountCents
				if r.Count {
					g.count++
				}
			}
			continue
		}
		var key, name string
		switch dimension {
		case "member":
			if memberBy == "creator" {
				key = fmt.Sprintf("%d", r.CreatorID)
				name = r.CreatorName
			} else {
				key = fmt.Sprintf("%d", r.BeneficiaryID)
				name = r.Beneficiary
				if r.BeneficiaryID == 0 {
					key = "none"
				}
			}
			if name == "" {
				name = "未指定"
			}
		case "book":
			key = r.BookType
			name = finance.BookLabels[r.BookType]
			if name == "" {
				name = r.BookType
			}
		case "payment":
			key = r.PaymentMethod
			name = finance.PaymentLabels[r.PaymentMethod]
			if name == "" {
				key = "none"
				name = "未选择"
			}
		case "merchant":
			key = r.Merchant
			name = r.Merchant
			if strings.TrimSpace(name) == "" {
				key = "none"
				name = "未填写"
			}
		default: // category
			if r.ParentID > 0 {
				key = fmt.Sprintf("%d", r.ParentID)
				name = r.ParentName
			} else if r.CategoryID > 0 {
				key = fmt.Sprintf("%d", r.CategoryID)
				name = r.CategoryName
			} else {
				key = "none"
				name = r.CategoryName
				if name == "" {
					name = "未分类"
				}
			}
			if name == "" {
				name = "未分类"
			}
		}
		g := groups[key]
		if g == nil {
			g = &agg{sub: map[string]*statBreakdownItem{}}
			groups[key] = g
			names[key] = name
		}
		g.amount += r.AmountCents
		if r.Count {
			g.count++
		}
		if dimension == "category" && r.ParentID > 0 && r.CategoryID > 0 {
			subKey := fmt.Sprintf("%d", r.CategoryID)
			sub := g.sub[subKey]
			if sub == nil {
				sub = &statBreakdownItem{Key: subKey, Name: r.CategoryName}
				g.sub[subKey] = sub
			}
			sub.AmountCents += r.AmountCents
			if r.Count {
				sub.Count++
			}
		}
	}
	var total int64
	for _, g := range groups {
		total += g.amount
	}
	items := make([]statBreakdownItem, 0, len(groups))
	for key, g := range groups {
		item := statBreakdownItem{Key: key, Name: names[key], AmountCents: g.amount, Count: g.count}
		if g.count > 0 {
			item.AvgCents = g.amount / int64(g.count)
		}
		if len(g.sub) > 0 {
			children := make([]statBreakdownItem, 0, len(g.sub))
			for _, sub := range g.sub {
				s := *sub
				if s.Count > 0 {
					s.AvgCents = s.AmountCents / int64(s.Count)
				}
				s.Percent = percentOf(s.AmountCents, item.AmountCents)
				children = append(children, s)
			}
			sortBreakdown(children)
			item.Children = children
		}
		items = append(items, item)
	}
	sortBreakdown(items)
	for i := range items {
		items[i].Percent = percentOf(items[i].AmountCents, total)
	}
	return items, total
}

func bucketKeyLabel(granularity, date string) (string, string, string, string) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date, date, date, date
	}
	switch granularity {
	case "day":
		return date, date, date, date
	case "week":
		offset := (int(t.Weekday()) + 6) % 7
		start := t.AddDate(0, 0, -offset)
		end := start.AddDate(0, 0, 6)
		y, w := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", y, w), start.Format("2006-01-02"), end.Format("2006-01-02"), fmt.Sprintf("%d年第%d周", y, w)
	case "quarter":
		q := (int(t.Month())-1)/3 + 1
		start := time.Date(t.Year(), time.Month((q-1)*3+1), 1, 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 3, -1)
		return fmt.Sprintf("%04d-Q%d", t.Year(), q), start.Format("2006-01-02"), end.Format("2006-01-02"), fmt.Sprintf("%d年Q%d", t.Year(), q)
	case "year":
		return fmt.Sprintf("%04d", t.Year()), fmt.Sprintf("%04d-01-01", t.Year()), fmt.Sprintf("%04d-12-31", t.Year()), fmt.Sprintf("%d年", t.Year())
	default: // month
		return date[:7], date[:7] + "-01", time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), fmt.Sprintf("%d年%d月", t.Year(), int(t.Month()))
	}
}

func shiftFinanceStatDate(date, granularity string, n int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	switch granularity {
	case "day":
		return t.AddDate(0, 0, n).Format("2006-01-02")
	case "week":
		return t.AddDate(0, 0, 7*n).Format("2006-01-02")
	case "quarter":
		return t.AddDate(0, 3*n, 0).Format("2006-01-02")
	case "year":
		return t.AddDate(n, 0, 0).Format("2006-01-02")
	default:
		return t.AddDate(0, n, 0).Format("2006-01-02")
	}
}

type statTrendPoint struct {
	Key           string   `json:"key"`
	Label         string   `json:"label"`
	Start         string   `json:"start"`
	End           string   `json:"end"`
	ExpenseCents  int64    `json:"expenseCents"`
	IncomeCents   int64    `json:"incomeCents"`
	PrevExpense   *int64   `json:"prevExpenseCents,omitempty"`
	PrevIncome    *int64   `json:"prevIncomeCents,omitempty"`
	ExpenseChange *float64 `json:"expenseChange,omitempty"`
	IncomeChange  *float64 `json:"incomeChange,omitempty"`
}

func sumRowsRange(rows []statRow, column string, start, end string) (int64, int64) {
	var expense, income int64
	for _, r := range rows {
		if r.Date < start || r.Date > end {
			continue
		}
		if r.Direction == "expense" {
			expense += r.AmountCents
		} else if r.Direction == "income" {
			income += r.AmountCents
		}
	}
	_ = column
	return expense, income
}

func buildTrend(rows, prevRows []statRow, from, to, granularity, compare string) []statTrendPoint {
	points := make([]statTrendPoint, 0)
	t, err := time.Parse("2006-01-02", from)
	if err != nil {
		return points
	}
	endT, err := time.Parse("2006-01-02", to)
	if err != nil {
		return points
	}
	cursor := t
	for i := 0; i < 400; i++ {
		if cursor.After(endT) {
			break
		}
		key, start, end, label := bucketKeyLabel(granularity, cursor.Format("2006-01-02"))
		expense, income := sumRowsRange(rows, "", start, end)
		pt := statTrendPoint{Key: key, Label: label, Start: start, End: end, ExpenseCents: expense, IncomeCents: income}
		if compare == "mom" || compare == "yoy" {
			shift := -1
			if compare == "yoy" {
				shift = -12
				if granularity == "year" {
					shift = -1
				} else if granularity == "quarter" {
					shift = -4
				}
			}
			pStart := shiftFinanceStatDate(start, granularity, shift)
			pEnd := shiftFinanceStatDate(end, granularity, shift)
			pe, pi := sumRowsRange(prevRows, "", pStart, pEnd)
			pt.PrevExpense = &pe
			pt.PrevIncome = &pi
			if pe != 0 {
				change := (float64(expense) - float64(pe)) / float64(pe)
				pt.ExpenseChange = &change
			}
			if pi != 0 {
				change := (float64(income) - float64(pi)) / float64(pi)
				pt.IncomeChange = &change
			}
		}
		points = append(points, pt)
		next, err := time.Parse("2006-01-02", end)
		if err != nil {
			break
		}
		cursor = next.AddDate(0, 0, 1)
	}
	return points
}

func (s *Server) handleFinanceStats(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope == "" {
		scope = "personal"
	}
	if scope != "personal" && scope != "household" {
		writeError(w, financeValidation("scope", "统计范围无效"))
		return
	}
	if scope == "household" && !isFinanceViewer(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "仅管理员与财务查看者可以查看家庭汇总"))
		return
	}
	year, month, _ := finance.MonthOf(s.today())
	from := q.Get("from")
	to := q.Get("to")
	if from == "" {
		from = fmt.Sprintf("%04d-%02d-01", year, month)
	}
	if to == "" {
		t := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC)
		to = t.Format("2006-01-02")
	}
	if !finance.ValidDate(from) || !finance.ValidDate(to) || to < from {
		writeError(w, financeValidation("from", "日期范围无效"))
		return
	}
	settings, err := s.store.GetBudgetSettings(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	domain := q.Get("domain")
	if domain == "" {
		domain = "family"
	}
	book := q.Get("book")
	bookFilter := book
	if scope == "household" {
		bookFilter = "household_all"
	}
	favorIncluded := settings.FavorInStats
	if domain == "favor" {
		favorIncluded = true
	}
	f := store.FinanceEntryFilter{
		ViewerID:      u.ID,
		IsAdmin:       isAdminUser(u) || scope == "household",
		Book:          bookFilter,
		Domain:        domain,
		CategoryID:    queryInt(q.Get("categoryId")),
		MemberID:      queryInt(q.Get("memberId")),
		MemberBy:      q.Get("memberBy"),
		Tag:           q.Get("tag"),
		Festival:      q.Get("festival"),
		PaymentMethod: q.Get("paymentMethod"),
		From:          from,
		To:            to,
		Keyword:       q.Get("keyword"),
	}
	if domain == "all" && !favorIncluded {
		f.Domain = "all"
	}
	entries, err := s.store.ListFinanceEntriesAll(r.Context(), f, 20000)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	rows := buildStatRows(entries, favorIncluded, from, to)

	compare := q.Get("compare")
	if compare == "" {
		compare = "none"
	}
	if compare != "none" && compare != "mom" && compare != "yoy" {
		writeError(w, financeValidation("compare", "对比方式无效"))
		return
	}
	var prevRows []statRow
	if compare != "none" {
		shift := -1
		if compare == "yoy" {
			shift = -12
		}
		pFrom := shiftMonthDate(from, shift)
		pTo := shiftMonthDate(to, shift)
		pf := f
		pf.From = pFrom
		pf.To = pTo
		pEntries, err := s.store.ListFinanceEntriesAll(r.Context(), pf, 20000)
		if err == nil {
			prevRows = buildStatRows(pEntries, favorIncluded, pFrom, pTo)
		}
	}

	granularity := q.Get("granularity")
	switch granularity {
	case "day", "week", "month", "quarter", "year":
	default:
		granularity = "month"
	}
	dimension := q.Get("dimension")
	switch dimension {
	case "category", "member", "book", "payment", "tag", "merchant", "domain":
	default:
		dimension = "category"
	}
	direction := q.Get("direction")
	if direction == "" {
		direction = "expense"
	}

	var totalExpense, totalIncome int64
	for _, row := range rows {
		if row.Direction == "expense" {
			totalExpense += row.AmountCents
		} else if row.Direction == "income" {
			totalIncome += row.AmountCents
		}
	}
	days := 0
	if t1, e1 := time.Parse("2006-01-02", from); e1 == nil {
		if t2, e2 := time.Parse("2006-01-02", to); e2 == nil {
			days = int(t2.Sub(t1).Hours()/24) + 1
		}
	}
	avgPerDay := int64(0)
	if days > 0 {
		avgPerDay = totalExpense / int64(days)
	}

	breakdownRows := make([]statRow, 0, len(rows))
	for _, row := range rows {
		if direction == "all" || row.Direction == direction {
			breakdownRows = append(breakdownRows, row)
		}
	}
	if dimension == "domain" {
		items := make([]statBreakdownItem, 0)
		byDomain := map[string]*statBreakdownItem{}
		for _, e := range entries {
			dir := mapStatDirection(e, favorIncluded)
			if dir == "" {
				continue
			}
			if direction != "all" && dir != direction {
				continue
			}
			key := e.Domain + ":" + e.Direction
			it := byDomain[key]
			if it == nil {
				it = &statBreakdownItem{Key: key, Name: finance.DomainLabels[e.Domain] + "·" + finance.DirectionLabels[e.Direction]}
				byDomain[key] = it
			}
			it.AmountCents += e.AmountCents
			it.Count++
		}
		var sum int64
		for _, it := range byDomain {
			sum += it.AmountCents
			items = append(items, *it)
		}
		for i := range items {
			items[i].Percent = percentOf(items[i].AmountCents, sum)
			if items[i].Count > 0 {
				items[i].AvgCents = items[i].AmountCents / int64(items[i].Count)
			}
		}
		sortBreakdown(items)
		writeJSON(w, http.StatusOK, map[string]any{
			"scope": scope, "from": from, "to": to, "rangeLabel": financeRangeLabel(u),
			"summary":   map[string]any{"expenseCents": totalExpense, "incomeCents": totalIncome, "balanceCents": totalIncome - totalExpense, "avgPerDayExpenseCents": avgPerDay, "days": days},
			"breakdown": map[string]any{"dimension": dimension, "items": items},
			"trend":     buildTrend(rows, prevRows, from, to, granularity, compare),
		})
		return
	}
	breakdown, breakdownTotal := buildBreakdown(breakdownRows, dimension, q.Get("memberBy"))

	// 支出 Top 10 单笔
	expenseRows := make([]statRow, 0)
	for _, row := range rows {
		if row.Direction == "expense" && row.Count && row.AmountCents > 0 {
			expenseRows = append(expenseRows, row)
		}
	}
	sort.SliceStable(expenseRows, func(i, j int) bool {
		if expenseRows[i].AmountCents == expenseRows[j].AmountCents {
			return expenseRows[i].Date > expenseRows[j].Date
		}
		return expenseRows[i].AmountCents > expenseRows[j].AmountCents
	})
	top10 := make([]map[string]any, 0, 10)
	for i, row := range expenseRows {
		if i >= 10 {
			break
		}
		top10 = append(top10, map[string]any{
			"entryId": row.EntryID, "date": row.Date, "categoryName": row.CategoryName,
			"parentCategoryName": row.ParentName, "amountCents": row.AmountCents, "merchant": row.Merchant,
		})
	}

	// 成员贡献
	byCreatorRows := make([]statRow, len(breakdownRows))
	copy(byCreatorRows, breakdownRows)
	byBeneficiaryRows := make([]statRow, len(breakdownRows))
	copy(byBeneficiaryRows, breakdownRows)
	contributionCreator, _ := buildBreakdown(byCreatorRows, "member", "creator")
	contributionBeneficiary, _ := buildBreakdown(byBeneficiaryRows, "member", "beneficiary")

	// 标签视图
	tagItems, _ := buildBreakdown(breakdownRows, "tag", "")

	// 固定支出占比
	var recurringExpense int64
	for _, row := range rows {
		if row.Direction == "expense" && row.Source == "recurring" {
			recurringExpense += row.AmountCents
		}
	}
	fixedShare := 0.0
	if totalExpense > 0 {
		fixedShare = float64(recurringExpense) / float64(totalExpense)
	}

	var compareSummary map[string]any
	if compare != "none" && prevRows != nil {
		var prevExpense, prevIncome int64
		for _, row := range prevRows {
			if row.Direction == "expense" {
				prevExpense += row.AmountCents
			} else if row.Direction == "income" {
				prevIncome += row.AmountCents
			}
		}
		cs := map[string]any{"mode": compare, "prevExpenseCents": prevExpense, "prevIncomeCents": prevIncome}
		if prevExpense != 0 {
			cs["expenseChange"] = (float64(totalExpense) - float64(prevExpense)) / float64(prevExpense)
		}
		if prevIncome != 0 {
			cs["incomeChange"] = (float64(totalIncome) - float64(prevIncome)) / float64(prevIncome)
		}
		compareSummary = cs
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scope": scope, "from": from, "to": to, "rangeLabel": financeRangeLabel(u),
		"summary": map[string]any{
			"expenseCents": totalExpense, "incomeCents": totalIncome, "balanceCents": totalIncome - totalExpense,
			"avgPerDayExpenseCents": avgPerDay, "days": days,
		},
		"breakdown": map[string]any{"dimension": dimension, "direction": direction, "total": breakdownTotal, "items": breakdown},
		"trend":     buildTrend(rows, prevRows, from, to, granularity, compare),
		"compare":   compareSummary,
		"top10":     top10,
		"memberContribution": map[string]any{
			"byCreator": contributionCreator, "byBeneficiary": contributionBeneficiary,
		},
		"tags": map[string]any{
			"items": tagItems, "taggedExpenseCents": sumBreakdown(tagItems),
			"untaggedExpenseCents": untaggedExpense(breakdownRows),
		},
		"fixedSharePercent": fixedShare,
		"favorInStats":      favorIncluded,
	})
}

func shiftMonthDate(date string, months int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	day := t.Day()
	total := t.Year()*12 + int(t.Month()) - 1 + months
	year := total / 12
	month := total%12 + 1
	last := finance.LastDayOfMonth(year, month)
	if day > last {
		day = last
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

func sumBreakdown(items []statBreakdownItem) int64 {
	var sum int64
	for _, it := range items {
		sum += it.AmountCents
	}
	return sum
}

func untaggedExpense(rows []statRow) int64 {
	var sum int64
	for _, r := range rows {
		if len(r.Tags) == 0 {
			sum += r.AmountCents
		}
	}
	return sum
}

var _ = model.FinanceEntry{}
