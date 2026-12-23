// Command filegot-cli matches, renames and organizes media without a window.
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/TheGeeKing/FileGot/internal/cli"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

func main() {
	os.Exit(run())
}

func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The first Ctrl+C cancels cleanly. A second one ends the program at once.
	context.AfterFunc(ctx, stop)

	preferences, preferencesErr := settings.PreferencesPath()
	history, historyErr := settings.HistoryPath()
	return cli.Run(ctx, os.Args[1:], cli.Environment{
		Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		PreferencesPath: preferences, HistoryPath: history,
		SetupErr:  errors.Join(preferencesErr, historyErr),
		NewClient: tmdb.New, NewTVmaze: tvmaze.New,
	})
}
