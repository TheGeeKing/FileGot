package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestSignRelease(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	seed := base64.StdEncoding.EncodeToString(private.Seed())
	otherPublic, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, archiveName), []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := SignRelease(directory, "", nil); err != nil {
		t.Fatalf("without any key: %v", err)
	}
	if _, err := os.Stat(filepath.Join(directory, signatureName)); err == nil {
		t.Fatal("unsigned release should have no signature")
	}
	if err := SignRelease(directory, "", public); err == nil {
		t.Fatal("missing signing key should fail once a key is embedded")
	}
	if err := SignRelease(directory, seed, otherPublic); err == nil {
		t.Fatal("mismatched signing key should fail")
	}
	if err := SignRelease(directory, seed+"\n", public); err != nil {
		t.Fatal(err)
	}

	checksums, err := os.ReadFile(filepath.Join(directory, checksumsName))
	if err != nil {
		t.Fatal(err)
	}
	signature, err := os.ReadFile(filepath.Join(directory, signatureName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifiedChecksum(public, checksums, signature, archiveName); err != nil {
		t.Fatalf("client rejects the signed release: %v", err)
	}
}
