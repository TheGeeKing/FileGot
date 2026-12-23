package main

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TheGeeKing/FileGot/internal/rename"
	"github.com/TheGeeKing/FileGot/internal/settings"
)

func TestCommandLineDoesNotDependOnFyne(t *testing.T) {
	output, err := exec.Command("go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if strings.Contains(string(output), "fyne.io/") {
		t.Fatal("the command line imports Fyne")
	}
}

// buildWithoutCgo builds the program and moves the home folder of this test and
// of the programs it starts to an empty one.
func buildWithoutCgo(t *testing.T) (executable string) {
	t.Helper()
	executable = filepath.Join(t.TempDir(), "filegot-cli.exe")
	build := exec.Command("go", "build", "-o", executable, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return executable
}

func TestProgramSharesTheHistoryOfTheWindow(t *testing.T) {
	executable := buildWithoutCgo(t)
	historyPath, err := settings.HistoryPath()
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	from, to := filepath.Join(directory, "old.mkv"), filepath.Join(directory, "new.mkv")
	if err := os.WriteFile(from, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rename.NewManager(historyPath).Apply([]rename.Operation{{From: from, To: to}}); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(executable, "undo", "--apply").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if _, err := os.Stat(from); err != nil {
		t.Fatal(err)
	}
}

func TestProgramStopsOnInterrupt(t *testing.T) {
	executable := buildWithoutCgo(t)
	media := filepath.Join(t.TempDir(), "Dune.2021.mkv")
	if err := os.WriteFile(media, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A proxy that never answers holds the TMDB request without any network.
	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	connected := make(chan net.Conn, 1)
	go func() {
		if connection, err := proxy.Accept(); err == nil {
			connected <- connection
		}
	}()

	command := exec.Command(executable, "rename", "--apply", media)
	command.Env = append(os.Environ(),
		"FILEGOT_TMDB_TOKEN=token", "HTTPS_PROXY=http://"+proxy.Addr().String(), "NO_PROXY=")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	prepareInterrupt(command)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- command.Wait() }()
	// Whatever happens, do not leave it running.
	timeout := time.AfterFunc(20*time.Second, func() { _ = command.Process.Kill() })
	defer timeout.Stop()
	select {
	case connection := <-connected:
		defer connection.Close()
	case err := <-exited:
		t.Fatalf("it ended before a TMDB request: %v: %s", err, &stderr)
	}
	if err := interrupt(command); err != nil {
		_ = command.Process.Kill()
		<-exited
		t.Skipf("cannot send an interrupt here: %v", err)
	}
	err = <-exited
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 130 || !strings.Contains(stderr.String(), "cancelled") {
		t.Fatalf("exit = %v, stderr = %s", err, &stderr)
	}
	if _, err := os.Stat(media); err != nil {
		t.Fatal(err)
	}
}
