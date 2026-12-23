# FileGot roadmap

GitHub Issues are the source of truth for feature scope and acceptance
criteria. This document records the approved order, dependencies, and
cross-feature decisions without duplicating each specification.

Every blocking `Depends on` entry appears in the issue description and
GitHub's native dependency graph. These independently completable features do
not use a parent or sub-issue hierarchy.

## Deferred features

| Issue | Capability | Goal | Depends on | Status |
| --- | --- | --- | --- | --- |
| [#1](https://github.com/TheGeeKing/FileGot/issues/1) | Multi-episode files | Match and safely name one file containing several episodes | — | Ready |
| [#2](https://github.com/TheGeeKing/FileGot/issues/2) | Library organization | Move matched media into fixed movie, series, and season layouts | — | Ready |
| [#3](https://github.com/TheGeeKing/FileGot/issues/3) | Subtitles and sidecars | Move conservatively associated companion files with their video | #2 | Blocked |
| [#4](https://github.com/TheGeeKing/FileGot/issues/4) | Headless CLI | Preview and explicitly apply core workflows without Fyne | #2 | Done |
| [#5](https://github.com/TheGeeKing/FileGot/issues/5) | Watch folders | Organize stable files through a polling CLI worker | #4 | Blocked |
| [#6](https://github.com/TheGeeKing/FileGot/issues/6) | Disk integrity | Create and verify portable manifests for corruption detection | #4 for CLI only | Standby |
| [#7](https://github.com/TheGeeKing/FileGot/issues/7) | TMDB artwork | Preview posters and optionally save non-destructive library artwork | #2 | Blocked |
| [#8](https://github.com/TheGeeKing/FileGot/issues/8) | Technical metadata | Expose optional MediaInfo details and FileBot-compatible technical bindings | — | Ready |
| [#9](https://github.com/TheGeeKing/FileGot/issues/9) | TVmaze provider | Add a credential-free TV provider and the first provider seam | — | Done |
| [#10](https://github.com/TheGeeKing/FileGot/issues/10) | TheTVDB provider | Add user-configured movie and TV metadata | #9 | Ready |
| [#11](https://github.com/TheGeeKing/FileGot/issues/11) | AniDB provider | Add anime matching and absolute episode numbering | #9; reuses #1 | Ready |
| [#12](https://github.com/TheGeeKing/FileGot/issues/12) | Advanced templates | Add safe conditional filename templates | — | Ready |
| [#13](https://github.com/TheGeeKing/FileGot/issues/13) | Visual naming editor | Compose advanced templates with Scratch-like blocks | #12 | Blocked |
| [#14](https://github.com/TheGeeKing/FileGot/issues/14) | Expected TV episodes | Import episode names and pair them with local video files | — | Ready |
| [#27](https://github.com/TheGeeKing/FileGot/issues/27) | Media center layouts | Name and organize files for Plex, Kodi, Emby, and Jellyfin | #2 | Ready |
| [#34](https://github.com/TheGeeKing/FileGot/issues/34) | Settings profiles | Switch, export, and import named sets of settings | — | Ready |

## Dependency order

- Start independently with #1, #2, #8, #9, #12, #14, or #34.
- After #2, work on #3, #4, #7, or #27.
- After #4, work on #5; #6 remains on standby until explicitly activated.
- After #9, work on #10 or #11.
- After #12, work on #13.

Closing a blocker does not automatically schedule its dependants. Move only
the selected next issue into the ready queue.

## Agreed boundaries

- All filesystem changes retain full-batch preflight, overwrite refusal,
  versioned journaling, rollback, startup recovery, and durable undo.
- Library organization initially supports same-filesystem moves only.
  Cross-volume copy, verification, and deletion require a separate design.
- TV specials are the provider's season 0 and are organized into `Season 00`
  by default, or `Season 0` or `Specials` by setting. Files in any of these are
  read as specials. A special without an episode number goes to Review instead
  of being guessed.
- Companion matching is conservative and never guesses between multiple
  possible videos.
- Artwork is optional, never overwrites existing files, and cannot invalidate
  an otherwise successful media operation.
- Checksums primarily detect silent disk corruption. They remain explicit and
  do not automatically gate Rename or Organize.
- Technical inspection uses a separate MediaInfo process. The Windows release
  bundles its CLI, used when Settings and `PATH` give no other; elsewhere it is
  installed separately. FileGot does not transcode or edit streams. ffprobe
  belongs only in a future diagnostics feature that needs packet or frame
  analysis.
- The TV provider interface was introduced by #9 (`matcher.TVProvider`), with
  TMDB and TVmaze as its two implementations. The movie interface is introduced by #10.
- The CLI reads the settings of the window and never writes them. It is
  all-or-nothing: any file without a certain match, or without a library folder
  for Organize, blocks the batch. Its undo covers the most recent batch only.
- The window and the CLI share one journal, guarded by a lock that the system
  releases when a process dies. What renames, reverts, or recovers has to hold it.
- Providers remain explicit selections. FileGot does not silently merge or
  fall back across metadata sources. IDs always carry their provider.
- One exception, decided after #9 was written, overrides its rule against
  translating IDs: an ID in a file's path may find the show at the selected
  provider through a shared IMDb or TheTVDB ID, else the title is searched.
- The active settings profile stays in the application preferences, so every
  front end reads the same settings. Profiles copy settings by preference key.
- Credentials are shared by all settings profiles and never exported. Every
  setting is listed as one or the other; an unlisted one is kept out of exports.
- Rename history and recovery are shared by all settings profiles.
- Existing simple naming patterns remain the default. Advanced templates are
  constrained `text/template` expressions with no I/O or arbitrary code.
- Media center helpers have fixed layouts. They choose folders for Organize
  only; everything around a helper changes the filename alone. ID tags name the
  provider of the ID, and subtitle-language suffixes wait for #3.
- The visual naming editor compiles into the advanced template engine rather
  than creating another formatting implementation.

## Still out of scope

- Subtitle downloading or embedded subtitle editing
- Cross-volume organization
- Transcoding, remuxing, or stream modification
- Cloud and remote filesystem libraries
- Music, photo, and generic-file renaming
- Arbitrary scripting, executable plugins, or programmable directory layouts
