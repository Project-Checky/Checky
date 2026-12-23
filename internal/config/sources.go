package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// HashFiles returns a fingerprint of the files a feeder reads: the names and the bytes of those that exist. The
// folder and the time of a change do not count.
func HashFiles(paths ...string) (string, error) {
	digest := sha256.New()
	for _, path := range slices.Sorted(slices.Values(paths)) {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("fingerprint a source: %w", err)
		}
		digest.Write([]byte(filepath.Base(path) + "\x00")) // a hash.Hash never returns an error
		digest.Write(data)
		digest.Write([]byte{0})
	}
	return hex.EncodeToString(digest.Sum(nil))[:32], nil
}
