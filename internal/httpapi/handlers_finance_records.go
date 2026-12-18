package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"mymoments/internal/auth"
	"mymoments/internal/media"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

func maskFinanceContent(content string) string {
	runes := []rune(content)
	if len(runes) <= 4 {
		return "****"
	}
	return "****" + string(runes[len(runes)-4:])
}

func maskRecord(r *model.FinanceRecord) {
	r.Content = maskFinanceContent(r.Content)
	r.ContentMasked = true
}

func recordAttachmentsURL(list []model.FinanceRecordAttachment) {
	for i := range list {
		list[i].URL = fmt.Sprintf("/api/v1/finance/record-attachments/%d", list[i].ID)
	}
}

func (s *Server) handleFinanceRecordsList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	q := r.URL.Query()
	items, err := s.store.ListFinanceRecords(r.Context(), isFinanceViewer(u), q.Get("categoryKey"), q.Get("keyword"), q.Get("visibility"))
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	for i := range items {
		recordAttachmentsURL(items[i].Attachments)
		maskRecord(&items[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "canWrite": canWriteRecord(u), "canDelete": canDeleteRecord(u)})
}

func (s *Server) handleFinanceRecordCategoriesList(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListFinanceRecordCategories(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleFinanceRecordCategoryPatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canWriteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有管理档案类别的权限"))
		return
	}
	key := r.PathValue("key")
	var in struct {
		Name       *string `json:"name"`
		IsDisabled *bool   `json:"isDisabled"`
		SortOrder  *int    `json:"sortOrder"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || utf8.RuneCountInString(name) > 12 {
			writeError(w, financeValidation("name", "类别名称需为 1–12 个字"))
			return
		}
		in.Name = &name
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.record_category.update", TargetType: "finance_record_category",
		Summary: "修改档案类别：" + key, Metadata: map[string]any{"key": key, "name": in.Name, "isDisabled": in.IsDisabled}, RequestID: requestIDFrom(r),
	}
	if err := s.store.UpdateFinanceRecordCategory(r.Context(), key, in.Name, in.IsDisabled, in.SortOrder, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "档案类别不存在"))
		return
	}
	items, err := s.store.ListFinanceRecordCategories(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) validateFinanceRecord(r *http.Request, in *model.FinanceRecordInput, rec *model.FinanceRecord, isCreate bool) *APIError {
	cats, err := s.store.ListFinanceRecordCategories(r.Context())
	if err != nil {
		return serverError(err)
	}
	var cat *store.RecordCategory
	for i := range cats {
		if cats[i].Key == in.CategoryKey {
			cat = &cats[i]
			break
		}
	}
	if cat == nil {
		return financeValidation("categoryKey", "请选择档案类别")
	}
	if cat.IsDisabled && (isCreate || rec.CategoryKey != in.CategoryKey) {
		return financeValidation("categoryKey", "该档案类别已停用")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 30 {
		return financeValidation("name", "名称需为 1–30 个字")
	}
	content := strings.TrimSpace(in.Content)
	if content == "" || strings.ContainsAny(content, "\r\n") || utf8.RuneCountInString(content) > 120 {
		return financeValidation("content", "内容为单行，最长 120 字")
	}
	placeholder := strings.ToLower(strings.TrimSpace(content))
	switch placeholder {
	case "暂无", "无", "没有", "无内容", "n/a", "na", "-", "/":
		return financeValidation("content", "请填写具体信息")
	}
	note := trimPtr(in.Note)
	if note != nil && utf8.RuneCountInString(*note) > 500 {
		return financeValidation("note", "备注最多 500 字")
	}
	visibility := in.Visibility
	if visibility == "" {
		visibility = "finance"
	}
	if visibility != "finance" && visibility != "family" {
		return financeValidation("visibility", "可见范围无效")
	}
	rec.CategoryKey = in.CategoryKey
	rec.Name = name
	rec.Content = content
	rec.Note = note
	rec.Visibility = visibility
	rec.SortOrder = in.SortOrder
	return nil
}

func (s *Server) handleFinanceRecordCreate(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canWriteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有新增账务档案的权限"))
		return
	}
	var in model.FinanceRecordInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	rec := &model.FinanceRecord{CreatedBy: u.ID, UpdatedBy: u.ID}
	if apiErr := s.validateFinanceRecord(r, &in, rec, true); apiErr != nil {
		writeError(w, apiErr)
		return
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.record.create", TargetType: "finance_record",
		Summary: "新增账务档案：" + rec.Name, Metadata: map[string]any{"categoryKey": rec.CategoryKey, "visibility": rec.Visibility}, RequestID: requestIDFrom(r),
	}
	id, err := s.store.CreateFinanceRecord(r.Context(), rec, audit)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, ""))
		return
	}
	created, err := s.store.GetFinanceRecord(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	recordAttachmentsURL(created.Attachments)
	maskRecord(created)
	writeJSON(w, http.StatusCreated, map[string]any{"record": created})
}

func (s *Server) handleFinanceRecordGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.store.GetFinanceRecord(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	if !canReadRecord(u, rec) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "档案不存在"))
		return
	}
	recordAttachmentsURL(rec.Attachments)
	reveal := r.URL.Query().Get("reveal") == "1"
	if reveal {
		if !canWriteRecord(u) && rec.Visibility != "family" {
			writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有查看完整内容的权限"))
			return
		}
		slog.Info("finance.record.reveal", "user_id", u.ID, "record_id", id)
	} else {
		maskRecord(rec)
	}
	writeJSON(w, http.StatusOK, map[string]any{"record": rec, "revealed": reveal})
}

func (s *Server) handleFinanceRecordPatch(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canWriteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有编辑账务档案的权限"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.store.GetFinanceRecord(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	prevVisibility := rec.Visibility
	var in model.FinanceRecordInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	if in.CategoryKey == "" {
		in.CategoryKey = rec.CategoryKey
	}
	if in.Name == "" {
		in.Name = rec.Name
	}
	if in.Content == "" {
		in.Content = rec.Content
	}
	if in.Visibility == "" {
		in.Visibility = rec.Visibility
	}
	if apiErr := s.validateFinanceRecord(r, &in, rec, false); apiErr != nil {
		writeError(w, apiErr)
		return
	}
	rec.UpdatedBy = u.ID
	action := "finance.record.update"
	if prevVisibility != rec.Visibility {
		action = "finance.record.visibility"
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: action, TargetType: "finance_record", TargetID: &id,
		Summary: "编辑账务档案：" + rec.Name, Metadata: map[string]any{"visibility": rec.Visibility, "prevVisibility": prevVisibility}, RequestID: requestIDFrom(r),
	}
	if err := s.store.UpdateFinanceRecord(r.Context(), rec, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	updated, err := s.store.GetFinanceRecord(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	recordAttachmentsURL(updated.Attachments)
	maskRecord(updated)
	writeJSON(w, http.StatusOK, map[string]any{"record": updated})
}

func (s *Server) handleFinanceRecordDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canDeleteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "只有管理员可以删除账务档案"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	rec, err := s.store.GetFinanceRecord(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	for _, a := range rec.Attachments {
		if err := os.Remove(s.mediaPath(a.StorageKey)); err != nil && !os.IsNotExist(err) {
			slog.Error("finance.record.cleanup_failed", "record_id", id, "key", a.StorageKey, "error", err)
			writeError(w, financeErr(http.StatusInternalServerError, "finance_conflict", "档案文件清理失败，请稍后重试"))
			return
		}
		_ = os.Remove(s.thumbPath(a.StorageKey))
	}
	audit := &store.AuditEntry{
		ActorID: &u.ID, Action: "finance.record.delete", TargetType: "finance_record", TargetID: &id,
		Summary: "删除账务档案：" + rec.Name, Metadata: map[string]any{"categoryKey": rec.CategoryKey}, RequestID: requestIDFrom(r),
	}
	if err := s.store.DeleteFinanceRecord(r.Context(), id, audit); err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleFinanceRecordAttachmentUpload(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canWriteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有为档案添加图片的权限"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.store.GetFinanceRecord(r.Context(), id); err != nil {
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	limit := int64(10 << 20)
	if r.ContentLength > limit+(1<<20) {
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_validation_failed", "单张图片不能超过 10 MiB"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_validation_failed", "单张图片不能超过 10 MiB"))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, financeValidation("file", "请选择要上传的图片"))
		return
	}
	defer file.Close()
	if header.Size <= 0 || header.Size > limit {
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_validation_failed", "单张图片不能超过 10 MiB"))
		return
	}
	count, err := s.store.ListRecordAttachments(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if len(count) >= 3 {
		writeError(w, financeErr(http.StatusUnprocessableEntity, "finance_quota_exceeded", "每条档案最多添加 3 张图片"))
		return
	}
	mimeType, kind, ok := media.Detect(file, header.Filename)
	if !ok || kind != "image" || !media.FinanceImageMIME[mimeType] {
		writeError(w, financeErr(http.StatusUnsupportedMediaType, "finance_validation_failed", "仅支持 JPEG、PNG、WebP、HEIC 图片"))
		return
	}
	total, err := s.store.MediaTotalBytes(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if total+header.Size > s.cfg.HouseholdQuota {
		remain := s.cfg.HouseholdQuota - total
		if remain < 0 {
			remain = 0
		}
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_quota_exceeded",
			fmt.Sprintf("家庭存储空间不足，剩余 %.1f MB，请先清理部分附件", float64(remain)/(1<<20))))
		return
	}
	token, err := auth.RandomToken(16)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	objectsDir := filepath.Join(s.cfg.MediaDir(), "objects")
	rawPath := filepath.Join(objectsDir, token+".upload")
	if _, err := media.SaveReader(rawPath, file, 0o750, 0o640); err != nil {
		writeError(w, serverError(err))
		return
	}
	finalMime := mimeType
	key := token + media.ExtFor(mimeType)
	finalPath := s.mediaPath(key)
	if media.IsHEIC(mimeType) {
		jpgPath := filepath.Join(objectsDir, token+".jpg")
		if err := media.TranscodeHEIC(rawPath, jpgPath); err != nil {
			_ = os.Remove(rawPath)
			writeError(w, financeErr(http.StatusUnsupportedMediaType, "finance_validation_failed", "这张照片格式不支持，请用 JPG 或 PNG"))
			return
		}
		_ = os.Remove(rawPath)
		finalMime = "image/jpeg"
		key = token + ".jpg"
		finalPath = jpgPath
	} else if err := os.Rename(rawPath, finalPath); err != nil {
		_ = os.Remove(rawPath)
		writeError(w, serverError(err))
		return
	}
	size := header.Size
	if info, statErr := os.Stat(finalPath); statErr == nil {
		size = info.Size()
	}
	att := &model.FinanceRecordAttachment{
		RecordID: id, StorageKey: key, OriginalName: filepath.Base(header.Filename),
		MimeType: finalMime, SizeBytes: size, CreatedBy: u.ID,
	}
	if _, err := s.store.CreateRecordAttachment(r.Context(), att, 3); err != nil {
		_ = os.Remove(finalPath)
		writeError(w, mapFinanceStoreError(err, "档案不存在"))
		return
	}
	if err := media.MakeThumbnail(finalPath, s.thumbPath(key)); err != nil {
		slog.Warn("finance.record.thumbnail_failed", "record_id", id, "error", err)
	}
	att.URL = fmt.Sprintf("/api/v1/finance/record-attachments/%d", att.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"attachment": att})
}

func (s *Server) handleFinanceRecordAttachmentGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	att, err := s.store.GetRecordAttachment(r.Context(), id)
	if err != nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	rec, err := s.store.GetFinanceRecord(r.Context(), att.RecordID)
	if err != nil || !canReadRecord(u, rec) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	thumb := r.URL.Query().Get("thumbnail") == "1"
	path := s.mediaPath(att.StorageKey)
	if thumb {
		path = s.thumbPath(att.StorageKey)
		if _, err := os.Stat(path); err != nil {
			if err := media.MakeThumbnail(s.mediaPath(att.StorageKey), path); err != nil {
				writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "缩略图不存在"))
				return
			}
		}
		w.Header().Set("Content-Type", "image/jpeg")
	} else {
		w.Header().Set("Content-Type", att.MimeType)
		if r.URL.Query().Get("download") == "1" && att.OriginalName != "" {
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+urlEscape(att.OriginalName))
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	f, err := os.Open(path)
	if err != nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件文件不存在"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	http.ServeContent(w, r, att.StorageKey, info.ModTime(), f)
}

func (s *Server) handleFinanceRecordAttachmentDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	if !canWriteRecord(u) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有删除档案图片的权限"))
		return
	}
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	att, err := s.store.GetRecordAttachment(r.Context(), id)
	if err != nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	if err := os.Remove(s.mediaPath(att.StorageKey)); err != nil && !os.IsNotExist(err) {
		slog.Error("finance.record.attachment_cleanup_failed", "attachment_id", id, "error", err)
		writeError(w, financeErr(http.StatusInternalServerError, "finance_conflict", "图片文件清理失败，请稍后重试"))
		return
	}
	_ = os.Remove(s.thumbPath(att.StorageKey))
	if err := s.store.DeleteRecordAttachment(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
			return
		}
		writeError(w, serverError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
