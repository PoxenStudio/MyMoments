package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mymoments/internal/health"
	"mymoments/internal/model"
	"mymoments/internal/store"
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
	invalidKeys := make([]string, 0)
	errorCount := 0
	for _, item := range items {
		if !item.ValueValid || len(item.FieldErrors) > 0 {
			invalidKeys = append(invalidKeys, item.MetricKey)
			errorCount += len(item.FieldErrors)
		}
	}
	if errorCount > 0 {
		slog.Info("health.assess.invalid", "member_id", member.ID, "metric_keys", invalidKeys, "error_count", errorCount, "config_version", version)
	}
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

type healthRecordBaseValueDTO struct {
	MetricKey string `json:"metricKey"`
	Value     string `json:"value"`
	Secondary string `json:"secondary"`
	Subtype   string `json:"subtype"`
}

type healthRecordChangeDTO struct {
	MetricKey string `json:"metricKey"`
	Action    string `json:"action"`
	Value     string `json:"value"`
	Secondary string `json:"secondary"`
	Subtype   string `json:"subtype"`
}

type healthRecordWriteRequest struct {
	RecordDate  string                     `json:"recordDate"`
	BaseVersion int64                      `json:"baseVersion"`
	BaseValues  []healthRecordBaseValueDTO `json:"baseValues"`
	Changes     []healthRecordChangeDTO    `json:"changes"`
}

type healthRecordWriteResponse struct {
	Record        healthRecordDTO       `json:"record"`
	Evaluations   []healthEvaluationDTO `json:"evaluations"`
	ConfigVersion string                `json:"configVersion"`
}

type healthConflictValueDTO struct {
	MetricKey string `json:"metricKey"`
	Value     string `json:"value"`
	Secondary string `json:"secondary,omitempty"`
	Unit      string `json:"unit"`
	Subtype   string `json:"subtype,omitempty"`
}

type healthConflictRecordDTO struct {
	ID         int64                    `json:"id"`
	RecordDate string                   `json:"recordDate"`
	Version    int64                    `json:"version"`
	UpdatedBy  healthActorRefDTO        `json:"updatedBy"`
	Values     []healthConflictValueDTO `json:"values"`
}

type healthConflictDetails struct {
	Reason           string                   `json:"reason"`
	LatestVersion    int64                    `json:"latestVersion"`
	MyChangedKeys    []string                 `json:"myChangedKeys"`
	OtherChangedKeys []string                 `json:"otherChangedKeys"`
	OverlapKeys      []string                 `json:"overlapKeys"`
	LatestRecord     *healthConflictRecordDTO `json:"latestRecord"`
}

type healthRecordDeletedDetails struct {
	MemberID   int64  `json:"memberId"`
	RecordDate string `json:"recordDate"`
}

func healthFieldIssueError(metric health.Metric, issue health.FieldIssue) *APIError {
	return &APIError{
		Status:  http.StatusBadRequest,
		Code:    "validation.invalid_field",
		Message: metric.Name + "填写有误",
		Fields:  []FieldError{{Field: metric.Key + "." + issue.Field, Reason: issue.Reason}},
	}
}

func (s *Server) healthRecordWriteResult(ctx context.Context, cfg *health.Config, engine *health.Engine, actor, member *model.User, loc *time.Location, detail *store.HealthRecordDetail, status int) (int, any, error) {
	assessments, err := s.healthAssessRecord(ctx, cfg, engine, member, loc, detail)
	if err != nil {
		return 0, nil, serverError(err)
	}
	evaluations := make([]healthEvaluationDTO, 0, len(assessments))
	for _, metric := range cfg.EnabledMetrics() {
		assessment, ok := assessments[metric.Key]
		if !ok {
			continue
		}
		evaluations = append(evaluations, healthEvaluationDTO{
			MetricKey:      metric.Key,
			Level:          assessment.Level,
			Direction:      assessment.Direction,
			Prompt:         assessment.Prompt,
			RangeText:      assessment.RangeText,
			BMI:            assessment.BMI,
			BMILevel:       assessment.BMILevel,
			UsedHeightDate: assessment.UsedHeightDate,
		})
	}
	s.dispatchHealthReminder(context.WithoutCancel(ctx), cfg, engine.Version(), actor, member, detail, assessments, loc)
	return status, healthRecordWriteResponse{
		Record:        s.healthRecordDTOFor(ctx, cfg, actor, member, detail, assessments),
		Evaluations:   evaluations,
		ConfigVersion: engine.Version(),
	}, nil
}

func (s *Server) dispatchHealthReminder(ctx context.Context, cfg *health.Config, version string, actor, member *model.User, detail *store.HealthRecordDetail, assessments map[string]health.Assessment, loc *time.Location) {
	config, err := s.store.GetHealthReminderConfig(ctx)
	if err != nil {
		slog.Warn("health.reminder.config_failed", "member_id", member.ID, "err", err)
		return
	}
	if !config.Enabled {
		return
	}
	inputs := make([]health.ReminderValueInput, 0, len(detail.Values))
	for _, value := range detail.Values {
		metric, ok := cfg.MetricByID(value.MetricID)
		if !ok {
			continue
		}
		inputs = append(inputs, health.ReminderValueInput{
			MetricKey: metric.Key,
			Value:     value.Value,
			Secondary: value.Secondary,
			Subtype:   value.Subtype,
		})
	}
	items := health.ReminderAbnormalItems(cfg, inputs, assessments)
	if len(items) == 0 {
		return
	}
	recipients := make([]int64, 0, len(config.Recipients))
	for _, recipient := range config.Recipients {
		if recipient.Active && recipient.UserID != actor.ID {
			recipients = append(recipients, recipient.UserID)
		}
	}
	snapshot, err := health.FormatReminderSnapshot(items)
	if err != nil {
		slog.Warn("health.reminder.snapshot_failed", "member_id", member.ID, "err", err)
		return
	}
	summary := health.FormatReminderSummary(member.DisplayName, detail.Record.RecordDate, items)
	recordID := detail.Record.ID
	logID, inserted, err := s.store.OccupyHealthReminderLog(ctx, store.HealthReminderLogInput{
		MemberUserID:        member.ID,
		RecordID:            &recordID,
		RecordDate:          detail.Record.RecordDate,
		OperatorUserID:      actor.ID,
		ConfigVersion:       version,
		AbnormalMetrics:     snapshot,
		NotificationSummary: summary,
		RecipientIDs:        recipients,
	})
	if err != nil {
		slog.Warn("health.reminder.occupy_failed", "member_id", member.ID, "err", err)
		return
	}
	if !inserted {
		return
	}
	if len(recipients) == 0 {
		slog.Info("health.reminder.skipped", "log_id", logID, "member_id", member.ID, "reason", "no_recipient")
		return
	}
	if err := s.store.DeliverHealthReminder(ctx, logID); err != nil {
		slog.Warn("health.reminder.delivery_failed", "log_id", logID, "member_id", member.ID, "err", err)
		return
	}
	slog.Info("health.reminder.triggered", "log_id", logID, "member_id", member.ID, "items", len(items), "recipients", len(recipients))
}

func healthChangeKeys(changes []healthRecordChangeDTO) []string {
	keys := make([]string, 0, len(changes))
	for _, change := range changes {
		if key := strings.TrimSpace(change.MetricKey); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

func healthCanonicalValue(value, secondary string) string {
	value = strings.TrimSpace(value)
	secondary = strings.TrimSpace(secondary)
	if secondary != "" {
		return value + "/" + secondary
	}
	return value
}

func (s *Server) healthConflictRecord(ctx context.Context, cfg *health.Config, detail *store.HealthRecordDetail) *healthConflictRecordDTO {
	valueByKey := make(map[string]store.HealthRecordValue, len(detail.Values))
	for _, value := range detail.Values {
		valueByKey[value.MetricKey] = value
	}
	values := make([]healthConflictValueDTO, 0, len(detail.Values))
	for _, metric := range cfg.EnabledMetrics() {
		value, ok := valueByKey[metric.Key]
		if !ok {
			continue
		}
		values = append(values, healthConflictValueDTO{
			MetricKey: metric.Key,
			Value:     health.FormatDecimal(value.Value, metric.Decimals),
			Secondary: healthFormatSecondary(value.Secondary, metric.Decimals),
			Unit:      metric.Unit,
			Subtype:   value.Subtype,
		})
	}
	return &healthConflictRecordDTO{
		ID:         detail.Record.ID,
		RecordDate: detail.Record.RecordDate,
		Version:    detail.Record.Version,
		UpdatedBy:  s.healthUserRef(ctx, detail.Record.UpdatedBy),
		Values:     values,
	}
}

func (s *Server) healthVersionConflictError(ctx context.Context, cfg *health.Config, detail *store.HealthRecordDetail, baseValues []healthRecordBaseValueDTO, myKeys []string, actorID, baseVersion int64) *APIError {
	latest := s.healthConflictRecord(ctx, cfg, detail)
	latestMap := make(map[string]string, len(latest.Values))
	for _, value := range latest.Values {
		latestMap[value.MetricKey] = healthCanonicalValue(value.Value, value.Secondary)
	}
	baseMap := make(map[string]string, len(baseValues))
	for _, base := range baseValues {
		metric, ok := cfg.MetricByKey(strings.TrimSpace(base.MetricKey))
		if !ok {
			continue
		}
		baseMap[metric.Key] = healthCanonicalValue(base.Value, base.Secondary)
	}
	otherKeys := make([]string, 0, len(cfg.Metrics))
	for _, metric := range cfg.EnabledMetrics() {
		latestValue, inLatest := latestMap[metric.Key]
		baseValue, inBase := baseMap[metric.Key]
		if inLatest != inBase || latestValue != baseValue {
			otherKeys = append(otherKeys, metric.Key)
		}
	}
	overlapKeys := make([]string, 0, len(myKeys))
	for _, key := range myKeys {
		for _, other := range otherKeys {
			if key == other {
				overlapKeys = append(overlapKeys, key)
				break
			}
		}
	}
	slog.Warn("health.record.conflict", "actor_id", actorID, "member_id", detail.Record.MemberID, "record_id", detail.Record.ID, "record_date", detail.Record.RecordDate, "base_version", baseVersion, "latest_version", detail.Record.Version, "overlap_keys", overlapKeys)
	return &APIError{
		Status:  http.StatusConflict,
		Code:    "health.version_conflict",
		Message: "这条记录刚被家人更新过",
		Details: healthConflictDetails{
			Reason:           "version_mismatch",
			LatestVersion:    detail.Record.Version,
			MyChangedKeys:    myKeys,
			OtherChangedKeys: otherKeys,
			OverlapKeys:      overlapKeys,
			LatestRecord:     latest,
		},
	}
}

func (s *Server) healthRecordExistsError(ctx context.Context, cfg *health.Config, detail *store.HealthRecordDetail, changes []healthRecordChangeDTO, actorID int64) *APIError {
	myKeys := make([]string, 0, len(changes))
	for _, change := range changes {
		key := strings.TrimSpace(change.MetricKey)
		if key != "" {
			myKeys = append(myKeys, key)
		}
	}
	slog.Warn("health.record.conflict", "actor_id", actorID, "member_id", detail.Record.MemberID, "record_id", detail.Record.ID, "record_date", detail.Record.RecordDate, "base_version", 0, "latest_version", detail.Record.Version, "overlap_keys", []string{})
	return &APIError{
		Status:  http.StatusConflict,
		Code:    "health.version_conflict",
		Message: "这一天已经有记录，打开看看？",
		Details: healthConflictDetails{
			Reason:           "record_exists",
			LatestVersion:    detail.Record.Version,
			MyChangedKeys:    myKeys,
			OtherChangedKeys: []string{},
			OverlapKeys:      []string{},
			LatestRecord:     s.healthConflictRecord(ctx, cfg, detail),
		},
	}
}

func healthRecordDeletedError(memberID int64, date string) *APIError {
	return &APIError{
		Status:  http.StatusConflict,
		Code:    "health.record_deleted",
		Message: "这条记录已被家人删除",
		Details: healthRecordDeletedDetails{MemberID: memberID, RecordDate: date},
	}
}

func (s *Server) handleHealthRecordCreate(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	stashRequestBody(r)
	s.writeIdempotentWithErrorCode(w, r, actor, "idempotency.conflict", func() (int, any, error) {
		return s.createHealthRecord(r, actor)
	})
}

func (s *Server) createHealthRecord(r *http.Request, actor *model.User) (int, any, error) {
	start := time.Now()
	ctx := r.Context()
	memberID, err := parseID(r, "id")
	if err != nil {
		return 0, nil, err
	}
	member, err := s.healthMember(ctx, memberID)
	if err != nil {
		return 0, nil, err
	}
	if !canCheckinForMember(actor, member) {
		return 0, nil, notFound("成员不存在或已停用")
	}
	var req healthRecordWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		return 0, nil, err
	}
	if req.BaseVersion != 0 {
		return 0, nil, healthValidationError("新建记录不需要版本号", "baseVersion", "新建时版本号必须为 0")
	}
	date, err := s.healthRecordDate(ctx, req.RecordDate, member)
	if err != nil {
		return 0, nil, err
	}
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		return 0, nil, serverError(err)
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		return 0, nil, serverError(err)
	}
	loc, err := s.location(ctx)
	if err != nil {
		return 0, nil, serverError(err)
	}
	if len(req.Changes) == 0 {
		return 0, nil, healthValidationError("请至少填写一项", "changes", "至少设置一个指标")
	}
	existing, err := s.store.HealthRecordByDate(ctx, member.ID, date)
	if err != nil {
		return 0, nil, serverError(err)
	}
	if existing != nil {
		return 0, nil, s.healthRecordExistsError(ctx, cfg, existing, req.Changes, actor.ID)
	}
	lastGlucose := s.healthLastGlucoseSubtype(ctx, cfg, member.ID, date)
	age, ageKnown := healthAgeAt(member, date, loc)
	seen := make(map[string]bool, len(req.Changes))
	values := make([]store.HealthRecordValue, 0, len(req.Changes))
	for _, change := range req.Changes {
		action := strings.TrimSpace(change.Action)
		if action == "" {
			action = "set"
		}
		if action != "set" {
			return 0, nil, healthValidationError("新建记录只能设置指标值", change.MetricKey, "action 只能是 set")
		}
		key := strings.TrimSpace(change.MetricKey)
		if key == "" {
			return 0, nil, healthValidationError("指标不能为空", "metricKey", "请选择指标")
		}
		if seen[key] {
			return 0, nil, healthValidationError("同一指标不能重复提交", key, "指标重复")
		}
		seen[key] = true
		metric, ok := cfg.MetricByKey(key)
		if !ok || !metric.Enabled {
			return 0, nil, healthValidationError("指标不可用", key, "指标不存在或已停用")
		}
		primary, secondary, subtype, issues := health.ParseMetricValue(metric, health.DraftValue{
			MetricKey: key, Value: change.Value, Secondary: change.Secondary, Subtype: change.Subtype,
		}, age, ageKnown, lastGlucose)
		if len(issues) > 0 {
			return 0, nil, healthFieldIssueError(metric, issues[0])
		}
		values = append(values, store.HealthRecordValue{MetricID: metric.ID, Value: primary, Secondary: secondary, Subtype: subtype})
	}
	detail, err := s.store.CreateHealthRecord(ctx, member.ID, date, actor.ID, values)
	if errors.Is(err, store.ErrHealthRecordExists) {
		latest, loadErr := s.store.HealthRecordByDate(ctx, member.ID, date)
		if loadErr != nil {
			return 0, nil, serverError(loadErr)
		}
		if latest != nil {
			return 0, nil, s.healthRecordExistsError(ctx, cfg, latest, req.Changes, actor.ID)
		}
		return 0, nil, conflict("这一天已经有记录")
	}
	if err != nil {
		return 0, nil, serverError(err)
	}
	slog.Info("health.record.created", "actor_id", actor.ID, "member_id", member.ID, "record_id", detail.Record.ID, "record_date", date, "version", detail.Record.Version, "changed_keys", healthChangeKeys(req.Changes), "duration_ms", time.Since(start).Milliseconds())
	return s.healthRecordWriteResult(ctx, cfg, engine, actor, member, loc, detail, http.StatusCreated)
}

func (s *Server) handleHealthRecordPatch(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	stashRequestBody(r)
	s.writeIdempotentWithErrorCode(w, r, actor, "idempotency.conflict", func() (int, any, error) {
		return s.patchHealthRecord(r, actor)
	})
}

func (s *Server) patchHealthRecord(r *http.Request, actor *model.User) (int, any, error) {
	start := time.Now()
	ctx := r.Context()
	memberID, err := parseID(r, "id")
	if err != nil {
		return 0, nil, err
	}
	member, err := s.healthMember(ctx, memberID)
	if err != nil {
		return 0, nil, err
	}
	recordID, err := parseID(r, "recordId")
	if err != nil {
		return 0, nil, err
	}
	var req healthRecordWriteRequest
	if err := decodeJSON(r, &req); err != nil {
		return 0, nil, err
	}
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		return 0, nil, serverError(err)
	}
	engine, err := s.healthEngineFor(cfg)
	if err != nil {
		return 0, nil, serverError(err)
	}
	loc, err := s.location(ctx)
	if err != nil {
		return 0, nil, serverError(err)
	}
	detail, err := s.store.GetHealthRecordDetail(ctx, member.ID, recordID)
	if err != nil {
		return 0, nil, serverError(err)
	}
	if detail == nil {
		exists, err := s.store.HealthRecordExists(ctx, recordID)
		if err != nil {
			return 0, nil, serverError(err)
		}
		if exists {
			return 0, nil, notFound("记录不存在")
		}
		return 0, nil, healthRecordDeletedError(member.ID, req.RecordDate)
	}
	if !canEditHealthRecord(actor, member, &detail.Record) {
		return 0, nil, forbidden("只能修改本人或自己创建的记录")
	}
	if len(req.Changes) == 0 {
		return 0, nil, healthValidationError("没有需要保存的改动", "changes", "请至少修改一个指标")
	}
	if req.BaseVersion < 1 {
		return 0, nil, healthValidationError("缺少记录版本号", "baseVersion", "请携带打开时的记录版本")
	}
	date := detail.Record.RecordDate
	if raw := strings.TrimSpace(req.RecordDate); raw != "" && raw != date {
		return 0, nil, healthValidationError("记录日期不能修改", "recordDate", "如需更换日期请删除后重新打卡")
	}
	defaultSubtype := healthCheckinGlucoseSubtype(detail)
	if defaultSubtype == "" {
		defaultSubtype = s.healthLastGlucoseSubtype(ctx, cfg, member.ID, date)
	}
	age, ageKnown := healthAgeAt(member, date, loc)
	seen := make(map[string]bool, len(req.Changes))
	changes := make([]store.HealthValueChange, 0, len(req.Changes))
	myKeys := make([]string, 0, len(req.Changes))
	for _, change := range req.Changes {
		action := strings.TrimSpace(change.Action)
		if action == "" {
			action = "set"
		}
		if action != "set" && action != "clear" {
			return 0, nil, healthValidationError("改动动作不正确", change.MetricKey, "action 只能是 set 或 clear")
		}
		key := strings.TrimSpace(change.MetricKey)
		if key == "" {
			return 0, nil, healthValidationError("指标不能为空", "metricKey", "请选择指标")
		}
		if seen[key] {
			return 0, nil, healthValidationError("同一指标不能重复提交", key, "指标重复")
		}
		seen[key] = true
		metric, ok := cfg.MetricByKey(key)
		if !ok || !metric.Enabled {
			return 0, nil, healthValidationError("指标不可用", key, "指标不存在或已停用")
		}
		myKeys = append(myKeys, key)
		if action == "clear" {
			changes = append(changes, store.HealthValueChange{MetricID: metric.ID, Action: "clear"})
			continue
		}
		primary, secondary, subtype, issues := health.ParseMetricValue(metric, health.DraftValue{
			MetricKey: key, Value: change.Value, Secondary: change.Secondary, Subtype: change.Subtype,
		}, age, ageKnown, defaultSubtype)
		if len(issues) > 0 {
			return 0, nil, healthFieldIssueError(metric, issues[0])
		}
		changes = append(changes, store.HealthValueChange{
			MetricID: metric.ID, Action: "set", Value: primary, Secondary: secondary, Subtype: subtype,
		})
	}
	patched, err := s.store.PatchHealthRecord(ctx, member.ID, recordID, actor.ID, req.BaseVersion, changes)
	switch {
	case errors.Is(err, store.ErrHealthRecordDeleted):
		return 0, nil, healthRecordDeletedError(member.ID, date)
	case errors.Is(err, store.ErrHealthVersionConflict):
		latest, loadErr := s.store.GetHealthRecordDetail(ctx, member.ID, recordID)
		if loadErr != nil {
			return 0, nil, serverError(loadErr)
		}
		if latest == nil {
			return 0, nil, healthRecordDeletedError(member.ID, date)
		}
		return 0, nil, s.healthVersionConflictError(ctx, cfg, latest, req.BaseValues, myKeys, actor.ID, req.BaseVersion)
	case errors.Is(err, store.ErrHealthEmptyRecord):
		return 0, nil, &APIError{Status: http.StatusUnprocessableEntity, Code: "health.empty_record_use_delete", Message: "记录已清空，请改为删除这条记录"}
	case err != nil:
		return 0, nil, serverError(err)
	}
	slog.Info("health.record.updated", "actor_id", actor.ID, "member_id", member.ID, "record_id", patched.Record.ID, "record_date", date, "version", patched.Record.Version, "changed_keys", myKeys, "duration_ms", time.Since(start).Milliseconds())
	return s.healthRecordWriteResult(ctx, cfg, engine, actor, member, loc, patched, http.StatusOK)
}

func (s *Server) handleHealthRecordDelete(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	actor, _ := currentUser(r)
	ctx := r.Context()
	memberID, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	member, err := s.healthMember(ctx, memberID)
	if err != nil {
		writeError(w, err)
		return
	}
	recordID, err := parseID(r, "recordId")
	if err != nil {
		writeError(w, err)
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("baseVersion"))
	if raw == "" {
		writeError(w, healthValidationError("缺少记录版本号", "baseVersion", "删除记录需要携带当前版本"))
		return
	}
	baseVersion, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || baseVersion < 1 {
		writeError(w, healthValidationError("记录版本号不正确", "baseVersion", "请携带打开时的记录版本"))
		return
	}
	detail, err := s.store.GetHealthRecordDetail(ctx, member.ID, recordID)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if detail == nil {
		exists, checkErr := s.store.HealthRecordExists(ctx, recordID)
		if checkErr != nil {
			writeError(w, serverError(checkErr))
			return
		}
		if exists {
			writeError(w, notFound("记录不存在"))
			return
		}
		writeError(w, healthRecordDeletedError(member.ID, ""))
		return
	}
	if !canDeleteHealthRecord(actor, member, &detail.Record) {
		writeError(w, forbidden("只能删除本人或自己创建的记录"))
		return
	}
	cfg, err := s.store.LoadHealthConfig(ctx)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	err = s.store.DeleteHealthRecord(ctx, member.ID, recordID, baseVersion)
	switch {
	case errors.Is(err, store.ErrHealthRecordDeleted):
		writeError(w, healthRecordDeletedError(member.ID, detail.Record.RecordDate))
		return
	case errors.Is(err, store.ErrHealthVersionConflict):
		latest, loadErr := s.store.GetHealthRecordDetail(ctx, member.ID, recordID)
		if loadErr != nil {
			writeError(w, serverError(loadErr))
			return
		}
		if latest == nil {
			writeError(w, healthRecordDeletedError(member.ID, detail.Record.RecordDate))
			return
		}
		writeError(w, s.healthVersionConflictError(ctx, cfg, latest, nil, []string{}, actor.ID, baseVersion))
		return
	case err != nil:
		writeError(w, serverError(err))
		return
	}
	slog.Info("health.record.deleted", "actor_id", actor.ID, "member_id", member.ID, "record_id", recordID, "record_date", detail.Record.RecordDate, "version", baseVersion, "changed_keys", []string{}, "duration_ms", time.Since(start).Milliseconds())
	w.WriteHeader(http.StatusNoContent)
}
