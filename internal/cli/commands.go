package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/TheGeeKing/FileGot/internal/matcher"
	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/metadata"
	"github.com/TheGeeKing/FileGot/internal/plan"
	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

// process renames or organizes the files at paths.
func (session *session) process(ctx context.Context, paths []string, result *report) error {
	organize := result.Command == "organize"
	options, err := session.options(organize)
	if err != nil {
		return err
	}
	if err := session.checkHistory(); err != nil {
		return err
	}
	files, err := media.DiscoverContext(ctx, paths, media.DiscoverOptions{
		Recursive: options.ScanSubfolders, IgnoreHidden: options.IgnoreHidden,
	})
	if err != nil {
		return cancelledOr(ctx, err)
	}
	if len(files) == 0 {
		session.note("no video files found")
		return nil
	}
	files = matcher.New(session.env.NewClient(options.TMDBToken)).Match(ctx, files, options)
	if err := cancelledOr(ctx, nil); err != nil {
		return err
	}

	operations := plan.Rename(files)
	if organize {
		for index := range files {
			if files[index].Status == media.Ready && options.LibraryRoot(files[index].Candidate.Kind) == "" {
				files[index].Status = media.Unsupported
				files[index].Message = fmt.Sprintf(
					"no library folder is set for the media type %q", files[index].Candidate.Kind)
			}
		}
		if operations, _, err = plan.Organize(files, options); err != nil {
			return err
		}
	}
	unresolved := 0
	for _, file := range files {
		line := row{From: file.Path, Status: statusUnchanged}
		index := slices.IndexFunc(operations, func(operation rename.Operation) bool {
			return operation.From == file.Path
		})
		switch {
		case file.Status != media.Ready:
			line.Status, line.Message = string(file.Status), file.Message
			unresolved++
		case index >= 0:
			line.Status, line.To = statusReady, operations[index].To
		}
		result.Files = append(result.Files, line)
	}
	if unresolved > 0 {
		return fmt.Errorf("%d of %d file(s) cannot be handled, so none is changed", unresolved, len(files))
	}
	if len(operations) == 0 {
		return nil
	}
	if err := session.renamer.Check(operations); err != nil {
		return session.explain(err)
	}
	if !session.apply {
		return nil
	}
	return session.carryOut(ctx, operations, files, options, result)
}

// carryOut renames the files, then writes their metadata and sets their dates as
// the settings ask. Those two can fail without undoing the rename.
func (session *session) carryOut(
	ctx context.Context, operations []rename.Operation, files []media.File, options settings.Settings, result *report,
) error {
	pending := plan.PendingMetadata(operations, files, options)
	undated := plan.AddDates(operations, files, options)
	if err := session.renamer.Apply(operations); err != nil {
		return session.explain(err)
	}
	result.finish()
	if undated > 0 {
		session.note(fmt.Sprintf("%d file(s) without a usable date keep theirs", undated))
	}

	failures, writeErrors := plan.WriteMetadata(ctx, metadata.NewWriter().WriteInPlace, operations, pending)
	for index := range result.Files {
		if failure := failures[result.Files[index].From]; failure != nil {
			result.Files[index].Message = "metadata was not written: " + failure.Error()
		}
	}
	// Last, because writing metadata changes the modification time.
	if options.SetFileDates {
		if _, err := session.renamer.ApplyDates(); err != nil {
			writeErrors = append(writeErrors, err)
		}
	}
	if err := errors.Join(writeErrors...); err != nil {
		return fmt.Errorf("the files were changed, but not all of their metadata and dates: %w", err)
	}
	return nil
}

// options are the settings of the window, with the token from the environment if
// there is one.
func (session *session) options(organize bool) (settings.Settings, error) {
	if session.storeErr != nil {
		return settings.Settings{}, session.storeErr
	}
	options := session.store.Load()
	if token := strings.TrimSpace(session.env.Getenv(tokenVariable)); token != "" {
		options.TMDBToken = token
	}
	if strings.TrimSpace(options.TMDBToken) == "" {
		return options, errors.New("no TMDB token: enter one in the FileGot settings or set " + tokenVariable)
	}
	if err := session.store.Validate(options); err != nil {
		return options, fmt.Errorf("settings: %w", err)
	}
	if organize && options.LibraryRoot(media.Movie) == "" && options.LibraryRoot(media.Episode) == "" {
		return options, errors.New("no library folder is set in the FileGot settings")
	}
	return options, nil
}

// undo reverts what is left of the most recent batch. An older one is never
// touched, so that running undo again changes nothing.
func (session *session) undo(result *report) error {
	if err := session.checkHistory(); err != nil {
		return err
	}
	batches, err := session.renamer.History()
	if err != nil || len(batches) == 0 {
		return err
	}
	latest, err := session.renamer.Inspect(batches[0].ID)
	if err != nil {
		return err
	}
	var files []int
	blocked := 0
	for index, file := range latest.Files {
		if file.RevertedAt != nil {
			continue
		}
		files = append(files, index)
		line := row{From: file.To, To: file.From, Status: statusReady}
		if !file.Eligible() {
			line.Status, line.Message = statusBlocked, file.Problem
			blocked++
		}
		result.Files = append(result.Files, line)
	}
	if len(files) == 0 {
		return nil
	}
	result.Batch = &batch{ID: latest.ID, CompletedAt: latest.CompletedAt}
	if blocked > 0 {
		return fmt.Errorf("%d of %d file(s) cannot be reverted, so none is", blocked, len(files))
	}
	if !session.apply {
		return nil
	}
	err = session.renamer.Revert(latest.ID, files)
	if errors.Is(err, rename.ErrDatesNotRestored) {
		result.finish()
		return err
	}
	if err != nil {
		return session.explain(err)
	}
	result.finish()
	return nil
}

// recover puts the files of an interrupted operation back. Unlike the others it
// does what it can: a file that is stuck must not keep the rest away.
func (session *session) recover(result *report) error {
	files, pending, err := session.renamer.Interrupted()
	if err != nil || !pending {
		return err
	}
	for _, file := range files {
		result.Files = append(result.Files, interruptedRow(file))
	}
	if !session.apply {
		if result.count(statusReady) == 0 && result.count(statusBlocked) == 0 {
			session.note("no file has to move, but the interrupted operation is still recorded; --apply clears it")
		}
		return blockedRecovery(result)
	}
	err = session.renamer.Recover()
	after, pending, afterErr := session.renamer.Interrupted()
	if err != nil && afterErr != nil {
		return err
	}
	if !pending {
		// Everything that exists is back.
		if result.count(statusReady) > 0 {
			result.finish()
		}
		if err != nil {
			return fmt.Errorf("the files are back, but not all of their dates: %w", err)
		}
		return nil
	}
	for index, file := range after {
		if index >= len(files) {
			break
		}
		if file.Current != files[index].Current {
			result.Applied = true
		}
		if result.Files[index].Status == statusReady && file.Current == file.Original {
			result.Files[index].Status = statusDone
			continue
		}
		result.Files[index] = interruptedRow(file)
	}
	return err
}

func interruptedRow(file rename.InterruptedFile) row {
	switch {
	case file.Problem != "":
		line := row{From: file.Current, To: file.Original, Status: statusBlocked, Message: file.Problem}
		if file.Current == "" {
			line.From, line.To = file.Original, ""
		}
		return line
	case file.Current == "":
		return row{From: file.Original, Status: statusMissing, Message: "the file no longer exists"}
	case file.Current == file.Original:
		return row{From: file.Original, Status: statusUnchanged}
	default:
		return row{From: file.Current, To: file.Original, Status: statusReady}
	}
}

func blockedRecovery(result *report) error {
	if blocked := result.count(statusBlocked); blocked > 0 {
		return fmt.Errorf("%d of %d file(s) cannot be put back now", blocked, len(result.Files))
	}
	return nil
}

// checkHistory fails early if nothing can be renamed or reverted now.
func (session *session) checkHistory() error {
	_, pending, err := session.renamer.Interrupted()
	if err == nil && pending {
		err = rename.ErrPendingRecovery
	}
	return session.explain(err)
}

// explain adds to a failure what it left behind.
func (session *session) explain(err error) error {
	if err == nil {
		return nil
	}
	if _, pending, _ := session.renamer.Interrupted(); pending {
		return fmt.Errorf("%w\nrun filegot-cli recover to see what it would put back", err)
	}
	if errors.Is(err, context.Canceled) {
		return errCancelled
	}
	return err
}

var errCancelled = fmt.Errorf("cancelled; no file was changed (%w)", context.Canceled)

// cancelledOr replaces the errors that a cancellation causes.
func cancelledOr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errCancelled
	}
	return err
}
