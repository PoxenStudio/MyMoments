package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"mymoments/internal/health"
	"mymoments/internal/model"
)

type healthAssessRequest struct {
	MemberID      int64               `json:"memberId"`
	RecordDate    string              `json:"recordDate"`
	ConfigVersion string              `json:"configVersion"`
	Draft         []health.DraftValue `json:"draft"`
}

type healthAssessResponse struct {
	ConfigVersion string              `json:"configVersion"`
	Stale         bool                `json:"stale"`
	Items         []health.Assessment `json:"items"`
}

func (s *Server) handleHealthAssess(w http.ResponseWriter, r *http.Request) {
	var req healthAssessRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.MemberID <= 0 {
		writeError(w, healthValidationError("请选择成员", "memberId", "成员不能为空"))
		return
	}
	member, err := s.healthMember(r.Context(), req.MemberID)
	if err != nil {
		writeError(w, err)
		return
	}
	date, err := s.healthRecordDate(r.Context(), req.RecordDate, member)
	if err != nil {
		writeError(w, err)
		return
	}
	cfg, err := s.store.LoadHealthConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	for _, draft := range req.Draft {
		metric, ok := cfg.MetricByKey(draft.MetricKey)
		if !ok || !metric.Enabled {
			writeError(w, healthValidationError("指标不可用", "draft", "指标不存在或已停用"))
			return
		}
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	history, err := s.healthHistory(r.Context(), cfg, member.ID, date, req.Draft)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	loc, err := s.location(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	subject := health.Subject{
		Sex:        stringValue(member.Gender),
		BirthDate:  stringValue(member.BirthDate),
		RecordDate: date,
		Location:   loc,
	}
	items := engine.AssessAll(subject, req.Draft, history, member.DisplayName)
	version := engine.Version()
	writeJSON(w, http.StatusOK, healthAssessResponse{
		ConfigVersion: version,
		Stale:         req.ConfigVersion != "" && req.ConfigVersion != version,
		Items:         items,
	})
}

func (s *Server) healthRecordDate(ctx context.Context, raw string, member *model.User) (string, error) {
	loc, err := s.location(ctx)
	if err != nil {
		return "", serverError(err)
	}
	today := time.Now().In(loc).Format("2006-01-02")
	date := strings.TrimSpace(raw)
	if date == "" {
		date = today
	}
	if !validDateOnly(date) {
		return "", healthValidationError("日期格式不正确", "recordDate", "日期需为 YYYY-MM-DD")
	}
	if date > today {
		return "", healthValidationError("记录日期不能是未来", "recordDate", "请选择今天或更早的日期")
	}
	if member.BirthDate != nil && *member.BirthDate != "" && date < *member.BirthDate {
		return "", healthValidationError("这天还没出生，换个日期", "recordDate", "日期早于成员出生日期")
	}
	return date, nil
}

func validDateOnly(raw string) bool {
	if len(raw) != 10 {
		return false
	}
	parsed, err := time.Parse("2006-01-02", raw)
	return err == nil && parsed.Format("2006-01-02") == raw
}

func (s *Server) healthHistory(ctx context.Context, cfg *health.Config, memberID int64, date string, drafts []health.DraftValue) (health.History, error) {
	history := health.History{Previous: make(map[string]health.PreviousValue)}
	if _, ok := cfg.MetricByKey(health.MetricBloodGlucose); ok {
		latest, err := s.store.LatestHealthValueBefore(ctx, memberID, health.MetricBloodGlucose, date)
		if err != nil {
			return history, err
		}
		if latest != nil {
			history.LastGlucoseSubtype = latest.Subtype
		}
	}
	if _, ok := cfg.MetricByKey(health.MetricHeight); ok {
		latest, err := s.store.LatestHealthValueBefore(ctx, memberID, health.MetricHeight, date)
		if err != nil {
			return history, err
		}
		if latest != nil {
			history.Height = &health.PreviousValue{Value: latest.Value, Subtype: latest.Subtype, RecordDate: latest.RecordDate}
		}
	}
	for _, draft := range drafts {
		metric, ok := cfg.MetricByKey(draft.MetricKey)
		if !ok {
			continue
		}
		if _, exists := history.Previous[metric.Key]; exists {
			continue
		}
		var subtypeFilter *string
		if metric.Key == health.MetricBloodGlucose {
			subtype := strings.TrimSpace(draft.Subtype)
			if subtype == "" {
				subtype = history.LastGlucoseSubtype
			}
			if subtype != "" {
				subtypeFilter = &subtype
			}
		}
		previous, err := s.store.PreviousHealthValue(ctx, memberID, metric.ID, date, subtypeFilter)
		if err != nil {
			return history, err
		}
		if previous == nil {
			continue
		}
		history.Previous[metric.Key] = health.PreviousValue{
			Value:      previous.Value,
			Secondary:  previous.Secondary,
			Subtype:    previous.Subtype,
			RecordDate: previous.RecordDate,
		}
	}
	return history, nil
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
