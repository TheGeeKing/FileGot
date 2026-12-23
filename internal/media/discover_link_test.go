package media

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// linkMakers creates a link to a folder in each way the platform has.
var linkMakers = map[string]func(t *testing.T, target, link string){
	"symbolic link": func(t *testing.T, target, link string) {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symbolic links are not available: %v", err)
		}
	},
}

func forEachLinkKind(t *testing.T, test func(t *testing.T, link func(target, link string))) {
	for name, makeLink := range linkMakers {
		t.Run(name, func(t *testing.T) {
			test(t, func(target, link string) {
				t.Helper()
				makeLink(t, target, link)
				// Only the link: its target must never be removed through it.
				t.Cleanup(func() { _ = os.Remove(link) })
			})
		})
	}
}

func writeVideo(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func discoverPaths(t *testing.T, options DiscoverOptions, paths ...string) []string {
	t.Helper()
	files, err := Discover(paths, options)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, file := range files {
		found = append(found, file.Path)
	}
	return found
}

func TestDiscoverFollowsAnAddedLink(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		writeVideo(t, filepath.Join(target, "Movie.2024.mkv"))
		writeVideo(t, filepath.Join(target, "Season 01", "Show.S01E01.mkv"))
		makeLink(target, link)

		movie := filepath.Join(link, "Movie.2024.mkv")
		episode := filepath.Join(link, "Season 01", "Show.S01E01.mkv")
		if got := discoverPaths(t, DiscoverOptions{Recursive: true}, link); !slices.Equal(got, []string{movie, episode}) {
			t.Errorf("recursive Discover() = %q, want the files under the link", got)
		}
		if got := discoverPaths(t, DiscoverOptions{}, link); !slices.Equal(got, []string{movie}) {
			t.Errorf("non-recursive Discover() = %q, want only %q", got, movie)
		}
	})
}

func TestDiscoverDoesNotFollowLinksInsideAFolder(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		writeVideo(t, filepath.Join(target, "Movie.2024.mkv"))
		writeVideo(t, filepath.Join(root, "elsewhere", "Other.2023.mkv"))
		makeLink(target, link)
		makeLink(target, filepath.Join(target, "loop"))
		makeLink(filepath.Join(root, "elsewhere"), filepath.Join(target, "other"))

		for _, folder := range []string{target, link} {
			want := []string{filepath.Join(folder, "Movie.2024.mkv")}
			if got := discoverPaths(t, DiscoverOptions{Recursive: true}, folder); !slices.Equal(got, want) {
				t.Errorf("Discover(%s) = %q, want %q", folder, got, want)
			}
		}
	})
}

func TestDiscoverReportsABrokenLink(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatal(err)
		}
		makeLink(target, link)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}

		_, err := Discover([]string{link}, DiscoverOptions{})
		if err == nil {
			t.Fatal("Discover() reported no error for a broken link")
		}
		if want := link + " is a link to " + target; !strings.Contains(err.Error(), want) {
			t.Errorf("Discover() error = %q, want it to say %q", err, want)
		}
	})
}

func TestDiscoverAddsAFolderAndItsLinkOnce(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		writeVideo(t, filepath.Join(target, "Movie.2024.mkv"))
		writeVideo(t, filepath.Join(target, "Season 01", "Show.S01E01.mkv"))
		makeLink(target, link)

		for _, order := range [][]string{{target, link}, {link, target}} {
			want := []string{
				filepath.Join(order[0], "Movie.2024.mkv"),
				filepath.Join(order[0], "Season 01", "Show.S01E01.mkv"),
			}
			if got := discoverPaths(t, DiscoverOptions{Recursive: true}, order...); !slices.Equal(got, want) {
				t.Errorf("Discover(%q) = %q, want %q", order, got, want)
			}
		}
	})
}

func TestDiscoverKeepsReadableItemsWhenALinkIsBroken(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		movie := writeVideo(t, filepath.Join(root, "movies", "Movie.2024.mkv"))
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatal(err)
		}
		makeLink(target, link)
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}

		files, err := Discover([]string{link, filepath.Dir(movie)}, DiscoverOptions{})
		if err == nil || !strings.Contains(err.Error(), "is a link to "+target) {
			t.Errorf("err = %v, want the broken link", err)
		}
		if len(files) != 1 || files[0].Path != movie {
			t.Errorf("files = %#v, want only %s", files, movie)
		}
	})
}

func TestDiscoverSkipsAnUnreadableSubfolderOfALinkOnce(t *testing.T) {
	forEachLinkKind(t, func(t *testing.T, makeLink func(target, link string)) {
		root := t.TempDir()
		target, link := filepath.Join(root, "target"), filepath.Join(root, "link")
		writeVideo(t, filepath.Join(target, "Movie.2024.mkv"))
		writeVideo(t, filepath.Join(target, "b", "Hidden.2024.mkv"))
		makeLink(target, link)
		failReading(t, filepath.Join(target, "b"), filepath.Join(link, "b"))

		var skipped []string
		files, err := Discover([]string{link, target}, DiscoverOptions{
			Recursive: true,
			OnSkip:    func(folder string, _ error) { skipped = append(skipped, folder) },
		})
		if err != nil || len(files) != 1 {
			t.Errorf("found %d files, err = %v, want 1 file", len(files), err)
		}
		if want := []string{filepath.Join(link, "b")}; !slices.Equal(skipped, want) {
			t.Errorf("skipped %q, want %q", skipped, want)
		}
	})
}
