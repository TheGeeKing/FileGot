package update

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SignRelease writes SHA256SUMS for the zip files in directory, and signs it
// with privateKey, the base64 Ed25519 seed. trusted is the key the released
// program embeds: once there is one, an unsigned or wrongly signed release is an
// error. Without either key only the checksums are written.
func SignRelease(directory, privateKey string, trusted ed25519.PublicKey) error {
	archives, err := filepath.Glob(filepath.Join(directory, "*.zip"))
	if err != nil {
		return err
	}
	if len(archives) == 0 {
		return fmt.Errorf("no zip files in %s", directory)
	}
	var checksums strings.Builder
	for _, path := range archives {
		sum, err := fileSHA256(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&checksums, "%x  %s\n", sum, filepath.Base(path))
	}
	list := []byte(checksums.String())
	if err := os.WriteFile(filepath.Join(directory, checksumsName), list, 0o644); err != nil {
		return err
	}

	privateKey = strings.TrimSpace(privateKey)
	if privateKey == "" {
		if trusted != nil {
			return fmt.Errorf("the program embeds a release key but no signing key was given")
		}
		return nil
	}
	seed, err := base64.StdEncoding.DecodeString(privateKey)
	if err != nil || len(seed) != ed25519.SeedSize {
		return fmt.Errorf("signing key is not a base64 Ed25519 seed")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if trusted != nil && !trusted.Equal(key.Public()) {
		return fmt.Errorf("signing key does not match the embedded release key")
	}
	signature := base64.StdEncoding.EncodeToString(ed25519.Sign(key, list))
	return os.WriteFile(filepath.Join(directory, signatureName), []byte(signature+"\n"), 0o644)
}

func fileSHA256(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return nil, err
	}
	return hash.Sum(nil), nil
}
