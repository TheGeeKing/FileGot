// Command filegot-cli matches, renames and organizes media without a window.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/TheGeeKing/FileGot/internal/cli"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The first Ctrl+C cancels cleanly. A second one ends the program at once.
	context.AfterFunc(ctx, stop)

	preferences, err := settings.PreferencesPath()
	if err == nil {
		var history string
		if history, err = settings.HistoryPath(); err == nil {
			return cli.Run(ctx, os.Args[1:], cli.Environment{
				Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
				PreferencesPath: preferences, HistoryPath: history, NewClient: tmdb.New,
			})
		}
	}
	fmt.Fprintln(os.Stderr, "filegot-cli:", err)
	return 1
}
