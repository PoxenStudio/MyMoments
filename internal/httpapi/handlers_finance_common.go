package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mymoments/internal/finance"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

func financeErr(status int, code, msg string, fields ...FieldError) *APIError {
	return &APIError{Status: status, Code: code, Message: msg, Fields: fields}
}

func financeValidation(field, reason string) *APIError {
	return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", reason, FieldError{Field: field, Reason: reason})
}

func mapFinanceStoreError(err error, notFoundMsg string) *APIError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		if notFoundMsg == "" {
			notFoundMsg = "记录不存在"
		}
		return financeErr(http.StatusNotFound, "finance_entry_not_found", notFoundMsg)
	case errors.Is(err, store.ErrForbidden):
		return financeErr(http.StatusForbidden, "finance_forbidden", "没有执行该操作的权限")
	case errors.Is(err, store.ErrValidation), errors.Is(err, store.ErrInvalidAllocation):
		return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", "填写内容不符合要求")
	case errors.Is(err, store.ErrAlreadySettled):
		return financeErr(http.StatusConflict, "finance_already_settled", "该记录已勾清")
	case errors.Is(err, store.ErrPeriodLocked):
		return financeErr(http.StatusConflict, "finance_period_locked", "已过去的月份不可修改")
	case errors.Is(err, store.ErrQuotaExceeded):
		return financeErr(http.StatusUnprocessableEntity, "finance_quota_exceeded", "数量已达上限，请先整理或结束部分项目")
	case errors.Is(err, store.ErrConflict):
		return financeErr(http.StatusConflict, "finance_conflict", "记录已存在或已被修改")
	case errors.Is(err, store.ErrEntryHasSavings):
		return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", "目标已有存入记录，可改为结束目标")
	case errors.Is(err, store.ErrBuiltinCategory):
		return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", "内置归类不可删除")
	case errors.Is(err, store.ErrCategoryInUse):
		return financeErr(http.StatusConflict, "finance_conflict", "归类正在被使用，请先迁移到其他归类")
	case errors.Is(err, store.ErrCategoryHasChild):
		return financeErr(http.StatusConflict, "finance_conflict", "请先处理该归类下的子归类")
	case errors.Is(err, store.ErrCategoryBadTarget):
		return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", "目标归类无效")
	case errors.Is(err, store.ErrCategoryConflict):
		return financeErr(http.StatusUnprocessableEntity, "finance_validation_failed", "同方向同层级已有同名归类或归类信息无效")
	default:
		return serverError(err)
	}
}

func manualSettleError(err error) *APIError {
	if errors.Is(err, store.ErrAlreadySettled) {
		return financeErr(http.StatusConflict, "finance_already_settled", "该记录已有勾清关联，请先清除勾清")
	}
	if errors.Is(err, store.ErrValidation) {
		return financeValidation("entryId", "仅未勾清的借/入记录或含待办的账目可手动结清")
	}
	return mapFinanceStoreError(err, "记录不存在")
}

func sanitizeCSVValue(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}

func sanitizeCSVRow(row []string) []string {
	for i := range row {
		row[i] = sanitizeCSVValue(row[i])
	}
	return row
}

func trimPtr(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}

func (s *Server) validateFinanceEntry(ctx context.Context, u *model.User, e *model.FinanceEntry, existing bool, prev *model.FinanceEntry) *APIError {
	today := s.today()
	if e.Domain == "" {
		e.Domain = "family"
	}
	if e.BookType == "" {
		e.BookType = "personal"
	}
	if e.BookType != "personal" && e.BookType != "family" {
		return financeValidation("bookType", "账本类型无效")
	}
	if e.Domain == "loan" || e.Domain == "favor" {
		e.BookType = "family"
	}
	if e.Domain != "family" && e.BookType != "family" {
		return financeValidation("bookType", "借还与往来强制归入家庭账本")
	}
	if e.Direction == "" {
		return financeValidation("direction", "请选择资金方向")
	}
	e.Stance = trimPtr(e.Stance)
	if e.Stance != nil && *e.Stance == "" {
		e.Stance = nil
	}
	if e.Domain == "family" {
		e.Stance = nil
	}
	if err := finance.ValidEntryCombination(e.Domain, e.Direction, e.Stance); err != nil {
		return financeValidation("direction", err.Error())
	}
	if e.AmountCents <= 0 || e.AmountCents > finance.MaxAmountCents {
		return financeValidation("amountCents", "请输入 0.01 到 9,999,999.99 之间的金额")
	}
	if e.RefundCents < 0 || e.RefundCents > e.AmountCents {
		return financeValidation("refundCents", "退款金额不能超过账目金额")
	}
	if e.RefundCents > 0 {
		if e.Domain != "family" || e.Direction != "expense" {
			return financeValidation("refundCents", "只有家庭类别的支出可以退款")
		}
		if e.RefundDate == nil || !finance.ValidDate(*e.RefundDate) {
			return financeValidation("refundDate", "请填写有效的退款日期")
		}
		if *e.RefundDate > today {
			return financeValidation("refundDate", "退款日期不能晚于今天")
		}
	} else {
		e.RefundDate = nil
	}
	if e.EntryDate == "" || !finance.ValidDate(e.EntryDate) {
		return financeValidation("entryDate", "请选择有效的日期")
	}
	if e.EntryDate > today && (prev == nil || prev.EntryDate == e.EntryDate) {
		return financeValidation("entryDate", "记账日期不能晚于今天")
	}
	e.EntryTime = trimPtr(e.EntryTime)
	if e.EntryTime != nil && !finance.ValidTime(*e.EntryTime) {
		return financeValidation("entryTime", "时间格式需为 HH:MM")
	}
	e.PaymentMethod = trimPtr(e.PaymentMethod)
	if e.PaymentMethod != nil && !finance.PaymentMethods[*e.PaymentMethod] {
		return financeValidation("paymentMethod", "支付方式无效")
	}
	e.Merchant = trimPtr(e.Merchant)
	if e.Merchant != nil && utf8.RuneCountInString(*e.Merchant) > finance.MaxMerchant {
		return financeValidation("merchant", "商家/对方最长 100 个字符")
	}
	e.Note = trimPtr(e.Note)
	if e.Note != nil && utf8.RuneCountInString(*e.Note) > finance.MaxNoteRunes {
		return financeValidation("note", "备注最多 200 字")
	}
	if e.BeneficiaryUserID != nil && *e.BeneficiaryUserID > 0 {
		if _, err := s.store.GetUserByID(ctx, *e.BeneficiaryUserID); err != nil {
			return financeValidation("beneficiaryUserId", "受益成员不存在")
		}
	} else {
		e.BeneficiaryUserID = nil
	}
	if e.Domain == "loan" {
		e.CategoryID = nil
		e.FestivalKey = nil
		e.FavorReason = trimPtr(e.FavorReason)
		if e.FavorReason != nil && utf8.RuneCountInString(*e.FavorReason) > 200 {
			return financeValidation("favorReason", "事由最多 200 字")
		}
	} else {
		if e.CategoryID == nil || *e.CategoryID <= 0 {
			return financeValidation("categoryId", "请选择归类")
		}
		cat, err := s.store.GetFinanceCategory(ctx, *e.CategoryID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return financeValidation("categoryId", "归类不存在")
			}
			return serverError(err)
		}
		want := finance.CategoryAppliesTo(e.Domain, e.Direction)
		if cat.AppliesTo != want {
			return financeValidation("categoryId", "归类与记账类别或资金方向不匹配")
		}
		changed := !existing || (prev != nil && (prev.CategoryID == nil || *prev.CategoryID != *e.CategoryID))
		if cat.IsDisabled && changed {
			return financeValidation("categoryId", "该归类已停用，请重新选择")
		}
	}
	if e.Domain == "favor" {
		e.FavorReason = trimPtr(e.FavorReason)
		if e.FavorReason == nil || utf8.RuneCountInString(*e.FavorReason) > 60 {
			return financeValidation("favorReason", "请填写人情往来的事由（最多 60 字）")
		}
	} else if e.Domain == "family" {
		e.FavorReason = nil
	}
	if e.Domain == "loan" || e.Domain == "favor" {
		if e.ObjectType == nil || e.ObjectID == nil || (*e.ObjectType != "user" && *e.ObjectType != "contact") || *e.ObjectID <= 0 {
			return financeValidation("objectId", "请选择有效的往来对象")
		}
		allowDisabled := existing && prev != nil && prev.ObjectType != nil && prev.ObjectID != nil &&
			*prev.ObjectType == *e.ObjectType && *prev.ObjectID == *e.ObjectID
		if apiErr := s.validateExchangeObject(ctx, *e.ObjectType, *e.ObjectID, allowDisabled); apiErr != nil {
			return apiErr
		}
	} else {
		e.ObjectType = nil
		e.ObjectID = nil
	}
	if e.FestivalKey != nil && *e.FestivalKey == "" {
		e.FestivalKey = nil
	}
	if e.FestivalKey != nil {
		if e.Domain != "family" || e.Direction != "expense" || e.BookType != "family" {
			return financeValidation("festivalKey", "只有家庭账本的家庭支出可以占用节日")
		}
		if _, ok := finance.FestivalByKey(*e.FestivalKey); !ok {
			return financeValidation("festivalKey", "节日无效")
		}
		year, month, ok := finance.MonthOf(e.EntryDate)
		if !ok {
			return financeValidation("entryDate", "日期无效")
		}
		if err := s.store.EnsureBudgetYear(ctx, year, &u.ID); err != nil {
			return serverError(err)
		}
		enabled, err := s.store.FestivalEnabledInMonth(ctx, year, month, *e.FestivalKey)
		if err != nil {
			return serverError(err)
		}
		if !enabled {
			return financeValidation("festivalKey", "该节日预算未在当月启用，请重新选择")
		}
	}
	if e.Domain != "family" && e.BookType != "family" {
		return financeValidation("bookType", "借还与往来强制归入家庭账本")
	}
	return nil
}

func (s *Server) validateExchangeObject(ctx context.Context, objType string, objID int64, allowDisabled bool) *APIError {
	name, err := s.store.ValidateExchangeObject(ctx, objType, objID, allowDisabled)
	if err != nil {
		if errors.Is(err, store.ErrValidation) {
			if objType == "contact" {
				return financeValidation("objectId", "只能选择家庭可见且未删除的联系人")
			}
			return financeValidation("objectId", "请选择有效的家庭成员")
		}
		return serverError(err)
	}
	_ = name
	return nil
}

func (s *Server) validateTodoMembers(ctx context.Context, u *model.User, ids []int64) ([]int64, *APIError) {
	out := make([]int64, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		if id == u.ID {
			return nil, financeValidation("todoMembers", "不能 @ 自己生成待办")
		}
		seen[id] = true
		member, err := s.store.GetUserByID(ctx, id)
		if err != nil || member.Status != "active" {
			return nil, financeValidation("todoMembers", "只能选择有效的家庭成员")
		}
		out = append(out, id)
	}
	if len(out) > finance.MaxTodoMembers {
		return nil, financeValidation("todoMembers", "最多选择 3 位家人")
	}
	return out, nil
}

func (s *Server) idempotencyLookup(ctx context.Context, userID int64, key string) (int, []byte, string, bool) {
	var status int
	var body string
	var hash string
	var created int64
	err := s.store.DB.QueryRowContext(ctx, `SELECT status, body, request_hash, created_at FROM idempotency_keys WHERE user_id=? AND key=?`, userID, key).
		Scan(&status, &body, &hash, &created)
	if err != nil {
		return 0, nil, "", false
	}
	if time.Now().Unix()-created > 241*3600 {
		return 0, nil, "", false
	}
	return status, []byte(body), hash, true
}

func (s *Server) idempotencySave(ctx context.Context, userID int64, key, hash string, status int, body []byte) {
	_, _ = s.store.DB.ExecContext(ctx, `INSERT INTO idempotency_keys (user_id, key, request_hash, status, body, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id, key) DO UPDATE SET request_hash=excluded.request_hash, status=excluded.status, body=excluded.body, created_at=excluded.created_at`,
		userID, key, hash, status, string(body), time.Now().Unix())
}

type idempotencyHashKey struct{}

func requestBodyHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func stashRequestBody(r *http.Request) {
	if r.Body == nil {
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	*r = *r.WithContext(context.WithValue(r.Context(), idempotencyHashKey{}, requestBodyHash(raw)))
}

func stashedBodyHash(r *http.Request) string {
	if v, ok := r.Context().Value(idempotencyHashKey{}).(string); ok {
		return v
	}
	return ""
}

func (s *Server) writeIdempotent(w http.ResponseWriter, r *http.Request, u *model.User, fn func() (int, any, error)) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 120 {
		status, payload, err := fn()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, status, payload)
		return
	}
	hash := stashedBodyHash(r)
	if status, body, storedHash, ok := s.idempotencyLookup(r.Context(), u.ID, key); ok {
		if storedHash != "" && storedHash != hash {
			writeError(w, financeErr(http.StatusConflict, "finance_idempotency_conflict", "同一幂等键提交了不同的请求内容，请更换幂等键后重试"))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(body)
		return
	}
	status, payload, err := fn()
	if err != nil {
		writeError(w, err)
		return
	}
	b, mErr := json.Marshal(payload)
	if mErr != nil {
		writeError(w, serverError(mErr))
		return
	}
	s.idempotencySave(r.Context(), u.ID, key, hash, status, b)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func todoTitleFor(actorName string, amountCents int64, categoryName string) string {
	return actorName + "请你转账 " + finance.FormatYuanDisplay(amountCents) + "（" + categoryName + "）"
}

func todoDescFor(e *model.FinanceEntry, label, actorName string) string {
	return "关联账目：" + label + " " + finance.FormatYuanDisplay(e.AmountCents) + "，" + e.EntryDate + "，记账人" + actorName + "\n/finance?open=" + strconv.FormatInt(e.ID, 10)
}

var _ = sql.ErrNoRows
