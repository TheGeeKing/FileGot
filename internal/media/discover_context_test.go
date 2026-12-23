package media

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverContextStopsWhenCancelled(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Dune.2021.mkv"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if files, err := DiscoverContext(ctx, []string{root}, DiscoverOptions{}); err != nil || len(files) != 1 {
		t.Fatalf("DiscoverContext() = %v, %v", files, err)
	}
	cancel()
	for _, path := range []string{root, filepath.Join(root, "Dune.2021.mkv")} {
		if _, err := DiscoverContext(ctx, []string{path}, DiscoverOptions{}); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled DiscoverContext(%s) = %v", path, err)
		}
	}
}

func TestDiscoverSkipsUnfinishedRemux(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"Dune.2021.mp4", "Dune.2021.mp4.filegot-tmp.mp4"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := Discover([]string{root}, DiscoverOptions{})
	if err != nil || len(files) != 1 || filepath.Base(files[0].Path) != "Dune.2021.mp4" {
		t.Fatalf("Discover() = %v, %v", files, err)
	}
}
