package httpapi

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mymoments/internal/health"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

var healthAgeGroupOrder = []string{
	health.AgeGroupChild,
	health.AgeGroupYoung,
	health.AgeGroupMiddleAged,
	health.AgeGroupGeneral,
}

type healthSelfDTO struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
}

type healthMetricMetaDTO struct {
	ID         int64            `json:"id"`
	Key        string           `json:"key"`
	Scope      string           `json:"scope"`
	Name       string           `json:"name"`
	Unit       string           `json:"unit"`
	Decimals   int              `json:"decimals"`
	InputShape string           `json:"inputShape"`
	Subtypes   []health.Subtype `json:"subtypes"`
	IsCore     bool             `json:"isCore"`
	Enabled    bool             `json:"enabled"`
}

type healthPriorityDTO struct {
	Group        string   `json:"group"`
	OrderedKeys  []string `json:"orderedKeys"`
	PrimaryCount int      `json:"primaryCount"`
}

type healthAgeBandDTO struct {
	Key    string `json:"key"`
	MinAge int    `json:"minAge"`
	MaxAge *int   `json:"maxAge"`
}

type healthMetaResponse struct {
	ConfigVersion string                `json:"configVersion"`
	Today         string                `json:"today"`
	Self          healthSelfDTO         `json:"self"`
	Metrics       []healthMetricMetaDTO `json:"metrics"`
	Priority      []healthPriorityDTO   `json:"priority"`
	AgeBands      []healthAgeBandDTO    `json:"ageBands"`
}

func toMetaMetric(metric health.Metric) healthMetricMetaDTO {
	subtypes := metric.Subtypes
	if subtypes == nil {
		subtypes = []health.Subtype{}
	}
	return healthMetricMetaDTO{
		ID:         metric.ID,
		Key:        metric.Key,
		Scope:      metric.Scope,
		Name:       metric.Name,
		Unit:       metric.Unit,
		Decimals:   metric.Decimals,
		InputShape: metric.InputShape,
		Subtypes:   subtypes,
		IsCore:     metric.IsCore,
		Enabled:    metric.Enabled,
	}
}

func healthAgeBands() []healthAgeBandDTO {
	childMax := 18
	youngMin := 19
	youngMax := 39
	middleMin := 40
	return []healthAgeBandDTO{
		{Key: health.AgeGroupChild, MinAge: 0, MaxAge: &childMax},
		{Key: health.AgeGroupYoung, MinAge: youngMin, MaxAge: &youngMax},
		{Key: health.AgeGroupMiddleAged, MinAge: middleMin},
	}
}

func (s *Server) handleHealthMeta(w http.ResponseWriter, r *http.Request) {
	user, _ := currentUser(r)
	cfg, err := s.store.LoadHealthConfig(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	metrics := make([]healthMetricMetaDTO, 0, len(cfg.Metrics))
	for _, metric := range cfg.EnabledMetrics() {
		metrics = append(metrics, toMetaMetric(metric))
	}
	priority := make([]healthPriorityDTO, 0, len(healthAgeGroupOrder))
	for _, group := range healthAgeGroupOrder {
		item, ok := cfg.PriorityFor(group)
		if !ok {
			continue
		}
		priority = append(priority, healthPriorityDTO{
			Group:        item.Group,
			OrderedKeys:  item.OrderedKeys,
			PrimaryCount: item.PrimaryCount,
		})
	}
	writeJSON(w, http.StatusOK, healthMetaResponse{
		ConfigVersion: engine.Version(),
		Today:         s.today(),
		Self:          healthSelfDTO{ID: user.ID, DisplayName: user.DisplayName, Role: user.Role},
		Metrics:       metrics,
		Priority:      priority,
		AgeBands:      healthAgeBands(),
	})
}

type healthActorRefDTO struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"displayName"`
}

type healthRecordValueDTO struct {
	MetricKey string `json:"metricKey"`
	Name      string `json:"name"`
	Value     string `json:"value"`
	Secondary string `json:"secondary,omitempty"`
	Unit      string `json:"unit"`
	Subtype   string `json:"subtype,omitempty"`
	Level     string `json:"level"`
	Direction string `json:"direction"`
}

type healthRecordDTO struct {
	ID         int64                  `json:"id"`
	RecordDate string                 `json:"recordDate"`
	Version    int64                  `json:"version"`
	UpdatedAt  int64                  `json:"updatedAt"`
	CreatedBy  healthActorRefDTO      `json:"createdBy"`
	UpdatedBy  healthActorRefDTO      `json:"updatedBy"`
	CanEdit    bool                   `json:"canEdit"`
	CanDelete  bool                   `json:"canDelete"`
	Values     []healthRecordValueDTO `json:"values"`
}

type healthEvaluationDTO struct {
	MetricKey      string  `json:"metricKey"`
	Level          string  `json:"level"`
	Direction      string  `json:"direction"`
	Prompt         string  `json:"prompt"`
	RangeText      string  `json:"rangeText"`
	BMI            *string `json:"bmi"`
	BMILevel       *string `json:"bmiLevel"`
	UsedHeightDate *string `json:"usedHeightDate"`
}

func (s *Server) healthUserRef(ctx context.Context, id int64) healthActorRefDTO {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return healthActorRefDTO{ID: id}
	}
	return healthActorRefDTO{ID: id, DisplayName: user.DisplayName}
}

func healthFormatSecondary(value *int64, decimals int) string {
	if value == nil {
		return ""
	}
	return health.FormatDecimal(*value, decimals)
}

func healthAgeAt(member *model.User, date string, loc *time.Location) (int, bool) {
	if member == nil || member.BirthDate == nil || strings.TrimSpace(*member.BirthDate) == "" {
		return 0, false
	}
	age, err := health.AgeAt(*member.BirthDate, date, loc)
	if err != nil {
		return 0, false
	}
	return age, true
}

func (s *Server) healthAssessDrafts(ctx context.Context, cfg *health.Config, engine *health.Engine, member *model.User, loc *time.Location, date string, drafts []health.DraftValue) ([]health.Assessment, error) {
	history, err := s.healthHistory(ctx, cfg, member.ID, date, drafts)
	if err != nil {
		return nil, err
	}
	subject := health.Subject{
		Sex:        stringValue(member.Gender),
		BirthDate:  stringValue(member.BirthDate),
		RecordDate: date,
		Location:   loc,
	}
	return engine.AssessAll(subject, drafts, history, member.DisplayName), nil
}

func (s *Server) healthAssessRecord(ctx context.Context, cfg *health.Config, engine *health.Engine, member *model.User, loc *time.Location, detail *store.HealthRecordDetail) (map[string]health.Assessment, error) {
	drafts := make([]health.DraftValue, 0, len(detail.Values))
	for _, value := range detail.Values {
		metric, ok := cfg.MetricByKey(value.MetricKey)
		if !ok || !metric.Enabled {
			continue
		}
		drafts = append(drafts, health.DraftValue{
			MetricKey: value.MetricKey,
			Value:     health.FormatDecimal(value.Value, metric.Decimals),
			Secondary: healthFormatSecondary(value.Secondary, metric.Decimals),
			Subtype:   value.Subtype,
		})
	}
	items, err := s.healthAssessDrafts(ctx, cfg, engine, member, loc, detail.Record.RecordDate, drafts)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]health.Assessment, len(items))
	for _, item := range items {
		byKey[item.MetricKey] = item
	}
	return byKey, nil
}

func (s *Server) healthRecordDTOFor(ctx context.Context, cfg *health.Config, actor, member *model.User, detail *store.HealthRecordDetail, assessments map[string]health.Assessment) healthRecordDTO {
	valueByKey := make(map[string]store.HealthRecordValue, len(detail.Values))
	for _, value := range detail.Values {
		valueByKey[value.MetricKey] = value
	}
	values := make([]healthRecordValueDTO, 0, len(detail.Values))
	for _, metric := range cfg.EnabledMetrics() {
		value, ok := valueByKey[metric.Key]
		if !ok {
			continue
		}
		assessment := assessments[metric.Key]
		values = append(values, healthRecordValueDTO{
			MetricKey: metric.Key,
			Name:      metric.Name,
			Value:     health.FormatDecimal(value.Value, metric.Decimals),
			Secondary: healthFormatSecondary(value.Secondary, metric.Decimals),
			Unit:      metric.Unit,
			Subtype:   value.Subtype,
			Level:     assessment.Level,
			Direction: assessment.Direction,
		})
	}
	return healthRecordDTO{
		ID:         detail.Record.ID,
		RecordDate: detail.Record.RecordDate,
		Version:    detail.Record.Version,
		UpdatedAt:  detail.Record.UpdatedAt,
		CreatedBy:  s.healthUserRef(ctx, detail.Record.CreatedBy),
		UpdatedBy:  s.healthUserRef(ctx, detail.Record.UpdatedBy),
		CanEdit:    canEditHealthRecord(actor, member, &detail.Record),
		CanDelete:  canDeleteHealthRecord(actor, member, &detail.Record),
		Values:     values,
	}
}

func excludeHealthMetricKey(order []string, excluded string) []string {
	filtered := make([]string, 0, len(order))
	for _, key := range order {
		if key == excluded {
			continue
		}
		filtered = append(filtered, key)
	}
	return filtered
}

func healthMemberOrder(cfg *health.Config, member *model.User, date string, loc *time.Location) (string, []string, int) {
	group := health.AgeGroupGeneral
	if age, ok := healthAgeAt(member, date, loc); ok {
		group = health.AgeGroup(age)
	}
	keys, primaryCount := cfg.OrderedKeys(group)
	enabled := make(map[string]health.Metric, len(cfg.Metrics))
	for _, metric := range cfg.EnabledMetrics() {
		enabled[metric.Key] = metric
	}
	order := make([]string, 0, len(enabled))
	seen := make(map[string]bool, len(enabled))
	for _, key := range keys {
		if _, ok := enabled[key]; ok && !seen[key] {
			order = append(order, key)
			seen[key] = true
		}
	}
	for _, metric := range cfg.MetricsInOrder() {
		if metric.Scope != health.ScopeCustom || !metric.Enabled || seen[metric.Key] {
			continue
		}
		order = append(order, metric.Key)
		seen[metric.Key] = true
	}
	return group, order, primaryCount
}

func (s *Server) healthLastGlucoseSubtype(ctx context.Context, cfg *health.Config, memberID int64, beforeDate string) string {
	metric, ok := cfg.MetricByKey(health.MetricBloodGlucose)
	if !ok {
		return ""
	}
	value, err := s.store.PreviousHealthValue(ctx, memberID, metric.ID, beforeDate, nil)
	if err != nil || value == nil {
		return ""
	}
	return value.Subtype
}

type healthRangeDTO struct {
	Key   string  `json:"key"`
	From  *string `json:"from"`
	To    *string `json:"to"`
	Label string  `json:"label"`
}

func healthShiftMonths(date string, months int) string {
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil {
		return date
	}
	year, month, day := parsed.Date()
	total := year*12 + int(month) - 1 + months
	newYear, newMonth := total/12, total%12+1
	lastDay := time.Date(newYear, time.Month(newMonth)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(newYear, time.Month(newMonth), day, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
}

func healthRangeFor(raw, yearRaw, today string, earliest *string) (healthRangeDTO, string, string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		key = "12m"
	}
	switch key {
	case "month", "3m", "6m", "12m":
		from := today
		label := ""
		switch key {
		case "month":
			from = today[:8] + "01"
			label = "本月"
		case "3m":
			from = healthShiftMonths(today, -3)
			label = "近 3 个月"
		case "6m":
			from = healthShiftMonths(today, -6)
			label = "近 6 个月"
		case "12m":
			from = healthShiftMonths(today, -12)
			label = "近 1 年"
		}
		to := today
		return healthRangeDTO{Key: key, From: &from, To: &to, Label: label}, from, to, nil
	case "year":
		currentYear, _ := strconv.Atoi(today[:4])
		year := currentYear
		if strings.TrimSpace(yearRaw) != "" {
			parsed, err := strconv.Atoi(strings.TrimSpace(yearRaw))
			if err != nil || parsed < 1900 || parsed > currentYear {
				return healthRangeDTO{}, "", "", healthValidationError("年份不正确", "year", "请选择有效的年份")
			}
			year = parsed
		}
		from := fmt.Sprintf("%04d-01-01", year)
		to := fmt.Sprintf("%04d-12-31", year)
		return healthRangeDTO{Key: key, From: &from, To: &to, Label: fmt.Sprintf("%d 年", year)}, from, to, nil
	case "all":
		if earliest == nil || *earliest == "" {
			return healthRangeDTO{Key: key, Label: "全部"}, "", "", nil
		}
		to := today
		from := *earliest
		return healthRangeDTO{Key: key, From: &from, To: &to, Label: "全部"}, from, to, nil
	}
	return healthRangeDTO{}, "", "", healthValidationError("时间范围不正确", "range", "仅支持 month、3m、6m、12m、year、all")
}

type healthOverviewCurrentDTO struct {
	Value      string  `json:"value"`
	Unit       string  `json:"unit"`
	Level      string  `json:"level"`
	Direction  string  `json:"direction"`
	RecordDate string  `json:"recordDate"`
	BMI        *string `json:"bmi,omitempty"`
}

type healthOverviewMemberDTO struct {
	ID               int64                                `json:"id"`
	DisplayName      string                               `json:"displayName"`
	AvatarKey        *string                              `json:"avatarKey"`
	Relation         *string                              `json:"relation"`
	Gender           *string                              `json:"gender"`
	BirthDate        *string                              `json:"birthDate"`
	AgeYears         *int                                 `json:"ageYears"`
	ProfileComplete  bool                                 `json:"profileComplete"`
	LatestRecordDate *string                              `json:"latestRecordDate"`
	Current          map[string]*healthOverviewCurrentDTO `json:"current"`
}

func (s *Server) handleHealthOverview(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	if !canViewHealth(actor) {
		writeError(w, forbidden("无权查看健康信息"))
		return
	}
	ctx := r.Context()
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	loc, err := s.location(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	users, err := s.store.ListUsers(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	today := s.today()
	coreKeys := []string{health.MetricHeight, health.MetricWeight, health.MetricVision}
	members := make([]healthOverviewMemberDTO, 0, len(users))
	for _, raw := range users {
		if raw.Status != "active" {
			continue
		}
		member := raw
		item := healthOverviewMemberDTO{
			ID:          member.ID,
			DisplayName: member.DisplayName,
			AvatarKey:   member.AvatarKey,
			Relation:    member.Relation,
			Gender:      member.Gender,
			BirthDate:   member.BirthDate,
			Current:     map[string]*healthOverviewCurrentDTO{},
		}
		for _, key := range coreKeys {
			item.Current[key] = nil
		}
		if age, ok := healthAgeAt(&member, today, loc); ok {
			item.AgeYears = &age
		}
		item.ProfileComplete = member.Gender != nil && item.AgeYears != nil
		latestDate, err := s.store.LatestHealthRecordDate(ctx, member.ID)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		item.LatestRecordDate = latestDate
		latestValues, err := s.store.LatestHealthValues(ctx, member.ID, coreKeys)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		for _, key := range coreKeys {
			value, ok := latestValues[key]
			if !ok {
				continue
			}
			metric, ok := cfg.MetricByKey(key)
			if !ok {
				continue
			}
			detail, err := s.store.GetHealthRecordDetail(ctx, member.ID, value.RecordID)
			if err != nil {
				writeError(w, serverError(err))
				return
			}
			if detail == nil {
				continue
			}
			assessments, err := s.healthAssessRecord(ctx, cfg, engine, &member, loc, detail)
			if err != nil {
				writeError(w, serverError(err))
				return
			}
			assessment := assessments[key]
			item.Current[key] = &healthOverviewCurrentDTO{
				Value:      health.FormatDecimal(value.Value, metric.Decimals),
				Unit:       metric.Unit,
				Level:      assessment.Level,
				Direction:  assessment.Direction,
				RecordDate: value.RecordDate,
				BMI:        assessment.BMI,
			}
		}
		members = append(members, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configVersion": engine.Version(),
		"members":       members,
	})
}

func (s *Server) handleHealthSelfToday(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	today := s.today()
	hasRecord, err := s.store.HasHealthRecord(r.Context(), actor.ID, today)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"date": today, "hasRecord": hasRecord})
}

type healthCheckinMemberDTO struct {
	ID          int64   `json:"id"`
	DisplayName string  `json:"displayName"`
	Gender      *string `json:"gender"`
	BirthDate   *string `json:"birthDate"`
	AgeYears    *int    `json:"ageYears"`
	Status      string  `json:"status"`
}

type healthCheckinValueDTO struct {
	MetricKey string `json:"metricKey"`
	Value     string `json:"value"`
	Secondary string `json:"secondary,omitempty"`
	Subtype   string `json:"subtype,omitempty"`
}

type healthCheckinContextResponse struct {
	Member             healthCheckinMemberDTO  `json:"member"`
	Date               string                  `json:"date"`
	ConfigVersion      string                  `json:"configVersion"`
	Group              string                  `json:"group"`
	Order              []string                `json:"order"`
	PrimaryCount       int                     `json:"primaryCount"`
	Source             string                  `json:"source"`
	SourceDate         *string                 `json:"sourceDate"`
	RecordID           *int64                  `json:"recordId"`
	Version            int64                   `json:"version"`
	Values             []healthCheckinValueDTO `json:"values"`
	LastGlucoseSubtype string                  `json:"lastGlucoseSubtype"`
	CanEdit            bool                    `json:"canEdit"`
	CanDelete          bool                    `json:"canDelete"`
}

func (s *Server) handleHealthCheckinContext(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	memberID, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := s.healthMember(r.Context(), memberID)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx := r.Context()
	date, err := s.healthRecordDate(ctx, r.URL.Query().Get("date"), member)
	if err != nil {
		writeError(w, err)
		return
	}
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	loc, err := s.location(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	group, order, primaryCount := healthMemberOrder(cfg, member, date, loc)
	response := healthCheckinContextResponse{
		Member:        healthCheckinMemberDTO{ID: member.ID, DisplayName: member.DisplayName, Gender: member.Gender, BirthDate: member.BirthDate, Status: member.Status},
		Date:          date,
		ConfigVersion: engine.Version(),
		Group:         group,
		Order:         order,
		PrimaryCount:  primaryCount,
		Source:        "none",
		Values:        []healthCheckinValueDTO{},
	}
	if age, ok := healthAgeAt(member, date, loc); ok {
		response.Member.AgeYears = &age
		if age >= 40 {
			order = excludeHealthMetricKey(order, health.MetricVision)
			response.Order = order
		}
	}
	existing, err := s.store.HealthRecordByDate(ctx, member.ID, date)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	source := existing
	if source != nil {
		response.Source = "existing"
		response.SourceDate = &source.Record.RecordDate
		recordID := source.Record.ID
		response.RecordID = &recordID
		response.Version = source.Record.Version
		response.CanEdit = canEditHealthRecord(actor, member, &source.Record)
		response.CanDelete = canDeleteHealthRecord(actor, member, &source.Record)
	} else {
		previous, err := s.store.LatestHealthRecordBefore(ctx, member.ID, date)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		if previous != nil {
			response.Source = "previous"
			response.SourceDate = &previous.Record.RecordDate
			source = previous
		}
		response.CanEdit = canCheckinForMember(actor, member)
		response.CanDelete = false
	}
	response.Values = healthCheckinValues(cfg, order, source)
	response.LastGlucoseSubtype = healthCheckinGlucoseSubtype(source)
	if response.LastGlucoseSubtype == "" {
		response.LastGlucoseSubtype = s.healthLastGlucoseSubtype(ctx, cfg, member.ID, date)
	}
	writeJSON(w, http.StatusOK, response)
}

func healthCheckinValues(cfg *health.Config, order []string, detail *store.HealthRecordDetail) []healthCheckinValueDTO {
	out := make([]healthCheckinValueDTO, 0)
	if detail == nil {
		return out
	}
	valueByKey := make(map[string]store.HealthRecordValue, len(detail.Values))
	for _, value := range detail.Values {
		valueByKey[value.MetricKey] = value
	}
	for _, key := range order {
		value, ok := valueByKey[key]
		if !ok {
			continue
		}
		metric, ok := cfg.MetricByKey(key)
		if !ok {
			continue
		}
		out = append(out, healthCheckinValueDTO{
			MetricKey: key,
			Value:     health.FormatDecimal(value.Value, metric.Decimals),
			Secondary: healthFormatSecondary(value.Secondary, metric.Decimals),
			Subtype:   value.Subtype,
		})
	}
	return out
}

func healthCheckinGlucoseSubtype(detail *store.HealthRecordDetail) string {
	if detail == nil {
		return ""
	}
	for _, value := range detail.Values {
		if value.MetricKey == health.MetricBloodGlucose {
			return value.Subtype
		}
	}
	return ""
}

type healthSummaryMemberDTO struct {
	ID              int64   `json:"id"`
	DisplayName     string  `json:"displayName"`
	Gender          *string `json:"gender"`
	BirthDate       *string `json:"birthDate"`
	AgeYears        *int    `json:"ageYears"`
	ProfileComplete bool    `json:"profileComplete"`
}

type healthChartPointDTO struct {
	RecordDate string  `json:"recordDate"`
	Value      string  `json:"value"`
	Secondary  string  `json:"secondary,omitempty"`
	Subtype    string  `json:"subtype,omitempty"`
	BMI        *string `json:"bmi,omitempty"`
	Level      string  `json:"level"`
	Direction  string  `json:"direction"`
}

type healthChartLatestDTO struct {
	RecordDate     string  `json:"recordDate"`
	Value          string  `json:"value"`
	Secondary      string  `json:"secondary,omitempty"`
	Subtype        string  `json:"subtype,omitempty"`
	BMI            *string `json:"bmi,omitempty"`
	BMILevel       *string `json:"bmiLevel,omitempty"`
	UsedHeightDate *string `json:"usedHeightDate,omitempty"`
	Level          string  `json:"level"`
	Direction      string  `json:"direction"`
	Prompt         string  `json:"prompt"`
}

type healthChartDTO struct {
	MetricKey      string                 `json:"metricKey"`
	MetricID       int64                  `json:"metricId"`
	Name           string                 `json:"name"`
	Unit           string                 `json:"unit"`
	Decimals       int                    `json:"decimals"`
	InputShape     string                 `json:"inputShape"`
	BandNote       *string                `json:"bandNote"`
	ReferenceBands []health.ReferenceBand `json:"referenceBands"`
	Truncated      bool                   `json:"truncated"`
	Latest         *healthChartLatestDTO  `json:"latest"`
	Points         []healthChartPointDTO  `json:"points"`
}

type healthChartAccumulator struct {
	metric health.Metric
	points []healthChartPointDTO
	latest *healthChartLatestDTO
	bands  []health.ReferenceBand
}

type healthSeriesState struct {
	previous       map[string]health.PreviousValue
	glucose        map[string]health.PreviousValue
	height         *health.PreviousValue
	glucoseSubtype string
}

func toPreviousValue(value *store.HealthValue) health.PreviousValue {
	return health.PreviousValue{Value: value.Value, Secondary: value.Secondary, Subtype: value.Subtype, RecordDate: value.RecordDate}
}

func (s *Server) newHealthSeriesState(ctx context.Context, cfg *health.Config, memberID int64, from string, keys []string) (*healthSeriesState, error) {
	state := &healthSeriesState{
		previous: make(map[string]health.PreviousValue),
		glucose:  make(map[string]health.PreviousValue),
	}
	for _, key := range keys {
		metric, ok := cfg.MetricByKey(key)
		if !ok {
			continue
		}
		if key == health.MetricBloodGlucose {
			for _, subtype := range metric.Subtypes {
				subtypeKey := subtype.Key
				value, err := s.store.PreviousHealthValue(ctx, memberID, metric.ID, from, &subtypeKey)
				if err != nil {
					return nil, err
				}
				if value != nil {
					state.glucose[subtypeKey] = toPreviousValue(value)
				}
			}
			value, err := s.store.PreviousHealthValue(ctx, memberID, metric.ID, from, nil)
			if err != nil {
				return nil, err
			}
			if value != nil {
				state.glucose[""] = toPreviousValue(value)
				state.glucoseSubtype = value.Subtype
			}
			continue
		}
		value, err := s.store.PreviousHealthValue(ctx, memberID, metric.ID, from, nil)
		if err != nil {
			return nil, err
		}
		if value == nil {
			continue
		}
		previous := toPreviousValue(value)
		state.previous[key] = previous
		if key == health.MetricHeight {
			state.height = &previous
		}
	}
	return state, nil
}

func (st *healthSeriesState) historyFor(drafts []health.DraftValue) health.History {
	history := health.History{Previous: make(map[string]health.PreviousValue), LastGlucoseSubtype: st.glucoseSubtype}
	for _, draft := range drafts {
		if draft.MetricKey == health.MetricBloodGlucose {
			if previous, ok := st.glucose[draft.Subtype]; ok {
				history.Previous[draft.MetricKey] = previous
			} else if previous, ok := st.glucose[""]; ok {
				history.Previous[draft.MetricKey] = previous
			}
			continue
		}
		if previous, ok := st.previous[draft.MetricKey]; ok {
			history.Previous[draft.MetricKey] = previous
		}
	}
	if st.height != nil {
		history.Height = st.height
	}
	return history
}

func (st *healthSeriesState) record(draft health.DraftValue, value store.HealthValue) {
	previous := toPreviousValue(&value)
	st.previous[draft.MetricKey] = previous
	if draft.MetricKey == health.MetricBloodGlucose {
		st.glucose[draft.Subtype] = previous
		st.glucoseSubtype = draft.Subtype
	}
	if draft.MetricKey == health.MetricHeight {
		st.height = &previous
	}
}

func healthBandNote(metric health.Metric, age int, ageKnown bool) *string {
	note := func(text string) *string { return &text }
	switch metric.Key {
	case health.MetricHeight:
		if !ageKnown || age <= 18 {
			return note("参考标准随年龄变化，不画固定参考带")
		}
		return note("成人身高仅记录趋势")
	case health.MetricWeight:
		return note("参考标准随年龄/身高变化，不画固定参考带")
	case health.MetricBloodPressure:
		if ageKnown && age >= 18 {
			return nil
		}
		return note("儿童血压参考随年龄/身高变化，不画固定参考带")
	case health.MetricBodyFat:
		return note("参考标准随年龄/性别变化，不画固定参考带")
	default:
		if metric.Scope == health.ScopeCustom {
			return note("未设置正常范围，仅记录趋势")
		}
		return nil
	}
}

func (s *Server) handleHealthMemberSummary(w http.ResponseWriter, r *http.Request) {
	memberID, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := s.healthMember(r.Context(), memberID)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx := r.Context()
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	loc, err := s.location(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	today := s.today()
	earliest, err := s.store.EarliestHealthRecordDate(ctx, member.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	rangeDTO, from, to, err := healthRangeFor(r.URL.Query().Get("range"), r.URL.Query().Get("year"), today, earliest)
	if err != nil {
		writeError(w, err)
		return
	}
	values := make([]store.HealthValue, 0)
	if from != "" {
		values, err = s.store.HealthSeriesValues(ctx, member.ID, from, to)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
	}
	keys := make([]string, 0, len(values))
	seenKey := make(map[string]bool, len(values))
	for _, value := range values {
		if seenKey[value.MetricKey] {
			continue
		}
		seenKey[value.MetricKey] = true
		keys = append(keys, value.MetricKey)
	}
	state, err := s.newHealthSeriesState(ctx, cfg, member.ID, from, keys)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	charts := make(map[string]*healthChartAccumulator, len(keys))
	dates := make([]string, 0, 16)
	for i := 0; i < len(values); {
		date := values[i].RecordDate
		dates = append(dates, date)
		end := i
		drafts := make([]health.DraftValue, 0, 6)
		groupValues := make([]store.HealthValue, 0, 6)
		for end < len(values) && values[end].RecordDate == date {
			value := values[end]
			metric, ok := cfg.MetricByKey(value.MetricKey)
			if ok && metric.Enabled {
				drafts = append(drafts, health.DraftValue{
					MetricKey: value.MetricKey,
					Value:     health.FormatDecimal(value.Value, metric.Decimals),
					Secondary: healthFormatSecondary(value.Secondary, metric.Decimals),
					Subtype:   value.Subtype,
				})
				groupValues = append(groupValues, value)
			}
			end++
		}
		if len(drafts) == 0 {
			i = end
			continue
		}
		subject := health.Subject{
			Sex:        stringValue(member.Gender),
			BirthDate:  stringValue(member.BirthDate),
			RecordDate: date,
			Location:   loc,
		}
		items := engine.AssessAll(subject, drafts, state.historyFor(drafts), member.DisplayName)
		for index, draft := range drafts {
			if index >= len(items) {
				break
			}
			item := items[index]
			value := groupValues[index]
			metric, ok := cfg.MetricByKey(draft.MetricKey)
			if !ok {
				continue
			}
			accumulator, ok := charts[draft.MetricKey]
			if !ok {
				accumulator = &healthChartAccumulator{metric: metric}
				charts[draft.MetricKey] = accumulator
			}
			accumulator.points = append(accumulator.points, healthChartPointDTO{
				RecordDate: date,
				Value:      health.FormatDecimal(value.Value, metric.Decimals),
				Secondary:  healthFormatSecondary(value.Secondary, metric.Decimals),
				Subtype:    value.Subtype,
				BMI:        item.BMI,
				Level:      item.Level,
				Direction:  item.Direction,
			})
			accumulator.latest = &healthChartLatestDTO{
				RecordDate:     date,
				Value:          health.FormatDecimal(value.Value, metric.Decimals),
				Secondary:      healthFormatSecondary(value.Secondary, metric.Decimals),
				Subtype:        value.Subtype,
				BMI:            item.BMI,
				BMILevel:       item.BMILevel,
				UsedHeightDate: item.UsedHeightDate,
				Level:          item.Level,
				Direction:      item.Direction,
				Prompt:         item.Prompt,
			}
			accumulator.bands = item.ReferenceBands
			state.record(draft, value)
		}
		i = end
	}
	latestDate := today
	if len(dates) > 0 {
		latestDate = dates[len(dates)-1]
	}
	_, order, _ := healthMemberOrder(cfg, member, latestDate, loc)
	age, ageKnown := healthAgeAt(member, latestDate, loc)
	chartList := make([]healthChartDTO, 0, len(charts))
	remaining := 20000
	totalTruncated := false
	for _, key := range order {
		accumulator, ok := charts[key]
		if !ok {
			continue
		}
		points := accumulator.points
		truncated := false
		if len(points) > 5000 {
			points = points[len(points)-5000:]
			truncated = true
		}
		if len(points) > remaining {
			points = points[len(points)-remaining:]
			truncated = true
		}
		remaining -= len(points)
		if truncated {
			totalTruncated = true
		}
		chartList = append(chartList, healthChartDTO{
			MetricKey:      accumulator.metric.Key,
			MetricID:       accumulator.metric.ID,
			Name:           accumulator.metric.Name,
			Unit:           accumulator.metric.Unit,
			Decimals:       accumulator.metric.Decimals,
			InputShape:     accumulator.metric.InputShape,
			BandNote:       healthBandNote(accumulator.metric, age, ageKnown),
			ReferenceBands: accumulator.bands,
			Truncated:      truncated,
			Latest:         accumulator.latest,
			Points:         points,
		})
	}
	memberDTO := healthSummaryMemberDTO{ID: member.ID, DisplayName: member.DisplayName, Gender: member.Gender, BirthDate: member.BirthDate}
	if age, ok := healthAgeAt(member, today, loc); ok {
		memberDTO.AgeYears = &age
	}
	memberDTO.ProfileComplete = member.Gender != nil && memberDTO.AgeYears != nil
	writeJSON(w, http.StatusOK, map[string]any{
		"member":        memberDTO,
		"range":         rangeDTO,
		"configVersion": engine.Version(),
		"hasAnyRecords": earliest != nil,
		"rangeHasData":  len(chartList) > 0,
		"truncated":     totalTruncated,
		"charts":        chartList,
	})
}

func encodeHealthCursor(date string, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%s|%d", date, id)))
}

func decodeHealthCursor(raw string) (string, int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", 0, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", 0, healthValidationError("分页游标无效", "cursor", "分页游标不正确")
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 || !validDateOnly(parts[0]) {
		return "", 0, healthValidationError("分页游标无效", "cursor", "分页游标不正确")
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || id <= 0 {
		return "", 0, healthValidationError("分页游标无效", "cursor", "分页游标不正确")
	}
	return parts[0], id, nil
}

func (s *Server) handleHealthMemberRecords(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	memberID, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := s.healthMember(r.Context(), memberID)
	if err != nil {
		writeError(w, err)
		return
	}
	ctx := r.Context()
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	loc, err := s.location(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	earliest, err := s.store.EarliestHealthRecordDate(ctx, member.ID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	rangeDTO, from, to, err := healthRangeFor(r.URL.Query().Get("range"), r.URL.Query().Get("year"), s.today(), earliest)
	if err != nil {
		writeError(w, err)
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 50 {
			writeError(w, healthValidationError("分页数量不正确", "limit", "每页数量需在 1–50 之间"))
			return
		}
		limit = parsed
	}
	cursorDate, cursorID, err := decodeHealthCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeError(w, err)
		return
	}
	records := make([]healthRecordDTO, 0)
	nextCursor := ""
	if from != "" {
		details, hasMore, err := s.store.ListHealthRecords(ctx, member.ID, from, to, cursorDate, cursorID, limit)
		if err != nil {
			writeError(w, serverError(err))
			return
		}
		for _, detail := range details {
			assessments, err := s.healthAssessRecord(ctx, cfg, engine, member, loc, &detail)
			if err != nil {
				writeError(w, serverError(err))
				return
			}
			item := detail
			records = append(records, s.healthRecordDTOFor(ctx, cfg, actor, member, &item, assessments))
		}
		if hasMore && len(records) > 0 {
			last := records[len(records)-1]
			nextCursor = encodeHealthCursor(last.RecordDate, last.ID)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"range":      rangeDTO,
		"records":    records,
		"nextCursor": nextCursor,
	})
}

type healthReminderTargetDTO struct {
	MemberID     int64  `json:"memberId"`
	RecordDate   string `json:"recordDate"`
	MemberName   string `json:"memberName"`
	MemberActive bool   `json:"memberActive"`
}

func (s *Server) handleHealthReminderTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	target, err := s.store.HealthReminderTargetByLogID(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if target == nil {
		writeError(w, notFound("提醒不存在"))
		return
	}
	writeJSON(w, http.StatusOK, healthReminderTargetDTO{
		MemberID:     target.MemberID,
		RecordDate:   target.RecordDate,
		MemberName:   target.MemberName,
		MemberActive: target.MemberActive,
	})
}
