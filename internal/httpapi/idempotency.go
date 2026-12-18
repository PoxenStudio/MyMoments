package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"mymoments/internal/model"
)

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
	s.writeIdempotentWithErrorCode(w, r, u, "finance_idempotency_conflict", fn)
}

func (s *Server) writeIdempotentWithErrorCode(w http.ResponseWriter, r *http.Request, u *model.User, conflictCode string, fn func() (int, any, error)) {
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
			writeError(w, &APIError{
				Status:  http.StatusConflict,
				Code:    conflictCode,
				Message: "同一幂等键提交了不同的请求内容，请更换幂等键后重试",
			})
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
