package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	PayloadFile   = "file"
	PayloadMedia  = "media"
	PayloadText   = "text"
	PayloadURL    = "url"
	PayloadBundle = "bundle"
)

type Manifest struct {
	TransferID  string `json:"transfer_id"`
	Name        string `json:"name"`
	TotalSize   int64  `json:"total_size"`
	EntryCount  int    `json:"entry_count"`
	IsArchive   bool   `json:"is_archive"`
	Compressed  bool   `json:"compressed"`
	Resumable   bool   `json:"resumable"`
	ChunkSize   int    `json:"chunk_size"`
	PayloadType   string `json:"payload_type,omitempty"`
	MIMEType      string `json:"mime_type,omitempty"`
	InlineText    string `json:"inline_text,omitempty"`
	ThumbnailB64  string `json:"thumbnail_b64,omitempty"`
	ThumbnailMIME string `json:"thumbnail_mime,omitempty"`
}

func (m Manifest) EffectivePayloadType() string {
	switch m.PayloadType {
	case PayloadFile, PayloadMedia, PayloadText, PayloadURL, PayloadBundle:
		return m.PayloadType
	}
	if m.IsArchive && m.EntryCount > 1 {
		return PayloadBundle
	}
	return PayloadFile
}

func ClassifyFilePayload(path string) (string, string) {
	m := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
	if idx := strings.IndexByte(m, ';'); idx >= 0 {
		m = strings.TrimSpace(m[:idx])
	}
	if m == "" {
		if f, err := os.Open(path); err == nil {
			buf := make([]byte, 512)
			n, _ := f.Read(buf)
			_ = f.Close()
			if n > 0 {
				m = http.DetectContentType(buf[:n])
				if idx := strings.IndexByte(m, ';'); idx >= 0 {
					m = strings.TrimSpace(m[:idx])
				}
			}
		}
	}
	if strings.HasPrefix(m, "image/") || strings.HasPrefix(m, "video/") {
		return PayloadMedia, m
	}
	return PayloadFile, m
}

func IsSafeWebURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return strings.TrimSpace(u.Host) != ""
}

func tryImageThumbnail(path, payloadType, mimeType string) (string, string) {
	if payloadType != PayloadMedia || !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return "", ""
	}
	b64, outMIME, err := GenerateThumbnail(path, mimeType)
	if err != nil {
		return "", ""
	}
	return b64, outMIME
}

func BuildManifest(paths []string, chunkSize int, compress bool) (*Manifest, error) {
	if len(paths) == 0 {
		return nil, errors.New("no paths provided")
	}

	if len(paths) == 1 {
		p := paths[0]
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("stat %q: %w", p, err)
		}
		if info.Mode().IsRegular() {
			tid, err := fileTransferID(p, info)
			if err != nil {
				return nil, err
			}
			pt, mt := ClassifyFilePayload(p)
			thumbB64, thumbMIME := tryImageThumbnail(p, pt, mt)
			return &Manifest{
				TransferID:    tid,
				Name:          filepath.Base(p),
				TotalSize:     info.Size(),
				EntryCount:    1,
				IsArchive:     false,
				Compressed:    false,
				Resumable:     true,
				ChunkSize:     chunkSize,
				PayloadType:   pt,
				MIMEType:      mt,
				ThumbnailB64:  thumbB64,
				ThumbnailMIME: thumbMIME,
			}, nil
		}
	}

	var totalSize int64
	var entryCount int
	var firstImagePath, firstImageMIME string
	h := sha256.New()
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("stat %q: %w", p, err)
		}
		if info.IsDir() {
			err := filepath.WalkDir(p, func(cur string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				if d.IsDir() {
					return nil
				}
				fi, err := d.Info()
				if err != nil {
					return err
				}
				if fi.Mode().IsRegular() {
					totalSize += fi.Size()
					entryCount++
					_, _ = fmt.Fprintf(h, "%s|%d\n", cur, fi.Size())
					if firstImagePath == "" {
						if pt, mt := ClassifyFilePayload(cur); pt == PayloadMedia && strings.HasPrefix(strings.ToLower(mt), "image/") {
							firstImagePath, firstImageMIME = cur, mt
						}
					}
				}
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("walk %q: %w", p, err)
			}
		} else if info.Mode().IsRegular() {
			totalSize += info.Size()
			entryCount++
			_, _ = fmt.Fprintf(h, "%s|%d\n", p, info.Size())
			if firstImagePath == "" {
				if pt, mt := ClassifyFilePayload(p); pt == PayloadMedia && strings.HasPrefix(strings.ToLower(mt), "image/") {
					firstImagePath, firstImageMIME = p, mt
				}
			}
		} else {
			return nil, fmt.Errorf("unsupported file type for %q", p)
		}
	}

	name := filepath.Base(filepath.Clean(paths[0]))
	if len(paths) > 1 {
		name = fmt.Sprintf("%s_and_%d_more", name, len(paths)-1)
	}
	pt := PayloadBundle
	if entryCount <= 1 {
		pt = PayloadFile
	}
	var thumbB64, thumbMIME string
	if firstImagePath != "" {
		thumbB64, thumbMIME = tryImageThumbnail(firstImagePath, PayloadMedia, firstImageMIME)
	}
	return &Manifest{
		TransferID:    hex.EncodeToString(h.Sum(nil))[:16],
		Name:          name,
		TotalSize:     totalSize,
		EntryCount:    entryCount,
		IsArchive:     true,
		Compressed:    compress,
		Resumable:     false,
		ChunkSize:     chunkSize,
		PayloadType:   pt,
		ThumbnailB64:  thumbB64,
		ThumbnailMIME: thumbMIME,
	}, nil
}

func fileTransferID(path string, info os.FileInfo) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s|%d|%d|", filepath.Base(path), info.Size(), info.ModTime().UnixNano())
	_, _ = io.CopyN(h, f, 64*1024)
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true,
	"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
	"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func SanitizeFilename(name string) (string, error) {
	if strings.ContainsRune(name, '\x00') {
		return "", errors.New("filename contains NUL byte")
	}

	if len(name) >= 2 && name[1] == ':' && ((name[0] >= 'a' && name[0] <= 'z') || (name[0] >= 'A' && name[0] <= 'Z')) {
		return "", fmt.Errorf("filename %q contains drive prefix", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("filename %q contains path separator", name)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("invalid filename %q", name)
	}
	stem := name
	if idx := strings.IndexByte(stem, '.'); idx >= 0 {
		stem = stem[:idx]
	}
	if windowsReservedNames[strings.ToUpper(stem)] {
		return "", fmt.Errorf("filename %q is a reserved device name", name)
	}
	return name, nil
}

func SafeJoin(baseDir, relPath string) (string, error) {
	if strings.ContainsRune(relPath, '\x00') {
		return "", errors.New("path contains NUL byte")
	}
	normalized := strings.ReplaceAll(relPath, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("absolute path %q rejected", relPath)
	}
	if len(normalized) >= 2 && normalized[1] == ':' && ((normalized[0] >= 'a' && normalized[0] <= 'z') || (normalized[0] >= 'A' && normalized[0] <= 'Z')) {
		return "", fmt.Errorf("drive-prefixed path %q rejected", relPath)
	}

	parts := strings.Split(normalized, "/")
	cleanParts := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return "", fmt.Errorf("path traversal %q rejected", relPath)
		}
		safe, err := SanitizeFilename(part)
		if err != nil {
			return "", err
		}
		cleanParts = append(cleanParts, safe)
	}
	if len(cleanParts) == 0 {
		return "", fmt.Errorf("empty relative path %q", relPath)
	}

	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	target := filepath.Join(append([]string{absBase}, cleanParts...)...)
	rel, err := filepath.Rel(absBase, target)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes destination directory", relPath)
	}
	return target, nil
}

func ResolveConflictPath(destPath string) string {
	if _, err := os.Stat(destPath); os.IsNotExist(err) {
		return destPath
	}
	dir := filepath.Dir(destPath)
	base := filepath.Base(destPath)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 100000; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return destPath
}
