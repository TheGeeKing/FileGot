# FileGot

FileGot is a Windows-first movie and TV episode renamer written in Go. It
matches local video filenames against TMDB, previews every proposed change,
renames files without overwriting existing data, and keeps a history of batches
whose files can be reverted.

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

## Naming presets

**Settings → Naming** can export the naming configuration to a JSON file and
import it on another machine. An import replaces the values shown in the window;
**Save** keeps them.

```json
{
  "schema_version": 1,
  "naming_mode": "Simple",
  "movie_pattern": "{title} ({year})",
  "episode_pattern": "{series} - S{season}E{episode} - {episode_title}",
  "movie_template": "{n}{\" ($y)\"}",
  "episode_template": "{n} - {s00e00}{\" - $t\"}",
  "prefer_original_title": false
}
```

All fields are required and no others are accepted. `naming_mode` is `Simple`
(uses the patterns) or `Advanced` (uses the templates); all four must be valid.
Patterns name files, not folders: `/` and `\` are only allowed inside `{…}`, and
a quoted string there cannot contain a `..` folder. A preset holds no
credentials or other settings.

## Settings profiles

**Settings → Profiles** keeps several named sets of settings, such as one per
library or computer. Your existing settings are the first profile, `Default`. A
new profile starts as a copy of the saved settings and becomes active. Use
**Switch** to change to another one.

- Every setting belongs to its profile except the TMDB token, which all profiles
  share. The rename history, interrupted-rename recovery, and update checks are
  shared too.
- Switching keeps your matches and imported episodes and renames them with the
  new profile's patterns. If the profile has another language, or differs in
  **Prefer original titles**, FileGot asks first and then matches the files
  again; choices made in **Review** and imported episodes are lost.
- If another FileGot window switches the profile, this one updates its names, or
  offers to match again, before it renames, organizes, or writes metadata.
- Switching is refused during an operation or while a dialog is open in the main
  window.
- The active profile cannot be deleted.

**Export** writes one profile to a JSON file, which never contains the TMDB
token. **Import** adds the profile without switching to it. It refuses a file
with another `schema_version`, or with missing, unknown, or invalid settings
(including the patterns of the naming mode that is not in use, and patterns with
folders), and changes nothing in that case.

Library folders are exported as they are. An import clears a folder path that
belongs to another operating system and reports one that does not exist here or
is on a network share, without contacting the server. If
the profile names a custom MediaInfo program, which FileGot would run, the import
shows its full path and uses it only if you accept. One that is missing, or at a
network address such as `\\server\share`, is never used; a mapped drive counts as
a drive of this computer.

Profiles are stored in `FileGot/profiles.json` in your user configuration
folder; the active one stays in the application preferences.

## Libraries

**Organize** moves matched files into the folders set in **Settings → Library**,
after showing every destination. A blank folder leaves that media type where it
is. **Rename** never moves a file out of its folder.

```text
Movies/Movie Title (Year)/Movie Title (Year).ext
TV/Series Title (Year)/Season 01/Series Title - S01E02 - Episode Title.ext
TV/Series Title (Year)/Season 00/Series Title - S00E01 - Special Title.ext
```

## Specials

TV specials are TMDB's season 0. They are matched, imported, paired, named with
the episode pattern, and reverted like any other episode. **Organize**
puts them in `Season 00`, or in `Season 0` or `Specials` if you choose so in
**Settings → Library**. FileGot recognizes:

- `S00E01` and `0x01`
- a numbered label set apart from the show title, such as
  `Show - Special 1 - Title`, `Show Special 01`, or `Show.Specials.E03`
- `E03`, `03`, or `Special 1` in a `Specials`, `Show - Specials`, `Season 0`, or
  `S00` folder

A special without a number, such as `Specials/Title.mkv` or
`Show - Special - Title.mkv`, goes to **Review**, where you enter its episode
number or choose a movie instead. Import Show can also pair it by its exact title. Elsewhere, `Special` is
read as part of the title, as in `Special Victims Unit` or `Today's Special 2`. A file that holds both
specials and regular episodes is not supported.

## Safety

FileGot validates the complete batch before renaming. It never overwrites an
unrelated file, stages changes through same-directory temporary names, rolls
back failures, and persists a journal for startup recovery.

**History** lists completed batches, newest first, across restarts. Open
one to revert all of its files or only some of them. A revert needs
confirmation and follows the same all-or-nothing rules as a rename.

Organize has the same guarantees, and **History** can revert its files too. It
only moves files within one filesystem. A revert removes the folders it empties
only if FileGot created them.

**Settings → Behavior** can also date renamed and organized files from the
episode air date or movie release date (off by default): the modification date
and, optionally on Windows, the creation date, set to noon local time. Files
without a full date are skipped and counted in the status bar, a date that cannot
be set is reported without reverting the rename, and a revert from **History**
restores the previous dates. **Write Metadata** on its own does not set dates,
and running it afterwards changes the modification date again.

This product uses the TMDB API but is not endorsed or certified by TMDB.
