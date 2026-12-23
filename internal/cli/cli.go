// Package cli is the command line of FileGot. It matches, renames, organizes and
// reverts files as the window does, without anything interactive.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
	"github.com/TheGeeKing/FileGot/internal/tvmaze"
)

const tokenVariable = "FILEGOT_TMDB_TOKEN"

// Exit codes. Interrupted follows the shell convention for Ctrl+C.
const (
	exitSuccess     = 0
	exitFailure     = 1
	exitUsage       = 2
	exitInterrupted = 130
)

const usage = `Usage:
  filegot-cli rename   [--apply] [--json] paths...
  filegot-cli organize [--apply] [--json] paths...
  filegot-cli undo     [--apply] [--json]
  filegot-cli recover  [--apply] [--json]

rename    names the video files in the given files and folders after their match
organize  moves them into the library folders chosen in the settings
undo      puts the files of the most recent batch back
recover   puts the files of an interrupted operation back

Without --apply, a command only shows what it would do. If any file cannot be
handled, none is. The settings are those of the FileGot window;
` + tokenVariable + ` replaces the saved TMDB token for one run.

  --apply  change the files
  --json   write one JSON document to standard output

Exit codes: 0 success, 1 failure, 2 wrong usage, 130 interrupted.
`

// Environment is what the command line uses of its process.
type Environment struct {
	Stdout, Stderr  io.Writer
	Getenv          func(string) string
	PreferencesPath string
	HistoryPath     string
	// SetupErr is why those paths are not known.
	SetupErr  error
	NewClient func(token string) *tmdb.Client
	NewTVmaze func() *tvmaze.Client
}

type session struct {
	env     Environment
	apply   bool
	json    bool
	renamer *rename.Manager
	store   *settings.Store
	// storeErr is why there is no store. Commands without a match do not need it.
	storeErr error
	// outputErr is a failure to write the output.
	outputErr error
	// secrets are the tokens that no output may contain.
	secrets []string
}

// Run executes one command and returns the exit code of the process.
func Run(ctx context.Context, args []string, env Environment) int {
	session := &session{env: env}
	code := session.run(ctx, args)
	if session.outputErr != nil {
		// A script must not take a result it did not get for a success.
		session.note("the output could not be written: " + session.outputErr.Error())
		return max(code, exitFailure)
	}
	return code
}

func (session *session) run(ctx context.Context, args []string) int {
	env := session.env
	session.renamer = rename.NewManager(env.HistoryPath).WithContext(ctx)
	session.store, session.storeErr = settings.OpenFile(env.PreferencesPath)
	session.addSecret(env.Getenv(tokenVariable))
	if session.storeErr == nil {
		session.addSecret(session.store.Load().TMDBToken)
	}

	if len(args) == 0 {
		return session.usageError("", nil, "a command is required")
	}
	command, args := args[0], args[1:]
	switch command {
	case "rename", "organize", "undo", "recover":
	case "help", "-h", "-help", "--help":
		session.print(env.Stdout, usage)
		return exitSuccess
	default:
		return session.usageError(command, args, "unknown command "+command)
	}
	paths, err := session.parse(command, args)
	takesPaths := command == "rename" || command == "organize"
	switch {
	case errors.Is(err, flag.ErrHelp):
		session.print(env.Stdout, usage)
		return exitSuccess
	case err != nil:
		return session.usageError(command, args, err.Error())
	case takesPaths && len(paths) == 0:
		return session.usageError(command, args, command+" needs at least one file or folder")
	case !takesPaths && len(paths) > 0:
		return session.usageError(command, args, command+" takes no paths")
	}

	result := &report{Command: command, Files: []row{}}
	switch {
	case env.SetupErr != nil:
		err = env.SetupErr
	case command == "undo":
		err = session.undo(result)
	case command == "recover":
		err = session.recover(result)
	default:
		err = session.process(ctx, paths, result)
	}
	session.write(result, err)
	switch {
	case err == nil:
		return exitSuccess
	case errors.Is(err, context.Canceled):
		return exitInterrupted
	default:
		return exitFailure
	}
}

func (session *session) addSecret(token string) {
	if token = strings.TrimSpace(token); token != "" {
		session.secrets = append(session.secrets, token)
	}
}

// parse reads the flags, which may also follow the paths. After -- everything is
// a path.
func (session *session) parse(command string, args []string) (paths []string, err error) {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&session.apply, "apply", false, "")
	flags.BoolVar(&session.json, "json", false, "")
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		rest := flags.Args()
		if read := len(args) - len(rest); read > 0 && args[read-1] == "--" {
			return append(paths, rest...), nil
		}
		if len(rest) == 0 {
			break
		}
		paths, args = append(paths, rest[0]), rest[1:]
	}
	return paths, nil
}

// usageError explains the usage. The arguments may not have been read up to a
// --json, so it is looked for here.
func (session *session) usageError(command string, args []string, message string) int {
	session.print(session.env.Stderr, fmt.Sprintf("filegot-cli: %s\n\n%s", message, usage))
	for _, argument := range args {
		if argument == "--" {
			break
		}
		if name, value, _ := strings.Cut(strings.TrimPrefix(argument, "-"), "="); strings.HasPrefix(argument, "-") &&
			strings.TrimPrefix(name, "-") == "json" && value != "false" {
			session.writeJSON(report{Command: session.redact(command), Files: []row{}, Error: message})
			break
		}
	}
	return exitUsage
}
