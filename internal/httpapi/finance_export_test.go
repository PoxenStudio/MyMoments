package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func callRaw(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (int, string, string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), string(raw)
}

func firstExpenseCategory(t *testing.T, base string, admin *http.Client) int64 {
	t.Helper()
	_, meta := call(t, admin, http.MethodGet, base+"/finance/meta", nil)
	for _, raw := range meta["categories"].([]any) {
		c := raw.(map[string]any)
		if c["appliesTo"] == "expense" {
			return int64(c["id"].(float64))
		}
	}
	t.Fatal("expense category not found")
	return 0
}

func TestFinanceCalendarFiltersAndPinnedCategories(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	date := todayString()
	month := date[:7]
	status, meta := call(t, admin, http.MethodGet, base+"/finance/meta", nil)
	if status != http.StatusOK {
		t.Fatalf("meta: %d %v", status, meta)
	}
	pinned, ok := meta["pinnedCategoryIds"].([]any)
	if !ok || len(pinned) != 6 {
		t.Fatalf("expected 6 default pinned categories, got %v", meta["pinnedCategoryIds"])
	}
	catID := firstExpenseCategory(t, base, admin)
	for _, amount := range []int64{80000, 120000} {
		st, body := call(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
			"bookType": "family", "domain": "family", "direction": "expense", "categoryId": catID,
			"amountCents": amount, "entryDate": date,
		})
		if st != http.StatusCreated {
			t.Fatalf("create entry %d: %d %v", amount, st, body)
		}
	}
	st, cal := call(t, admin, http.MethodGet, base+"/finance/calendar?month="+month+"&domain=family&minAmountCents=100000", nil)
	if st != http.StatusOK {
		t.Fatalf("calendar filter: %d %v", st, cal)
	}
	summary := cal["summary"].(map[string]any)
	if summary["expenseCents"].(float64) != 120000 {
		t.Fatalf("expected only 1200.00 after min amount filter, got %v", summary["expenseCents"])
	}
	st, cal = call(t, admin, http.MethodGet, base+"/finance/calendar?month="+month+"&domain=family&maxAmountCents=100000", nil)
	if st != http.StatusOK {
		t.Fatalf("calendar max filter: %d %v", st, cal)
	}
	summary = cal["summary"].(map[string]any)
	if summary["expenseCents"].(float64) != 80000 {
		t.Fatalf("expected only 800.00 after max amount filter, got %v", summary["expenseCents"])
	}
}

func TestFinanceEntriesExportCSVColumnsAndInjection(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	catID := firstExpenseCategory(t, base, admin)
	date := todayString()
	status, created := call(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "expense", "categoryId": catID,
		"amountCents": 12345, "entryDate": date, "merchant": "=cmd|' /C calc'!A0", "note": "@sum(1)",
	})
	if status != http.StatusCreated {
		t.Fatalf("create entry: %d %v", status, created)
	}
	status, contentType, body := callRaw(t, admin, http.MethodGet, base+"/finance/entries/export.csv", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("export: %d %s", status, body)
	}
	if !strings.HasPrefix(contentType, "text/csv") {
		t.Fatalf("unexpected content type %s", contentType)
	}
	lines := strings.Split(strings.TrimPrefix(body, "\uFEFF"), "\r\n")
	wantHeader := "日期,记账类别,资金方向,大类,子类,金额,账本,支付方式,受益成员,商家/对方,备注,标签,占用节日,来源,记账人"
	if lines[0] != wantHeader {
		t.Fatalf("csv header mismatch:\n got %s\nwant %s", lines[0], wantHeader)
	}
	row := lines[1]
	if !strings.Contains(row, `'=cmd|`) {
		t.Fatalf("formula in merchant not escaped: %s", row)
	}
	if !strings.Contains(row, `'@sum(1)`) {
		t.Fatalf("formula in note not escaped: %s", row)
	}
	if !strings.Contains(row, "123.45") {
		t.Fatalf("amount should be plain number: %s", row)
	}
}

func TestFinanceEntriesExportTooLarge(t *testing.T) {
	ts, admin, st := newTestServerWithStore(t, nil)
	base := ts.URL + "/api/v1"
	status, body := call(t, admin, http.MethodPost, base+"/setup", map[string]any{
		"username": "admin", "displayName": "管理员", "password": "password12345",
	})
	if status != http.StatusCreated {
		t.Fatalf("setup: %d %v", status, body)
	}
	adminID := int64(body["user"].(map[string]any)["id"].(float64))
	catID := firstExpenseCategory(t, base, admin)
	now := time.Now().Unix()
	if _, err := st.DB.ExecContext(context.Background(), `WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x < 50001)
		INSERT INTO finance_entries (book_type, created_by, domain, direction, category_id, amount_cents, entry_date, created_at, updated_at)
		SELECT 'family', ?, 'family', 'expense', ?, 100, ?, ?, ? FROM seq`, adminID, catID, todayString(), now, now); err != nil {
		t.Fatalf("seed entries: %v", err)
	}
	status, _, resp := callRaw(t, admin, http.MethodGet, base+"/finance/entries/export.csv", nil, nil)
	if status != http.StatusUnprocessableEntity || !strings.Contains(resp, "finance_export_too_large") {
		t.Fatalf("expected export too large, got %d %s", status, resp)
	}
}

func TestFinanceIdempotencyKeyRejectsDifferentBody(t *testing.T) {
	base, admin, _ := setupHousehold(t)
	catID := firstExpenseCategory(t, base, admin)
	date := todayString()
	headers := map[string]string{"Idempotency-Key": "export-test-key"}
	status, _, body := callRaw(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "expense", "categoryId": catID,
		"amountCents": 100, "entryDate": date,
	}, headers)
	if status != http.StatusCreated {
		t.Fatalf("first create: %d %s", status, body)
	}
	status, _, body = callRaw(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "expense", "categoryId": catID,
		"amountCents": 200, "entryDate": date,
	}, headers)
	if status != http.StatusConflict || !strings.Contains(body, "finance_idempotency_conflict") {
		t.Fatalf("expected 409 conflict, got %d %s", status, body)
	}
	status, _, body = callRaw(t, admin, http.MethodPost, base+"/finance/entries", map[string]any{
		"bookType": "family", "domain": "family", "direction": "expense", "categoryId": catID,
		"amountCents": 100, "entryDate": date,
	}, headers)
	if status != http.StatusCreated {
		t.Fatalf("same body should replay: %d %s", status, body)
	}
}
