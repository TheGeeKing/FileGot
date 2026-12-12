package update

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
)

// releaseKey is the base64 Ed25519 public key that release checksums are signed
// with. It is empty until the key is generated (see ADR 0004), which leaves
// installing disabled.
//
//go:embed release_key.pub
var releaseKey string

// PublicKey returns the embedded release key, or nil if there is none.
func PublicKey() ed25519.PublicKey {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(releaseKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	return key
}

// verifiedChecksum returns the hex SHA-256 listed for name in checksums, after
// checking that the whole list is signed by key.
func verifiedChecksum(key ed25519.PublicKey, checksums, signature []byte, name string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(signature)))
	if err != nil || !ed25519.Verify(key, checksums, decoded) {
		return "", fmt.Errorf("release signature is not valid")
	}
	scanner := bufio.NewScanner(bytes.NewReader(checksums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[1] == name {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no checksum listed for %s", name)
}
