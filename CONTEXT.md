# FileGot

FileGot matches local media files to authoritative metadata and proposes safe names before changing the filesystem.

## Language

**TV provider**:
The metadata source, TMDB or TVmaze, that series and episodes are explicitly selected from. Movies always come from TMDB. FileGot never falls back from one provider to another or merges their results.
_Avoid_: Backend, data source

**Provider ID**:
The number a metadata provider gives a title. It identifies a title only together with that provider: equal numbers from two providers are unrelated.
_Avoid_: TMDB ID (for a match of another provider)

**ID link**:
The lookup that finds a show at the selected TV provider from another database's ID in a file's path, through the IMDb or TheTVDB ID both know. It is the only use of one provider's ID with another. A failed link leads to a title search at the selected provider.
_Avoid_: Fallback, ID translation

**Expected episode**:
An episode imported from a metadata provider with a proposed name but not yet associated with a local video file. It exists only in the current FileGot session.
_Avoid_: Placeholder file, imported file

**Episode pairing**:
The association of a local video file with one expected episode, made automatically from a unique season-and-episode identifier or selected manually. Automatic pairing never takes a file known to belong to another show, by its match or its own title.
_Avoid_: Metadata match

**Exact-title episode pairing**:
An episode pairing fallback that uses a complete expected episode title found in a normalized local filename. It applies only when the title identifies exactly one unpaired expected episode and does not use approximate similarity.
_Avoid_: Fuzzy match

**Leading-number episode pairing**:
An episode pairing fallback that treats the first numeric filename segment as an episode number. It applies only when that number identifies exactly one unpaired expected episode and exactly one local file.
_Avoid_: Release code parsing

**Special**:
An episode of a show's season 0, TMDB's list of specials. Season 0 is a known season, not a missing one. A special whose episode number is unknown is resolved in Review or by episode pairing, and never pairs automatically with a regular episode.
_Avoid_: Extra, bonus, featurette

**Show-wide episode number**:
An ordinal that identifies an episode by its position across a show's regular seasons, such as `E66` or a bare filename `66`. It is a lookup key that resolves to canonical season-and-episode coordinates; it is not retained as the episode's naming position. Specials are excluded.
_Avoid_: Absolute output order

**Library root**:
The folder, configured separately for movies and for TV, that holds organized media of that type.

**Organize**:
Moving matched files into their library root, in the fixed folder layout or that of a media center helper. Rename never moves a file out of its directory.
_Avoid_: Move mode, sort

**Settings profile**:
A named copy of every setting except credentials. Exactly one is active. Credentials and rename history are shared by all of them.
_Avoid_: Naming preset (only the naming settings), account

**Media center helper**:
A naming value, such as `{plex}` or `{plex.id}`, that gives a file the name a media server expects, and gives Organize the folders to match.
_Avoid_: Media server preset, path template

**Technical binding**:
A naming value derived from the structure or encoded streams of a local media file rather than from an external title provider.
_Avoid_: Probe token

**Raw media object**:
A FileBot-compatible map of MediaInfo fields for a general, video, audio, text, image, or menu stream.
_Avoid_: Probe output

**Embedded metadata**:
Descriptive title-provider fields written into a media container when the user opts in. Distinct from technical bindings and from raw media objects.
_Avoid_: Tags, MediaInfo fields, technical metadata, technical binding

**Rename batch**:
The files renamed or organized together by one completed operation, kept in the rename history.
_Avoid_: Journal entry, undo step

**Revert**:
Giving files of a rename batch their original names and folders again. It may cover the whole batch or only some of its files.
_Avoid_: Undo last
