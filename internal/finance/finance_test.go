package finance

import "testing"

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }

func TestValidEntryCombination(t *testing.T) {
	cases := []struct {
		domain, direction string
		stance            *string
		wantErr           bool
	}{
		{"family", "expense", nil, false},
		{"family", "income", nil, false},
		{"family", "transfer", nil, false},
		{"family", "borrow", nil, true},
		{"loan", "borrow", strPtr("receivable"), false},
		{"loan", "borrow", strPtr("payable"), false},
		{"loan", "borrow", nil, true},
		{"loan", "return", strPtr("receivable"), false},
		{"loan", "return", strPtr("bad"), true},
		{"favor", "favor_in", nil, false},
		{"favor", "favor_return", nil, false},
		{"favor", "expense", nil, true},
		{"unknown", "expense", nil, true},
	}
	for _, c := range cases {
		err := ValidEntryCombination(c.domain, c.direction, c.stance)
		if (err != nil) != c.wantErr {
			t.Errorf("%s/%s stance=%v: err=%v wantErr=%v", c.domain, c.direction, c.stance, err, c.wantErr)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	tags, err := NormalizeTags([]string{" 日常 ", "#孩子", "日常", ""})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tags) != 2 || tags[0] != "日常" || tags[1] != "孩子" {
		t.Fatalf("unexpected tags: %v", tags)
	}
	if _, err := NormalizeTags([]string{"a", "b", "c", "d", "e", "f"}); err == nil {
		t.Fatal("expected error for more than 5 tags")
	}
}

func TestFormatYuan(t *testing.T) {
	if got := FormatYuan(123456); got != "1234.56" {
		t.Fatalf("got %q", got)
	}
	if got := FormatYuan(-5); got != "-0.05" {
		t.Fatalf("got %q", got)
	}
	if got := FormatYuanDisplay(123456789); got != "¥1,234,567.89" {
		t.Fatalf("got %q", got)
	}
}

func TestGenerateOccurrencesMonthly(t *testing.T) {
	tpl := RecurTemplate{
		RecurUnit: "month", IntervalN: 1, DayOfMonth: intPtr(31), StartDate: "2026-01-15",
		EndType: "count", MaxOccurrences: intPtr(4),
	}
	occ := GenerateOccurrences(tpl, "2026-01-01", "2026-12-31")
	if len(occ) != 4 {
		t.Fatalf("expected 4 occurrences, got %d: %+v", len(occ), occ)
	}
	wantDates := []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"}
	for i, want := range wantDates {
		if occ[i].Date != want {
			t.Errorf("occurrence %d: got %s want %s", i, occ[i].Date, want)
		}
	}
	if occ[0].PeriodKey != "2026-01" {
		t.Errorf("period key: got %s", occ[0].PeriodKey)
	}
}

func TestGenerateOccurrencesWeeklyAndEndDate(t *testing.T) {
	tpl := RecurTemplate{
		RecurUnit: "week", IntervalN: 1, Weekday: intPtr(1), StartDate: "2026-01-05",
		EndType: "until_date", EndDate: strPtr("2026-01-19"),
	}
	occ := GenerateOccurrences(tpl, "2026-01-01", "2026-02-01")
	if len(occ) != 3 {
		t.Fatalf("expected 3 occurrences, got %d: %+v", len(occ), occ)
	}
	if occ[0].PeriodKey != "2026-W02" {
		t.Errorf("unexpected period key %s", occ[0].PeriodKey)
	}
	next, ok := NextOccurrence(tpl, "2026-01-19")
	if ok {
		t.Fatalf("expected no next occurrence, got %+v", next)
	}
}

func TestSavingsPeriodsAndStatus(t *testing.T) {
	spans := SavingsPeriods("monthly", "2026-01-10", "2026-01-01", "2026-03-31")
	if len(spans) != 3 {
		t.Fatalf("expected 3 spans, got %d: %+v", len(spans), spans)
	}
	if spans[0].PeriodStart != "2026-01-10" || spans[0].PeriodEnd != "2026-02-09" {
		t.Fatalf("unexpected first span: %+v", spans[0])
	}
	span := SavingsPeriodSpan{PeriodKey: "2026-01", PeriodStart: "2026-01-10", PeriodEnd: "2026-02-09"}
	if got := ComputePeriodStatus(span, 1000, 1000, nil, "2026-01-20"); got != "achieved" {
		t.Errorf("got %s", got)
	}
	if got := ComputePeriodStatus(span, 1000, 1500, nil, "2026-01-20"); got != "exceeded" {
		t.Errorf("got %s", got)
	}
	if got := ComputePeriodStatus(span, 1000, 200, nil, "2026-02-10"); got != "missed" {
		t.Errorf("got %s", got)
	}
	if got := ComputePeriodStatus(span, 1000, 200, nil, "2026-01-20"); got != "active" {
		t.Errorf("got %s", got)
	}
	if got := ComputePeriodStatus(span, 1000, 200, strPtr("achieved"), "2026-02-20"); got != "achieved" {
		t.Errorf("manual achieved: got %s", got)
	}
}

func TestPlanSettlementCapsAndBreaks(t *testing.T) {
	rcv := "receivable"
	sources := []ExchangeSource{
		{ID: 1, Domain: "loan", Direction: "return", Stance: &rcv, ObjectType: "user", ObjectID: 2, AmountCents: 300},
		{ID: 2, Domain: "loan", Direction: "return", Stance: &rcv, ObjectType: "user", ObjectID: 2, AmountCents: 500},
	}
	plans, err := PlanSettlement(600, sources)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(plans) != 2 || plans[0].AmountCents != 300 || plans[1].AmountCents != 300 || !plans[1].Capped {
		t.Fatalf("unexpected plans: %+v", plans)
	}
	if _, err := PlanSettlement(0, sources); err == nil {
		t.Fatal("expected error for settled target")
	}
	if _, err := PlanSettlement(100, []ExchangeSource{{ID: 3, Domain: "loan", Direction: "return", ObjectType: "user", ObjectID: 2, AmountCents: 100, Linked: true}}); err == nil {
		t.Fatal("expected error for linked source")
	}
}

func TestExchangeStateAndParty(t *testing.T) {
	if got := ExchangeState(100, 0, false); got != "unsettled" {
		t.Errorf("got %s", got)
	}
	if got := ExchangeState(100, 40, false); got != "partial" {
		t.Errorf("got %s", got)
	}
	if got := ExchangeState(100, 100, false); got != "settled" {
		t.Errorf("got %s", got)
	}
	if got := ExchangeState(100, 0, true); got != "settled" {
		t.Errorf("manual: got %s", got)
	}
	rcv := "receivable"
	target := ExchangeTarget{Domain: "loan", Direction: "borrow", Stance: &rcv, ObjectType: "user", ObjectID: 7}
	source := ExchangeTarget{Domain: "loan", Direction: "return", Stance: &rcv, ObjectType: "user", ObjectID: 7}
	if !IsExchangeTarget(target.Domain, target.Direction) || !IsExchangeSource(source.Domain, source.Direction) {
		t.Fatal("expected loan borrow/return exchange role")
	}
	if !SameExchangeParty(target, source) {
		t.Fatal("expected same party")
	}
}

func TestFestivals(t *testing.T) {
	if _, ok := FestivalByKey("spring_festival"); !ok {
		t.Fatal("spring festival missing")
	}
	date, err := FestivalDate(2026, "mid_autumn")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if date == "" || !ValidDate(date) {
		t.Fatalf("invalid date %q", date)
	}
	if _, err := FestivalDate(2026, "not_exists"); err == nil {
		t.Fatal("expected error for unknown festival")
	}
	month, err := FestivalMonth(2026, "mid_autumn")
	if err != nil || month < 1 || month > 12 {
		t.Fatalf("unexpected month %d err %v", month, err)
	}
}
