package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var ErrUnsupported = errors.New("unsupported media type")

var ErrHEICUnsupported = errors.New("heic transcode unavailable")

// MIMEInfo 描述支持的文件类型。
type MIMEInfo struct {
	Kind string
	Ext  string
}

// Supported 是共享 MIME 白名单；财务附件只使用图片部分。
var Supported = map[string]MIMEInfo{
	"image/jpeg":      {"image", ".jpg"},
	"image/png":       {"image", ".png"},
	"image/gif":       {"image", ".gif"},
	"image/webp":      {"image", ".webp"},
	"image/heic":      {"image", ".heic"},
	"image/heif":      {"image", ".heif"},
	"audio/mpeg":      {"audio", ".mp3"},
	"audio/mp4":       {"audio", ".m4a"},
	"audio/aac":       {"audio", ".aac"},
	"audio/wav":       {"audio", ".wav"},
	"audio/x-wav":     {"audio", ".wav"},
	"audio/ogg":       {"audio", ".ogg"},
	"video/mp4":       {"video", ".mp4"},
	"video/webm":      {"video", ".webm"},
	"video/quicktime": {"video", ".mov"},
}

// FinanceImageMIME 是记账与档案附件允许的图片类型。
var FinanceImageMIME = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true, "image/heic": true, "image/heif": true,
}

var extMIME = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".heic": "image/heic", ".heif": "image/heif",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav", ".ogg": "audio/ogg", ".oga": "audio/ogg",
	".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
}

// Detect 根据内容与扩展名识别 MIME 与类型。
func Detect(file io.ReadSeeker, filename string) (string, string, bool) {
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", "", false
	}
	head = head[:n]
	if len(head) >= 12 && bytes.Equal(head[4:8], []byte("ftyp")) {
		brand := string(head[8:12])
		switch brand {
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			mimeType := "image/heic"
			if brand == "mif1" || brand == "msf1" || brand == "heif" {
				mimeType = "image/heif"
			}
			return mimeType, "image", true
		}
	}
	sniffed := sniffContent(head)
	if info, ok := Supported[sniffed]; ok {
		return sniffed, info.Kind, true
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if mimeType, ok := extMIME[ext]; ok {
		info := Supported[mimeType]
		return mimeType, info.Kind, true
	}
	return "", "", false
}

func sniffContent(head []byte) string {
	ct := httpDetect(head)
	return ct
}

// ExtFor 返回 MIME 对应扩展名。
func ExtFor(mimeType string) string {
	if info, ok := Supported[mimeType]; ok {
		return info.Ext
	}
	return ""
}

// IsHEIC 判断是否为需要转码的 HEIC/HEIF 图片。
func IsHEIC(mimeType string) bool {
	return mimeType == "image/heic" || mimeType == "image/heif"
}

// TranscodeHEIC 将 HEIC 转为 JPEG；优先 heif-convert，其次 ImageMagick 与 macOS sips。
func TranscodeHEIC(srcPath, dstPath string) error {
	candidates := [][]string{
		{"heif-convert", "-q", "85", srcPath, dstPath},
		{"magick", srcPath, "-quality", "85", dstPath},
		{"sips", "-s", "format", "jpeg", srcPath, "--out", dstPath},
	}
	lastErr := ErrHEICUnsupported
	for _, argv := range candidates {
		bin, err := exec.LookPath(argv[0])
		if err != nil {
			continue
		}
		cmd := exec.Command(bin, argv[1:]...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			lastErr = errors.New("transcode heic: " + err.Error() + ": " + string(out))
			continue
		}
		if info, statErr := os.Stat(dstPath); statErr == nil && info.Size() > 0 {
			return nil
		}
	}
	return lastErr
}

// ScaleToWidth 按宽度等比缩放图片。
func ScaleToWidth(src image.Image, maxWidth int) image.Image {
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

// ThumbPath 计算缩略图文件路径。
func ThumbPath(mediaDir, key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(mediaDir, "thumbs", hex.EncodeToString(sum[:16])+".jpg")
}

// MakeThumbnail 从原图生成缩略图。
func MakeThumbnail(srcPath, thumbPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	img, _, err := image.Decode(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(thumbPath), 0o750); err != nil {
		return err
	}
	scaled := ScaleToWidth(img, 480)
	tmp := thumbPath + ".tmp"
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
	return os.Rename(tmp, thumbPath)
}

// SaveReader 把内容写入指定路径，返回写入字节数。
func SaveReader(dstPath string, r io.Reader, dirMode, fileMode os.FileMode) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), dirMode); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, fileMode)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return 0, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return 0, closeErr
	}
	return n, nil
}
