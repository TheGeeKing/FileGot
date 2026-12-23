package media

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/TheGeeKing/FileGot/internal/metadata"
)

var videoExtensions = map[string]struct{}{
	".mkv": {}, ".mp4": {}, ".m4v": {}, ".avi": {}, ".mov": {}, ".wmv": {},
	".ts": {}, ".m2ts": {}, ".webm": {}, ".mpg": {}, ".mpeg": {},
}

type DiscoverOptions struct {
	Recursive    bool
	IgnoreHidden bool
	// Folders, if set, keeps the identities of the scanned folders.
	Folders *Folders
	// OnSkip, when set, is called once for each subfolder that cannot be fully
	// read. The files that could be listed in it are still returned.
	OnSkip func(folder string, err error)
}

// walkDir is replaced by tests to simulate unreadable folders.
var walkDir = filepath.WalkDir

// Discover returns the video files in paths. A path that cannot be read does not
// stop the others: the files found are returned together with the joined errors.
func Discover(paths []string, options DiscoverOptions) ([]File, error) {
	return DiscoverContext(context.Background(), paths, options)
}

// DiscoverContext is Discover, but fails once ctx is done.
func DiscoverContext(ctx context.Context, paths []string, options DiscoverOptions) ([]File, error) {
	folders := options.Folders
	if folders == nil {
		folders = NewFolders()
	}
	seen, skipped := folders.NewPathSet(), folders.NewPathSet()
	scanned := make(map[string]struct{})
	var files []File
	var failures []error

	addOnce := func(set *PathSet, absolute string) bool {
		folder := filepath.Dir(absolute)
		if _, done := scanned[folder]; !done {
			scanned[folder] = struct{}{}
			folders.scan(folder)
		}
		return set.Add(absolute)
	}

	add := func(path string) error {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		absolute = filepath.Clean(absolute)
		if !IsVideo(absolute) || metadata.IsTemporary(absolute) {
			return nil
		}
		if !addOnce(seen, absolute) {
			return nil
		}
		parsed := Parse(absolute)
		status := Unmatched
		message := ""
		if parsed.Problem != "" {
			status = Unsupported
			message = parsed.Problem
		}
		files = append(files, File{Path: absolute, Parsed: parsed, Status: status, Message: message})
		return nil
	}

	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		if err != nil {
			if target, linkErr := os.Readlink(path); linkErr == nil {
				err = fmt.Errorf("%s is a link to %s, which cannot be opened: %w", path, target, err)
			} else {
				err = fmt.Errorf("%s: %w", path, err)
			}
			failures = append(failures, err)
			continue
		}
		if !info.IsDir() {
			if err := add(path); err != nil {
				failures = append(failures, err)
			}
			continue
		}

		root := followedRoot(path)
		err = walkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				if current == root {
					return walkErr
				}
				absolute, err := filepath.Abs(current)
				if err != nil {
					return err
				}
				if addOnce(skipped, absolute) && options.OnSkip != nil {
					options.OnSkip(current, walkErr)
				}
				return nil
			}
			if current != root && entry.IsDir() && !options.Recursive {
				return filepath.SkipDir
			}
			if current != root && options.IgnoreHidden && isHidden(current, entry) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			return add(current)
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("scan %s: %w", path, err))
		}
	}

	return files, errors.Join(failures...)
}

// followedRoot returns path in the form that makes WalkDir follow it if it is a
// link or a junction: with a trailing separator. Links below it are not followed,
// so a scan cannot loop.
func followedRoot(path string) string {
	root := filepath.Clean(path)
	if !os.IsPathSeparator(root[len(root)-1]) {
		root += string(filepath.Separator)
	}
	return root
}

func IsVideo(path string) bool {
	_, ok := videoExtensions[strings.ToLower(filepath.Ext(path))]
	return ok
}
