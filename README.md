# FileGot

FileGot is a Windows-first movie and TV episode renamer written in Go. It
matches local video filenames against TMDB or TVmaze, previews every proposed change,
renames files without overwriting existing data, and keeps a history of batches
whose files can be reverted.

## Requirements

- Go 1.26 or newer
- A 64-bit C compiler for Fyne. On Windows, use the MSYS2 UCRT64 toolchain.
- A TMDB API Read Access Token, for movies and for series matched with TMDB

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

## TV providers

**Settings → Providers** selects where series and episodes come from: TMDB (the
default) or [TVmaze](https://www.tvmaze.com), which needs no account or token.
Matching and **Import Show** both use it, and **Review** can switch it for one
search. Movies always use TMDB.

- FileGot never falls back to the other provider or merges their results. A match
  and a choice made in Review keep their own provider.
- A marker such as `{tmdb-1396}`, `{tvdb-81189}`, `{imdb-tt0903747}` or
  `{tvmaze-169}` in a path identifies the show. With TVmaze selected, IMDb and
  TheTVDB IDs are looked up there, and a TMDB ID through the IMDb and TheTVDB IDs
  that TMDB lists, which needs the token. With TMDB selected, a TVmaze ID is
  linked the same way. The match always belongs to the selected provider.
- If such a link leads nowhere or its lookup fails, the show is searched by title
  under the usual rules.
- `{provider}` (`tmdb` or `tvmaze`) and `{provider_id}` work in both naming modes
  for every match. `{tmdb_id}` and `{tmdbid}` give an error for a TVmaze match.
  In an optional part such as `{" [tmdb-$tmdbid]"}`, the whole part is left out
  instead, without a message.
- TVmaze has no translations and does not number specials.
- For now, embedded metadata of a TVmaze match has no actors, directors, writers,
  content rating, original title or TMDB ID. Writing it removes old values of
  those fields from the file, if they are enabled in the settings, since they
  describe another match. TVmaze does list cast and crew, but loading them would
  take more requests from its rate limit.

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
  share. The rename history and interrupted-rename recovery are shared too.
- Switching keeps your matches and imported episodes and renames them with the
  new profile's patterns. If the profile has another TV provider or language, or
  differs in **Prefer original titles**, FileGot asks first and then matches the
  files again; choices made in **Review** and imported episodes are lost. It does
  not switch if the files cannot be matched again, such as without a TMDB token.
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

### Media center layouts

In **Advanced** naming mode, `{plex}`, `{kodi}`, `{emby}` and `{jellyfin}` name
files the way these media servers expect. Add `.id` (`{plex.id}`) to include the
provider ID. The servers are naming targets only: FileGot is not affiliated with
them and does not contact them.

Movies, below the movie library:

| Template | Organize destination |
| --- | --- |
| `{plex}` `{kodi}` `{emby}` `{jellyfin}` | `Dune (2021)/Dune (2021).ext` |
| `{plex.id}` | `Dune (2021) {tmdb-438631}/Dune (2021) {tmdb-438631}.ext` |
| `{kodi.id}` | `Dune (2021) {tmdb=438631}/Dune (2021) {tmdb=438631}.ext` |
| `{emby.id}` | `Dune (2021) [tmdbid=438631]/Dune (2021) [tmdbid=438631].ext` |
| `{jellyfin.id}` | `Dune (2021) [tmdbid-438631]/Dune (2021) [tmdbid-438631].ext` |

TV, below the TV library:

| Template | Organize destination |
| --- | --- |
| `{plex}` | `Series (2020)/Season 01/Series (2020) - s01e02 - Episode Title.ext` |
| `{kodi}` | `Series (2020)/Season 01/Series (2020) S01E02.ext` |
| `{emby}` | `Series (2020)/Season 1/Series - S01E02 - Episode Title.ext` |
| `{jellyfin}` | `Series (2020)/Season 01/Series (2020) S01E02 Episode Title.ext` |

With `.id`, only the series folder changes:

| Template | Series folder |
| --- | --- |
| `{plex.id}` | `Series (2020) {tmdb-123}` |
| `{kodi.id}` | `Series (2020) {tmdb=123}` |
| `{emby.id}` | `Series (2020) [tmdbid=123]` |
| `{jellyfin.id}` | `Series (2020) [tmdbid-123]` |

- **Rename** only uses the filename and never creates folders. For TV, the ID is
  only on the series folder, so Rename never writes it: use Organize.
- The configured library folder takes the place of FileBot's `Movies` or
  `TV Shows` root folder.
- An unknown year or episode title is left out. A missing season number, episode
  number or ID is an error. Specials go in `Season 00`, or `Season 0`
  with `{emby}`, whatever the specials folder in **Settings → Library** is.
- A file with episodes 1 to 3 is numbered `S01E01-E03`. Kodi reads such ranges
  from version 22 on.
- For a TVmaze match, `.id` writes the TVmaze ID, as in `{tvmaze-169}`. FileGot
  reads it back, but the servers' guides only list IDs of other providers: select
  TMDB for an ID that the server can use.
- Kodi reads IDs from version 21 on, if its scraper supports them.
- Text, bindings and methods around a helper only change the filename:
  `{plex}{" - $vf"}` gives `Dune (2021)/Dune (2021) - 1080p.ext`. The helper
  chooses the folders even in an unused branch of a condition, so a template can
  only use one.

The layouts follow each server's own naming guides:
Plex ([movies](https://support.plex.tv/articles/naming-and-organizing-your-movie-media-files/),
[TV](https://support.plex.tv/articles/naming-and-organizing-your-tv-show-files/)),
Kodi ([movies](https://kodi.wiki/view/Naming_video_files/Movies),
[TV](https://kodi.wiki/view/Naming_video_files/Episodes)),
Emby ([movies](https://emby.media/support/articles/Movie-Naming.html),
[TV](https://emby.media/support/articles/TV-Naming.html)) and
Jellyfin ([movies](https://jellyfin.org/docs/general/server/media/movies/),
[TV](https://jellyfin.org/docs/general/server/media/shows/)).

## Specials

TV specials are TMDB's season 0; TVmaze does not number them, so they need TMDB.
They are matched, imported, paired, named with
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

## Command line

`filegot-cli` does the same without a window, for scripts and servers. It needs
neither Fyne nor a C compiler:

```powershell
go build ./cmd/filegot-cli
.\filegot-cli.exe rename D:\Downloads            # shows the new names
.\filegot-cli.exe rename --apply D:\Downloads    # renames the files
.\filegot-cli.exe organize --apply D:\Downloads  # moves them into the libraries
.\filegot-cli.exe undo --apply                   # reverts the most recent batch
.\filegot-cli.exe recover --apply                # after an interrupted operation
```

Nothing changes without `--apply`, which also stands in for the confirmation of
the window. The settings are the saved ones of the window; `FILEGOT_TMDB_TOKEN`
replaces the TMDB token for one run and is never saved. They are those of the
active profile, including its TV provider: with TVmaze, only movies need the token.

Only certain matches are used. One file that needs a review, has no match, is
unsupported, conflicts with another file, or has no library folder to be organized
into stops the whole operation. Match it in the window or leave it out. So does a
path that cannot be read, but a subfolder that cannot be read is only skipped,
with a note on standard error.

A file that already has the right name is not skipped if the settings ask for
embedded metadata that it lacks, because an earlier run could not write it or a
field was added since. This reads the metadata of every such file on each run. A
date that FileGot gave the file, or failed to set, is also set again.

`undo` reverts all files of the most recent batch, whether the window or the
command line made it, or none of them. Running it again does not go further back:
use **History** for older batches or for single files.

With `--json`, standard output is one JSON document:

```json
{
  "command": "rename",
  "applied": false,
  "files": [
    {
      "from": "D:\\Downloads\\Dune.2021.mkv",
      "to": "D:\\Downloads\\Dune (2021).mkv",
      "status": "ready"
    }
  ]
}
```

`status` is `ready`, `done`, `unchanged`, `metadata` (only metadata or the date is
missing), `blocked` (cannot be put back), `missing` (gone, `recover` passes over
it), or why a file has no match: `review`, `unmatched`, `unsupported`, or `error`, with a
`message`. A failure adds `error`, and `undo` adds the `batch`. `applied` can be
true together with an error: when metadata or dates could not be written after a
rename, or when `recover` could only put some of the files back.

Diagnostics go to standard error. The exit code is 0 on success, also when there
was nothing to do, 1 on failure, 2 for wrong usage, and 130 after Ctrl+C, which
cancels the matching or rolls back a rename that has begun.

## Safety

FileGot validates the complete batch before renaming. It never overwrites an
unrelated file, stages changes through same-directory temporary names, rolls
back failures, and persists a journal for startup recovery.

The window and the command line share the journal and the history. Only one of
them changes files at a time: the other waits a moment and then reports that
FileGot is busy. FileGot 0.6.0 and older do not know about this, so do not run
them at the same time. Some network filesystems on Linux and macOS have no file
locks: if the FileGot configuration is on one, nothing keeps two FileGots apart.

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

TV data selected from TVmaze is provided by [TVmaze](https://www.tvmaze.com) and
licensed under [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/).
