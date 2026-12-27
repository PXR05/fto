package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"os"
	"path/filepath"
)

func PartPath(destDir, safeName, transferID string) string {
	shortID := transferID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	return filepath.Join(destDir, "."+safeName+"."+shortID+".fto.part")
}

func InspectPartial(partPath string, expectedSize int64) (int64, string, error) {
	info, err := os.Stat(partPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, "", nil
		}
		return 0, "", err
	}
	if !info.Mode().IsRegular() {
		return 0, "", nil
	}
	size := info.Size()
	if size <= 0 || size >= expectedSize {
		return 0, "", nil
	}
	f, err := os.Open(partPath)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.CopyN(h, f, size); err != nil {
		return 0, "", err
	}
	return size, hex.EncodeToString(h.Sum(nil)), nil
}

func VerifyPrefixSHA256(file *os.File, offset int64, expectedHex string) (hash.Hash, bool, error) {
	if offset <= 0 || expectedHex == "" {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return nil, false, err
		}
		return sha256.New(), false, nil
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, false, err
	}
	h := sha256.New()
	n, err := io.CopyN(h, file, offset)
	if err != nil || n != offset {
		if _, serr := file.Seek(0, io.SeekStart); serr != nil {
			return nil, false, serr
		}
		return sha256.New(), false, nil
	}

	gotHex := hex.EncodeToString(h.Sum(nil))
	if gotHex != expectedHex {
		if _, serr := file.Seek(0, io.SeekStart); serr != nil {
			return nil, false, serr
		}
		return sha256.New(), false, nil
	}
	return h, true, nil
}
