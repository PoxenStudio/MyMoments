package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mymoments/internal/auth"
	"mymoments/internal/media"
	"mymoments/internal/model"
	"mymoments/internal/store"
)

var mediaMIME = func() map[string]struct {
	kind string
	ext  string
} {
	out := make(map[string]struct {
		kind string
		ext  string
	}, len(media.Supported))
	for k, v := range media.Supported {
		out[k] = struct {
			kind string
			ext  string
		}{v.Kind, v.Ext}
	}
	return out
}()

var extMIME = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".heic": "image/heic", ".heif": "image/heif",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
}

func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	task, _ := s.loadTaskFor(r, w)
	if task == nil {
		return
	}
	if !canReadTask(u, task) {
		writeError(w, notFound("待办不存在"))
		return
	}
	if !canWriteTask(u, task) {
		writeError(w, forbidden("没有为该待办添加附件的权限"))
		return
	}
	if task.Status == "completed" || task.ArchivedAt != nil {
		writeError(w, badRequest("已完成或已归档的待办不能添加附件"))
		return
	}
	limit := s.cfg.MaxVideoBytes
	if r.ContentLength > limit {
		writeError(w, &APIError{Status: http.StatusRequestEntityTooLarge, Code: "media.too_large", Message: "文件超出大小限制"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeError(w, &APIError{Status: http.StatusRequestEntityTooLarge, Code: "media.too_large", Message: "文件超出大小限制"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, badRequest("请选择要上传的文件"))
		return
	}
	defer file.Close()
	if header.Size <= 0 {
		writeError(w, badRequest("文件为空"))
		return
	}
	mimeType, kind, ok := detectMedia(file, header.Filename)
	if !ok {
		writeError(w, &APIError{Status: http.StatusUnsupportedMediaType, Code: "media.unsupported_type", Message: "不支持的文件类型"})
		return
	}
	maxBytes := s.cfg.MaxImageBytes
	if kind == "audio" {
		maxBytes = s.cfg.MaxAudioBytes
	} else if kind == "video" {
		maxBytes = s.cfg.MaxVideoBytes
	}
	if header.Size > maxBytes {
		writeError(w, &APIError{Status: http.StatusRequestEntityTooLarge, Code: "media.too_large", Message: "文件超出大小限制"})
		return
	}
	total, err := s.store.MediaTotalBytes(r.Context())
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if total+header.Size > s.cfg.HouseholdQuota {
		writeError(w, &APIError{Status: http.StatusRequestEntityTooLarge, Code: "media.too_large", Message: "家庭存储空间已满"})
		return
	}
	occurrence := task.OccurrenceDate
	if v := strings.TrimSpace(r.FormValue("occurrenceDate")); v != "" {
		if err := checkDate(v); err != nil {
			writeError(w, err)
			return
		}
		occurrence = &v
	}
	count, err := s.store.CountMedia(r.Context(), task.ID, occurrence)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	if count >= 20 {
		writeError(w, badRequest("每个待办最多添加 20 个附件"))
		return
	}
	token, err := auth.RandomToken(16)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	objectsDir := filepath.Join(s.cfg.MediaDir(), "objects")
	rawPath := filepath.Join(objectsDir, token+".upload")
	written, err := media.SaveReader(rawPath, file, 0o750, 0o640)
	if err != nil {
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
			slog.Warn("media.heic_failed", "task_id", task.ID, "error", err)
			writeError(w, &APIError{Status: http.StatusUnsupportedMediaType, Code: "media.unsupported_type", Message: "这张照片格式不支持，请用 JPG 或 PNG"})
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
	if info, statErr := os.Stat(finalPath); statErr == nil {
		written = info.Size()
	}
	name := filepath.Base(header.Filename)
	taskMedia := &model.TaskMedia{
		TaskID:         task.ID,
		OccurrenceDate: occurrence,
		StorageKey:     key,
		OriginalName:   &name,
		MediaType:      kind,
		MimeType:       finalMime,
		SizeBytes:      written,
		CreatedBy:      u.ID,
	}
	id, err := s.store.CreateMedia(r.Context(), taskMedia)
	if err != nil {
		_ = os.Remove(finalPath)
		writeError(w, serverError(err))
		return
	}
	taskMedia.ID = id
	if kind == "image" {
		_ = s.makeThumbnail(taskMedia)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"media": taskMedia})
}

func (s *Server) handleMediaGet(w http.ResponseWriter, r *http.Request, thumbnail bool) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	media, err := s.store.GetMedia(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, notFound("附件不存在"))
			return
		}
		writeError(w, serverError(err))
		return
	}
	task, err := s.store.GetTask(r.Context(), media.TaskID)
	if err != nil || !canReadTask(u, task) || !s.canReadTaskMedia(r, u, task.ID) {
		writeError(w, notFound("附件不存在"))
		return
	}
	path := s.mediaPath(media.StorageKey)
	if thumbnail {
		if media.MediaType != "image" {
			writeError(w, notFound("缩略图不存在"))
			return
		}
		path = s.thumbPath(media.StorageKey)
		if _, err := os.Stat(path); err != nil {
			if err := s.makeThumbnail(media); err != nil {
				writeError(w, notFound("缩略图不存在"))
				return
			}
		}
		w.Header().Set("Content-Type", "image/jpeg")
	} else {
		w.Header().Set("Content-Type", media.MimeType)
		if media.OriginalName != nil {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": *media.OriginalName}))
		}
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	file, err := os.Open(path)
	if err != nil {
		writeError(w, notFound("附件文件不存在"))
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	http.ServeContent(w, r, media.StorageKey, info.ModTime(), file)
}

func (s *Server) handleMediaDelete(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r)
	id, err := parseID(r, "id")
	if err != nil {
		writeError(w, err)
		return
	}
	media, err := s.store.GetMedia(r.Context(), id)
	if err != nil {
		writeError(w, notFound("附件不存在"))
		return
	}
	task, err := s.store.GetTask(r.Context(), media.TaskID)
	if err != nil {
		writeError(w, notFound("附件不存在"))
		return
	}
	if !canReadTask(u, task) {
		writeError(w, notFound("附件不存在"))
		return
	}
	if !canWriteTask(u, task) {
		writeError(w, forbidden("没有删除该附件的权限"))
		return
	}
	if err := s.store.DeleteMedia(r.Context(), id); err != nil {
		writeError(w, serverError(err))
		return
	}
	if err := os.Remove(s.mediaPath(media.StorageKey)); err != nil && !os.IsNotExist(err) {
		writeError(w, serverError(err))
		return
	}
	_ = os.Remove(s.thumbPath(media.StorageKey))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTaskMediaList(w http.ResponseWriter, r *http.Request) {
	task, _ := s.loadTaskFor(r, w)
	if task == nil {
		return
	}
	u, _ := currentUser(r)
	if !canReadTask(u, task) {
		writeError(w, notFound("待办不存在"))
		return
	}
	occurrence := task.OccurrenceDate
	if v := strings.TrimSpace(r.URL.Query().Get("occurrenceDate")); v != "" {
		occurrence = &v
	}
	items, err := s.store.ListMedia(r.Context(), task.ID, occurrence)
	if err != nil {
		writeError(w, serverError(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) mediaPath(key string) string {
	return filepath.Join(s.cfg.MediaDir(), "objects", key)
}

func (s *Server) thumbPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(s.cfg.MediaDir(), "thumbs", hex.EncodeToString(sum[:16])+".jpg")
}

func (s *Server) makeThumbnail(m *model.TaskMedia) error {
	src, err := os.Open(s.mediaPath(m.StorageKey))
	if err != nil {
		return err
	}
	defer src.Close()
	img, _, err := image.Decode(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.cfg.MediaDir(), "thumbs"), 0o750); err != nil {
		return err
	}
	scaled := scaleToWidth(img, 480)
	tmp := s.thumbPath(m.StorageKey) + ".tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(out, scaled, &jpeg.Options{Quality: 80}); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.thumbPath(m.StorageKey))
}

func scaleToWidth(src image.Image, maxWidth int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxWidth {
		return src
	}
	nw := maxWidth
	nh := h * maxWidth / w
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*h/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*w/nw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func (s *Server) removeMediaFiles(items []model.TaskMedia) {
	for _, m := range items {
		_ = os.Remove(s.mediaPath(m.StorageKey))
		_ = os.Remove(s.thumbPath(m.StorageKey))
	}
}

func detectMedia(file interface {
	Read([]byte) (int, error)
	Seek(int64, int) (int64, error)
}, filename string) (string, string, bool) {
	return media.Detect(file, filename)
}
