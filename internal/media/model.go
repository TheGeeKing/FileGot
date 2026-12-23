package media

import "github.com/TheGeeKing/FileGot/internal/mediainfo"

type Kind string

const (
	Movie   Kind = "movie"
	Episode Kind = "episode"
)

type Status string

const (
	Expected    Status = "expected"
	Unmatched   Status = "unmatched"
	Review      Status = "review"
	Ready       Status = "ready"
	Conflict    Status = "conflict"
	Unsupported Status = "unsupported"
	Metadata    Status = "metadata"
	SameName    Status = "same name"
	Error       Status = "error"
)

type Parsed struct {
	Kind         Kind
	Query        string
	Year         int
	Season       int
	Episode      int
	ShowEpisode  int
	MultiEpisode bool
	// Episodes lists every episode of a multi-episode file, Episode being the
	// first. Problem says why its numbering is unsupported.
	Episodes []int
	Problem  string
}

// UnnumberedSpecial reports whether the file is a special whose episode number is
// unknown. Season 0 with an episode number is an ordinary episode.
func (parsed Parsed) UnnumberedSpecial() bool {
	return parsed.Kind == Episode && parsed.Season == 0 && parsed.Episode == 0 &&
		parsed.ShowEpisode == 0 && !parsed.MultiEpisode
}

type Candidate struct {
	Provider             Provider // the source of ID
	ID                   int
	Kind                 Kind
	Title                string
	OriginalTitle        string
	Aliases              []string // other names that identify the title, if known
	PosterPath           string
	Overview             string
	Year                 int
	SeriesYear           int
	Season               int
	Episode              int
	Episodes             []int // set when one file holds several episodes
	ShowEpisode          int   // lookup key of an imported episode, never used for naming
	EpisodeTMDBID        int
	EpisodeTitle         string
	OriginalEpisodeTitle string
	ReleaseDate          string
	AirDate              string
	OriginalLanguage     string
	Genre                string
	LawRating            string
	Directors            []string
	Writers              []string
	Actors               []string
}

// TitleID identifies a movie or series of one provider.
type TitleID struct {
	Provider Provider
	ID       int
	Kind     Kind
}

type File struct {
	Path            string
	Imported        bool
	Reviewed        TitleID // chosen in Review, if any; Match must keep it
	Parsed          Parsed
	Candidate       Candidate
	Candidates      []Candidate
	Proposed        string
	Status          Status
	Message         string
	Technical       mediainfo.Metadata
	MetadataPending bool
	// PairedFrom is the identity a paired local file had before pairing, so
	// that removing the pairing can restore it.
	PairedFrom Parsed
}

func (file File) IsExpectedEpisode() bool {
	return file.Imported && file.Path == "" && file.Status == Expected
}

func (file File) IsEpisodePairing() bool {
	return file.Imported && file.Path != ""
}
