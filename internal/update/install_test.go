package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

const archiveName = "FileGot-0.5.0-windows-amd64.zip"

func testArchive(t *testing.T, program string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	entry, err := writer.Create(archiveEntry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(program)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// downloadFixture serves one release and returns a client that trusts it.
func downloadFixture(t *testing.T, served, signed []byte, sumName string) (*Client, *Release) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	checksums := []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256(signed), sumName))
	files := map[string][]byte{
		"/" + archiveName:   served,
		"/" + checksumsName: checksums,
		"/" + signatureName: []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, checksums)) + "\n"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(files[request.URL.Path])
	}))
	t.Cleanup(server.Close)
	client := &Client{HTTP: server.Client(), GOOS: "windows", GOARCH: "amd64", Key: public}
	release := &Release{
		Version:   "0.5.0",
		archive:   Asset{Name: archiveName, URL: server.URL + "/" + archiveName, Size: int64(len(served))},
		checksums: Asset{Name: checksumsName, URL: server.URL + "/" + checksumsName},
		signature: Asset{Name: signatureName, URL: server.URL + "/" + signatureName},
	}
	return client, release
}

func TestDownloadAndInstall(t *testing.T) {
	archive := testArchive(t, "new program")
	client, release := downloadFixture(t, archive, archive, archiveName)
	directory := t.TempDir()
	executable := filepath.Join(directory, "FileGot.exe")
	if err := os.WriteFile(executable, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}

	var done, total int64
	staged, err := client.Download(context.Background(), release, directory, func(d, n int64) { done, total = d, n })
	if err != nil {
		t.Fatal(err)
	}
	if done != int64(len(archive)) || total != done {
		t.Fatalf("progress = %d of %d, want %d", done, total, len(archive))
	}
	if err := Install(executable, staged); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "new program" {
		t.Fatalf("installed program = %q, %v", got, err)
	}

	Cleanup(executable)
	assertOnly(t, directory, "FileGot.exe")
}

func TestDownloadRejectsUntrustedFiles(t *testing.T) {
	genuine := testArchive(t, "new program")
	tampered := testArchive(t, "malware")
	otherKey, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		served  []byte
		sumName string
		key     ed25519.PublicKey
	}{
		{name: "tampered archive", served: tampered, sumName: archiveName},
		{name: "truncated archive", served: genuine[:len(genuine)/2], sumName: archiveName},
		{name: "signed list of another version", served: genuine, sumName: "FileGot-0.3.0-windows-amd64.zip"},
		{name: "wrong signing key", served: genuine, sumName: archiveName, key: otherKey},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client, release := downloadFixture(t, test.served, genuine, test.sumName)
			if test.key != nil {
				client.Key = test.key
			}
			directory := t.TempDir()
			if _, err := client.Download(context.Background(), release, directory, nil); err == nil {
				t.Fatal("expected an error")
			}
			assertOnly(t, directory)
		})
	}
}

func TestCanInstall(t *testing.T) {
	client, release := downloadFixture(t, nil, nil, archiveName)
	if !client.CanInstall(release) {
		t.Fatal("signed Windows release should be installable")
	}
	linux := *client
	linux.GOOS = "linux"
	unkeyed := *client
	unkeyed.Key = nil
	unsigned := *release
	unsigned.signature = Asset{}
	if linux.CanInstall(release) || unkeyed.CanInstall(release) || client.CanInstall(&unsigned) {
		t.Fatal("only signed Windows releases should be installable")
	}
}

func TestInstallRestoresProgramOnFailure(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, "FileGot.exe")
	if err := os.WriteFile(executable, []byte("old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Install(executable, filepath.Join(directory, "missing")); err == nil {
		t.Fatal("expected an error")
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "old program" {
		t.Fatalf("program = %q, %v", got, err)
	}
	assertOnly(t, directory, "FileGot.exe")
}

func TestCleanupKeepsBackupsMadeByTheUser(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"FileGot.exe", "FileGot.exe.0.4.0.old", "FileGot.exe.123.filegot-old", "FileGot.exe.old"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("program"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	Cleanup(filepath.Join(directory, "FileGot.exe"))
	assertOnly(t, directory, "FileGot.exe", "FileGot.exe.0.4.0.old", "FileGot.exe.old")
}

func TestCleanupFollowsLinks(t *testing.T) {
	directory := t.TempDir()
	executable := filepath.Join(directory, "FileGot.exe")
	for _, path := range []string{executable, executable + ".123" + oldSuffix} {
		if err := os.WriteFile(path, []byte("program"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "filegot")
	if err := os.Symlink(executable, link); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	Cleanup(link)
	assertOnly(t, directory, "FileGot.exe")
}

func assertOnly(t *testing.T, directory string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		found = append(found, entry.Name())
	}
	if fmt.Sprint(found) != fmt.Sprint(names) {
		t.Fatalf("directory holds %v, want %v", found, names)
	}
}
