# FileGot

FileGot is a Windows-first movie and TV episode renamer written in Go. It
matches local video filenames against TMDB, previews every proposed change,
renames files without overwriting existing data, and keeps the last batch
available for undo.

## Requirements

- Go 1.26 or newer
- A 64-bit C compiler for Fyne. On Windows, use the MSYS2 UCRT64 toolchain.
- A TMDB API Read Access Token

## Develop

Ensure `C:\msys64\ucrt64\bin` appears before older MinGW installations in
`PATH`, then run from the app package directory so Fyne loads
`FyneApp.toml` (including the `fyneDo` migration):

```powershell
cd cmd\filegot
go run .
```

Open **Settings** and enter a TMDB Read Access Token. **Test Connection**
validates it and loads TMDB's supported metadata languages.

## Build

```powershell
.\build-windows.ps1
```

This runs `fyne package --release` for `./cmd/filegot` and writes `FileGot.exe`
at the repo root with name, version, and icon.

## Verify

```powershell
gofmt -w cmd internal
go vet ./...
go test ./...
go test -race ./...
.\build-windows.ps1
```

The first Fyne build compiles native graphics dependencies and can take
several minutes.

## Updates

Released builds check GitHub for a newer version once a day (this can be turned
off in **Settings → Behavior**) and from **Help → Check for Updates**. On
Windows FileGot can download, verify, and install it; elsewhere it opens the
release page. An update replaces `FileGot.exe` only, so keep the `tools` folder
from the Windows zip beside it: it holds the MediaInfo CLI that technical naming
uses. See [ADR 0004](docs/adr/0004-in-app-updates.md).

## Safety

FileGot validates the complete batch before renaming. It never overwrites an
unrelated file, stages changes through same-directory temporary names, rolls
back failures, and persists a journal for startup recovery and Undo Last.

This product uses the TMDB API but is not endorsed or certified by TMDB.
