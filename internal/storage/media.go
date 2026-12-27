package storage

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

const TelegramRootFolder = "/Telegram"

var categoryRules = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Photos", regexp.MustCompile(`(?i)^(jpe?g|png|gif|webp|bmp|heic|heif|tiff?|svg|ico|raw|cr2|nef|dng|psd)$`)},
	{"Videos", regexp.MustCompile(`(?i)^(mp4|mkv|avi|mov|wmv|flv|webm|m4v|3gp|ts|mts|m2ts|mpe?g|vob)$`)},
	{"Music", regexp.MustCompile(`(?i)^(mp3|wav|flac|aac|ogg|oga|opus|m4a|wma|aiff?|mid|midi)$`)},
	{"Documents", regexp.MustCompile(`(?i)^(pdf|docx?|xlsx?|xlsm|pptx?|txt|rtf|odt|ods|odp|csv|epub|mobi|azw3?|md|json|xml|html?|srt|ass)$`)},
	{"Programs", regexp.MustCompile(`(?i)^(exe|msi|msix|appx|apk|apks|xapk|apkm|aab|dmg|pkg|deb|rpm|appimage|bat|cmd|ps1|jar|sh|reg)$`)},
	{"Archives", regexp.MustCompile(`(?i)^(zip|rar|7z|tar|gz|tgz|bz2|xz|zst|iso|img|cab)$`)},
}

var reservedWindows = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\..*)?$`)

// PartCaptionRe matches multi-part captions written by both English "(part 1/3)"
// and legacy Portuguese "(parte 1/3)" clients (fixing Tele2Drive's fork bug).
var PartCaptionRe = regexp.MustCompile(`(?i)\((?:part|parte)\s+\d+(?:\s*/\s*\d+)?\)\s*$`)

// ClassifyMedia maps a filename and MIME type into one of the standard import categories.
func ClassifyMedia(name, mimeType string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	for _, r := range categoryRules {
		if r.re.MatchString(ext) {
			return r.name
		}
	}
	m := strings.ToLower(mimeType)
	switch {
	case strings.HasPrefix(m, "image/"):
		return "Photos"
	case strings.HasPrefix(m, "video/"):
		return "Videos"
	case strings.HasPrefix(m, "audio/"):
		return "Music"
	case strings.Contains(m, "pdf") || strings.Contains(m, "msword") || strings.Contains(m, "officedocument") || strings.HasPrefix(m, "text/"):
		return "Documents"
	case strings.Contains(m, "android.package") || strings.Contains(m, "msdownload") || strings.Contains(m, "x-msi"):
		return "Programs"
	case strings.Contains(m, "zip") || strings.Contains(m, "rar") || strings.Contains(m, "7z") || strings.Contains(m, "compressed") || strings.Contains(m, "tar"):
		return "Archives"
	default:
		return "Other"
	}
}

// SafeFileName sanitizes a filename for Windows, macOS, and Linux filesystems.
func SafeFileName(s, fallback string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
			b.WriteRune('_')
		} else if unicode.IsSpace(r) {
			b.WriteRune(' ')
		} else {
			b.WriteRune(r)
		}
	}
	n := strings.Join(strings.Fields(b.String()), " ")
	n = strings.TrimRight(n, ". ")
	if reservedWindows.MatchString(n) {
		n = "_" + n
	}
	if n == "" {
		if fallback != "" {
			return fallback
		}
		return "unnamed"
	}
	if len([]rune(n)) > 150 {
		ext := path.Ext(n)
		if len([]rune(ext)) > 12 {
			ext = string([]rune(ext)[:12])
		}
		runes := []rune(n)
		limit := 150 - len([]rune(ext))
		if limit < 1 {
			limit = 1
		}
		n = string(runes[:limit]) + ext
	}
	return n
}

// IsMultiPartCaption checks whether a Telegram message caption identifies a split chunk.
func IsMultiPartCaption(caption string) bool {
	return PartCaptionRe.MatchString(strings.TrimSpace(caption))
}
