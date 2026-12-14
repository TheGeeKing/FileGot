package matcher

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

func TestMultiEpisodeRenameCanBeUndone(t *testing.T) {
	directory := t.TempDir()
	source := filepath.Join(directory, "Show.S01E01-E03.mkv")
	if err := os.WriteFile(source, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := media.Discover([]string{source}, media.DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var loads atomic.Int32
	got := multiEpisodeServer(t, oneShow, &loads).Match(context.Background(), files, settings.Defaults())
	if got[0].Status != media.Ready {
		t.Fatalf("status = %s (%s)", got[0].Status, got[0].Message)
	}

	journal := filepath.Join(t.TempDir(), "journal.json")
	operations := []rename.Operation{{From: got[0].Path, To: Destination(got[0])}}
	if err := rename.NewManager(journal).Apply(operations); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Destination(got[0])); err != nil {
		t.Fatal(err)
	}
	// A new manager reads the journal back, as after a restart.
	if err := rename.NewManager(journal).Undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatal(err)
	}
}
