package update

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// archiveEntry is the program inside the Windows release zip.
	archiveEntry = "FileGot.exe"

	stagingPrefix = ".filegot-update-"
	// Specific to FileGot, so that Cleanup never removes a backup the user made.
	oldSuffix = ".filegot-old"

	maxChecksumsSize = 64 << 10
	maxProgramSize   = 512 << 20
	staleStagingAge  = 24 * time.Hour
)

// CanInstall reports whether release can be installed in place rather than
// downloaded by hand.
func (client *Client) CanInstall(release *Release) bool {
	return client.GOOS == "windows" && len(client.Key) == ed25519.PublicKeySize &&
		release.checksums.URL != "" && release.signature.URL != ""
}

// Download fetches and verifies release, and returns the path of the new
// program staged in directory. The caller installs or removes that file.
func (client *Client) Download(
	ctx context.Context,
	release *Release,
	directory string,
	progress func(done, total int64),
) (string, error) {
	if !client.CanInstall(release) {
		return "", fmt.Errorf("FileGot %s cannot be installed automatically", release.Version)
	}
	checksums, err := client.fetch(ctx, release.checksums.URL)
	if err != nil {
		return "", err
	}
	signature, err := client.fetch(ctx, release.signature.URL)
	if err != nil {
		return "", err
	}
	// The signed list names the version, so an older signed archive cannot be
	// passed off as this release.
	want, err := verifiedChecksum(client.Key, checksums, signature, release.archive.Name)
	if err != nil {
		return "", err
	}

	archive, err := os.CreateTemp(directory, stagingPrefix+"*.zip")
	if err != nil {
		return "", fmt.Errorf("stage update: %w", err)
	}
	defer os.Remove(archive.Name())
	defer archive.Close()

	body, err := client.get(ctx, release.archive.URL)
	if err != nil {
		return "", err
	}
	defer body.Close()

	hash := sha256.New()
	counter := &progressWriter{total: release.archive.Size, report: progress}
	size, err := io.Copy(io.MultiWriter(archive, hash, counter), io.LimitReader(body, maxProgramSize+1))
	if err != nil {
		return "", fmt.Errorf("download update: %w", err)
	}
	if size > maxProgramSize {
		return "", fmt.Errorf("download update: larger than %d bytes", maxProgramSize)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); !strings.EqualFold(got, want) {
		return "", fmt.Errorf("downloaded update does not match its signed checksum")
	}
	return extractProgram(archive, size, directory)
}

func (client *Client) fetch(ctx context.Context, url string) ([]byte, error) {
	body, err := client.get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, maxChecksumsSize))
}

func extractProgram(archive io.ReaderAt, size int64, directory string) (path string, err error) {
	reader, err := zip.NewReader(archive, size)
	if err != nil {
		return "", fmt.Errorf("open update archive: %w", err)
	}
	source, err := reader.Open(archiveEntry)
	if err != nil {
		return "", fmt.Errorf("open %s in update archive: %w", archiveEntry, err)
	}
	defer source.Close()

	staged, err := os.CreateTemp(directory, stagingPrefix+"*.new")
	if err != nil {
		return "", fmt.Errorf("stage update: %w", err)
	}
	defer func() {
		if closeErr := staged.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(staged.Name())
			path = ""
		}
	}()
	written, err := io.Copy(staged, io.LimitReader(source, maxProgramSize+1))
	if err != nil {
		return "", fmt.Errorf("extract update: %w", err)
	}
	if written > maxProgramSize {
		return "", fmt.Errorf("extract update: larger than %d bytes", maxProgramSize)
	}
	if err := staged.Chmod(0o755); err != nil {
		return "", err
	}
	return staged.Name(), staged.Sync()
}

// Install replaces executable with staged. Windows does not allow overwriting a
// running program but does allow renaming it, so the old one is moved aside and
// removed by Cleanup at a later start.
func Install(executable, staged string) error {
	// A name that is not taken: an earlier one may still be running.
	placeholder, err := os.CreateTemp(filepath.Dir(executable), filepath.Base(executable)+".*"+oldSuffix)
	if err != nil {
		return fmt.Errorf("install update: %w", err)
	}
	old := placeholder.Name()
	placeholder.Close()
	if err := os.Rename(executable, old); err != nil {
		os.Remove(old)
		return fmt.Errorf("move current program aside: %w", err)
	}
	if err := os.Rename(staged, executable); err != nil {
		if restoreErr := os.Rename(old, executable); restoreErr != nil {
			return fmt.Errorf("install update: %w; the previous program is at %s: %w", err, old, restoreErr)
		}
		return fmt.Errorf("install update: %w", err)
	}
	return nil
}

// Cleanup removes what earlier updates of executable left behind. It is best
// effort: a file still in use is left for the next start.
func Cleanup(executable string) {
	// Updates replace the program a link points to, so look next to that one.
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	directory := filepath.Dir(executable)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, filepath.Base(executable)+".") && strings.HasSuffix(name, oldSuffix) {
			_ = os.Remove(filepath.Join(directory, name))
			continue
		}
		if !strings.HasPrefix(name, stagingPrefix) {
			continue
		}
		// Recent staging files may belong to another instance still downloading.
		if info, err := entry.Info(); err == nil && time.Since(info.ModTime()) > staleStagingAge {
			_ = os.Remove(filepath.Join(directory, name))
		}
	}
}

type progressWriter struct {
	done, total int64
	report      func(done, total int64)
}

func (writer *progressWriter) Write(data []byte) (int, error) {
	writer.done += int64(len(data))
	if writer.report != nil {
		writer.report(writer.done, writer.total)
	}
	return len(data), nil
}
