package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mymoments/internal/auth"
	"mymoments/internal/finance"
	"mymoments/internal/media"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

func (s *Server) handleFinanceEntryAttachmentUpload(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	if !canEditEntry(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有为该账目添加图片的权限"))
		return
	}
	limit := int64(finance.MaxEntryImageB)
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
	if header.Size <= 0 {
		writeError(w, financeValidation("file", "文件为空"))
		return
	}
	if header.Size > limit {
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_validation_failed", "单张图片不能超过 10 MiB"))
		return
	}
	clientKey := strings.TrimSpace(r.FormValue("clientKey"))
	if len(clientKey) > 120 {
		clientKey = clientKey[:120]
	}
	if clientKey != "" {
		if existing, err := s.store.GetEntryAttachmentByClientKey(r.Context(), id, clientKey); err == nil {
			existing.URL = fmt.Sprintf("/api/v1/finance/attachments/%d", existing.ID)
			writeJSON(w, http.StatusOK, map[string]any{"attachment": existing})
			return
		}
	}
	count, err := s.store.CountEntryAttachments(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if count >= finance.MaxEntryImages {
		writeError(w, financeErr(http.StatusUnprocessableEntity, "finance_quota_exceeded", "每笔账目最多添加 9 张图片"))
		return
	}
	mimeType, kind, ok := media.Detect(file, header.Filename)
	if !ok || kind != "image" {
		writeError(w, financeErr(http.StatusUnsupportedMediaType, "finance_validation_failed", "仅支持 JPEG、PNG、WebP、HEIC 图片"))
		return
	}
	if !media.FinanceImageMIME[mimeType] {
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
	if err := os.MkdirAll(objectsDir, 0o750); err != nil {
		writeError(w, serverError(err))
		return
	}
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
			slog.Warn("finance.attachment.heic_failed", "entry_id", id, "error", err)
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
	if total+size > s.cfg.HouseholdQuota {
		_ = os.Remove(finalPath)
		writeError(w, financeErr(http.StatusRequestEntityTooLarge, "finance_quota_exceeded", "家庭存储空间不足，请先清理部分附件"))
		return
	}
	name := filepath.Base(header.Filename)
	att := &model.FinanceAttachment{
		EntryID: &id, StorageKey: key, OriginalName: name, MimeType: finalMime,
		SizeBytes: size, CreatedBy: u.ID,
	}
	_, err = s.store.CreateEntryAttachment(r.Context(), att, clientKey, finance.MaxEntryImages)
	if err != nil {
		if clientKey != "" && errors.Is(err, store.ErrConflict) {
			if existing, gerr := s.store.GetEntryAttachmentByClientKey(r.Context(), id, clientKey); gerr == nil {
				_ = os.Remove(finalPath)
				existing.URL = fmt.Sprintf("/api/v1/finance/attachments/%d", existing.ID)
				writeJSON(w, http.StatusOK, map[string]any{"attachment": existing})
				return
			}
		}
		_ = os.Remove(finalPath)
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if err := media.MakeThumbnail(finalPath, s.thumbPath(key)); err != nil {
		slog.Warn("finance.attachment.thumbnail_failed", "entry_id", id, "attachment_id", att.ID, "error", err)
	}
	att.URL = fmt.Sprintf("/api/v1/finance/attachments/%d", att.ID)
	slog.Info("finance.attachment.created", "user_id", u.ID, "entry_id", id, "attachment_id", att.ID, "size", size)
	writeJSON(w, http.StatusCreated, map[string]any{"attachment": att})
}

func (s *Server) handleFinanceEntryAttachmentsList(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), id)
	if err != nil {
		writeError(w, mapFinanceStoreError(err, "账目不存在"))
		return
	}
	if !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "账目不存在"))
		return
	}
	items, err := s.store.ListEntryAttachments(r.Context(), id)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	for i := range items {
		items[i].URL = fmt.Sprintf("/api/v1/finance/attachments/%d", items[i].ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleFinanceAttachmentGet(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	att, err := s.store.GetEntryAttachment(r.Context(), id)
	if err != nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	if att.EntryID == nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), *att.EntryID)
	if err != nil || !canReadEntry(u, entry) {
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

func (s *Server) handleFinanceAttachmentDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	att, err := s.store.GetEntryAttachment(r.Context(), id)
	if err != nil || att.EntryID == nil {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), *att.EntryID)
	if err != nil || !canReadEntry(u, entry) {
		writeError(w, financeErr(http.StatusNotFound, "finance_entry_not_found", "附件不存在"))
		return
	}
	if !canEditEntry(u, entry) {
		writeError(w, financeErr(http.StatusForbidden, "finance_forbidden", "没有删除该图片的权限"))
		return
	}
	if err := os.Remove(s.mediaPath(att.StorageKey)); err != nil && !os.IsNotExist(err) {
		slog.Error("finance.attachment.cleanup_failed", "attachment_id", id, "error", err)
		writeError(w, financeErr(http.StatusInternalServerError, "finance_conflict", "图片文件清理失败，请稍后重试"))
		return
	}
	_ = os.Remove(s.thumbPath(att.StorageKey))
	if err := s.store.DeleteEntryAttachment(r.Context(), id); err != nil {
		writeError(w, mapFinanceStoreError(err, "附件不存在"))
		return
	}
	slog.Info("finance.attachment.deleted", "user_id", u.ID, "attachment_id", id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) canReadTaskMedia(r *http.Request, u *model.User, taskID int64) bool {
	entryID, ok, err := s.store.FinanceLinkEntryByTask(r.Context(), taskID)
	if err != nil {
		return false
	}
	if !ok {
		return true
	}
	entry, err := s.store.GetFinanceEntry(r.Context(), entryID)
	if err != nil {
		return false
	}
	return canReadEntry(u, entry)
}

func urlEscape(v string) string {
	return strings.ReplaceAll(strings.ReplaceAll(v, " ", "%20"), "/", "%2F")
}
