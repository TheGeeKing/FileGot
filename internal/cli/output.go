package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
)

// report is what a command writes with --json.
type report struct {
	Command string `json:"command"`
	// Applied says whether files were changed. They can be although there is an
	// error, such as metadata that could not be written after a rename.
	Applied bool `json:"applied"`
	// Batch is the batch that undo reverts.
	Batch *batch `json:"batch,omitempty"`
	Files []row  `json:"files"`
	Error string `json:"error,omitempty"`
}

type batch struct {
	ID          string    `json:"id"`
	CompletedAt time.Time `json:"completed_at"`
}

// row is one file. Besides the statuses below it has that of a file which could
// not be matched, such as review or unmatched, with the reason as its message.
type row struct {
	From    string `json:"from"`
	To      string `json:"to,omitempty"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

const (
	statusReady     = "ready"
	statusDone      = "done"
	statusUnchanged = "unchanged"
	// statusMetadata is a file that has its name but lacks metadata or its date.
	statusMetadata = "metadata"
	// statusBlocked is a file that cannot be put back, and statusMissing one that
	// is gone, which recover passes over.
	statusBlocked = "blocked"
	statusMissing = "missing"
)

// finish marks the planned files as done.
func (result *report) finish() {
	result.Applied = true
	for index := range result.Files {
		if result.Files[index].Status == statusReady {
			result.Files[index].Status = statusDone
		}
	}
}

func (result *report) count(status string) int {
	count := 0
	for _, file := range result.Files {
		if file.Status == status {
			count++
		}
	}
	return count
}

// write puts the result on standard output and the error on standard error.
func (session *session) write(result *report, err error) {
	if err != nil {
		result.Error = err.Error()
		session.note(result.Error)
	}
	if session.json {
		session.writeJSON(*result)
		return
	}
	var text strings.Builder
	if result.Batch != nil {
		fmt.Fprintf(&text, "Batch of %s\n", result.Batch.CompletedAt.Local().Format(time.DateTime))
	}
	for _, file := range result.Files {
		fmt.Fprintf(&text, "%-11s %s\n", file.Status, oneLine(file.From))
		if file.To != "" {
			fmt.Fprintf(&text, "         -> %s\n", oneLine(file.To))
		}
		if file.Message != "" {
			fmt.Fprintf(&text, "            %s\n", oneLine(file.Message))
		}
	}
	if err == nil {
		switch planned := result.count(statusReady) + result.count(statusMetadata); {
		case result.Applied:
			fmt.Fprintf(&text, "%s: changed %d file(s).\n", result.Command, result.count(statusDone))
		case planned > 0:
			fmt.Fprintf(&text, "%s: %d file(s) would change. Nothing was done; add --apply to do it.\n",
				result.Command, planned)
		default:
			fmt.Fprintf(&text, "%s: nothing to do.\n", result.Command)
		}
	}
	session.print(session.env.Stdout, text.String())
}

// note writes a diagnostic to standard error.
func (session *session) note(message string) {
	session.print(session.env.Stderr, "filegot-cli: "+message+"\n")
}

func (session *session) writeJSON(result report) {
	result.Error = session.redact(result.Error)
	files := make([]row, len(result.Files))
	for index, file := range result.Files {
		files[index] = row{
			From: session.redact(file.From), To: session.redact(file.To),
			Status: file.Status, Message: session.redact(file.Message),
		}
	}
	result.Files = files
	encoder := json.NewEncoder(session.env.Stdout)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(result); err != nil {
		session.outputErr = err
	}
}

// print writes text for people. Names and messages from elsewhere cannot send
// commands to the terminal with it.
func (session *session) print(output io.Writer, text string) {
	text = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) && character != '\n' {
			return unicode.ReplacementChar
		}
		return character
	}, session.redact(text))
	if _, err := io.WriteString(output, text); err != nil {
		session.outputErr = err
	}
}

func oneLine(text string) string {
	return strings.ReplaceAll(text, "\n", " ")
}

func (session *session) redact(text string) string {
	for _, secret := range session.secrets {
		text = strings.ReplaceAll(text, secret, "[token]")
	}
	return text
}
