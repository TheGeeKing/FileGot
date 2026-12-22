package ui

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/tmdb"
)

func localFile(elements ...string) media.File {
	path := filepath.Join(elements...)
	return media.File{Path: path, Parsed: media.Parse(path)}
}

func TestImportEpisodesKeepsFilesOfAnotherShow(t *testing.T) {
	matched := func(file media.File, id int, kind media.Kind) media.File {
		file.Candidate = media.Candidate{ID: id, Kind: kind, Title: "Matched"}
		file.Status = media.Ready
		file.Proposed = "Matched.mkv"
		return file
	}
	for name, file := range map[string]media.File{
		"matched file":            matched(localFile("media", "Breaking.Bad.S01E01.mkv"), 7, media.Episode),
		"matched untitled file":   matched(localFile("media", "S01E01.mkv"), 7, media.Episode),
		"matched show-wide file":  matched(localFile("media", "03.mkv"), 7, media.Episode),
		"matched leading number":  matched(localFile("media", "01-Thing.mkv"), 7, media.Movie),
		"matched movie title":     matched(localFile("media", "Pilot.mkv"), 7, media.Movie),
		"movie with the show ID":  matched(localFile("media", "Pilot.mkv"), 42, media.Movie),
		"title and identifier":    localFile("media", "Breaking.Bad.S01E01.mkv"),
		"spin-off title":          localFile("media", "The.Office.Superfan.S01E01.mkv"),
		"title and season label":  localFile("media", "Breaking.Bad.Season.1.S01E01.mkv"),
		"numeric title":           localFile("media", "24.S01E01.mkv"),
		"site and title":          localFile("media", "www.site.com - Breaking.Bad.S01E01.mkv"),
		"title and show-wide":     localFile("media", "Breaking.Bad.E3.mkv"),
		"title and episode title": localFile("media", "Breaking.Bad.S05E09.Pilot.mkv"),
	} {
		t.Run(name, func(t *testing.T) {
			application := newTestApplication(t)
			application.files = []media.File{file}

			importTestEpisodes(t, application, 42, "The Office",
				tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
				tmdb.Episode{Name: "Diversity Day", SeasonNumber: 1, EpisodeNumber: 2},
				tmdb.Episode{Name: "Health Care", SeasonNumber: 1, EpisodeNumber: 3},
			)

			if len(application.files) != 4 || !reflect.DeepEqual(application.files[0], file) {
				t.Fatalf("file of another show changed: %#v", application.files[0])
			}
			if err := application.pairExpected(0, 1); err != nil || !application.files[0].IsEpisodePairing() {
				t.Fatalf("manual pairing refused: %v", err)
			}
		})
	}
}

func TestImportEpisodesPairsFilesOfTheSameShow(t *testing.T) {
	office := tmdb.Show{ID: 42, Name: "The Office", OriginalName: "Kontoret", FirstAirDate: "2005-03-24"}
	named := func(name string) tmdb.Show { return tmdb.Show{ID: 42, Name: name} }
	sameShow := localFile("media", "Bureau.S01E01.mkv")
	sameShow.Candidate = media.Candidate{ID: 42, Kind: media.Episode}
	for name, testCase := range map[string]struct {
		file           media.File
		show           tmdb.Show
		preferOriginal bool
	}{
		"same title":                {file: localFile("media", "the_office-S01E01.mkv"), show: office},
		"original title":            {file: localFile("media", "Kontoret.S01E01.mkv"), show: office},
		"title behind original":     {file: localFile("media", "The.Office.S01E01.mkv"), show: office, preferOriginal: true},
		"no title":                  {file: localFile("media", "S01E01.mkv"), show: office},
		"year":                      {file: localFile("media", "The.Office.(2005).S01E01.mkv"), show: office},
		"country":                   {file: localFile("media", "The.Office.US.S01E01.mkv"), show: office},
		"already matched to show":   {file: sameShow, show: office},
		"show folder":               {file: localFile("The Office (2005)", "Season 1", "to.S01E01.mkv"), show: office},
		"release folder":            {file: localFile("The.Office.S01.REPACK.1080p", "to.s01e01.mkv"), show: office},
		"complete series folder":    {file: localFile("The Office The Complete Series", "to.S01E01.mkv"), show: office},
		"quality folder":            {file: localFile("The Office", "Season 1", "1080p", "to.S01E01.mkv"), show: office},
		"season in title":           {file: localFile("media", "The Office - Season 1 - S01E01.mkv"), show: office},
		"dotted season in title":    {file: localFile("media", "The.Office.US.Season.1.S01E01.mkv"), show: office},
		"season label":              {file: localFile("media", "Season 1 - S01E01.mkv"), show: office},
		"repeated episode number":   {file: localFile("media", "01 - S01E01 - Pilot.mkv"), show: office},
		"site prefix":               {file: localFile("media", "www.site.com - The.Office.S01E01.mkv"), show: office},
		"missing article":           {file: localFile("media", "Office.S01E01.mkv"), show: office},
		"ligature":                  {file: localFile("media", "Coeurs.Noirs.S01E01.mkv"), show: named("Cœurs noirs")},
		"apostrophe":                {file: localFile("media", "Greys.Anatomy.S01E01.mkv"), show: named("Grey's Anatomy")},
		"ampersand":                 {file: localFile("media", "Law.and.Order.S01E01.mkv"), show: named("Law & Order")},
		"accent":                    {file: localFile("media", "Pokemon.S01E01.mkv"), show: named("Pokémon")},
		"acronym":                   {file: localFile("media", "SWAT.S01E01.mkv"), show: named("S.W.A.T.")},
		"year in show title":        {file: localFile("media", "Space.1999.S01E01.mkv"), show: named("Space: 1999")},
		"year as show title":        {file: localFile("media", "1923.S01E01.mkv"), show: named("1923")},
		"release word in the title": {file: localFile("media", "Charlottes.Web.S01E01.mkv"), show: named("Charlotte's Web")},
		"slash in show title":       {file: localFile("media", "Face Off.S01E01.mkv"), show: named("Face/Off")},
	} {
		t.Run(name, func(t *testing.T) {
			application := newTestApplication(t)
			options := application.settings.Load()
			options.PreferOriginalTitle = testCase.preferOriginal
			if err := application.settings.Save(options); err != nil {
				t.Fatal(err)
			}
			application.files = []media.File{testCase.file}

			if _, err := application.importEpisodes(testCase.show, []tmdb.Episode{
				{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
			}); err != nil {
				t.Fatal(err)
			}

			if len(application.files) != 1 || !application.files[0].IsEpisodePairing() {
				t.Fatalf("file was not paired: %#v", application.files)
			}
		})
	}
}

func matchedElsewhere(file media.File) media.File {
	file.Candidate = media.Candidate{ID: 7, Kind: media.Episode, Title: "Matched"}
	file.Status = media.Ready
	return file
}

func TestFilesOfAnotherShowOnlyYieldToFilesOfTheImportedShow(t *testing.T) {
	for name, testCase := range map[string]struct {
		skipped, named, unnamed media.File
	}{
		"season and episode": {
			skipped: localFile("Breaking.Bad.S01E01.mkv"),
			named:   localFile("The.Office.S01E01.mkv"),
			unnamed: localFile("Breaking Bad", "S01E01.mkv"),
		},
		"matched season and episode": {
			skipped: matchedElsewhere(localFile("The Sopranos", "S01E01.mkv")),
			named:   localFile("The Office", "S01E01.mkv"),
			unnamed: localFile("Breaking Bad", "S01E01.mkv"),
		},
		"show-wide number": {
			skipped: localFile("Breaking.Bad.E3.mkv"),
			named:   localFile("The.Office.E3.mkv"),
			unnamed: localFile("Breaking Bad", "03.mkv"),
		},
		"leading number": {
			skipped: matchedElsewhere(localFile("01-Other.mkv")),
			named:   localFile("The Office", "01-Thing.mkv"),
			unnamed: localFile("Breaking Bad", "01-Thing.mkv"),
		},
		"episode title": {
			skipped: matchedElsewhere(localFile("Pilot.mkv")),
			named:   localFile("The.Office.S09E09.Pilot.mkv"),
			unnamed: localFile("Breaking Bad", "Pilot.mkv"),
		},
	} {
		for _, local := range []struct {
			name string
			file media.File
			want bool
		}{
			{name: "named", file: testCase.named, want: true},
			{name: "unnamed", file: testCase.unnamed},
		} {
			t.Run(name+"/"+local.name, func(t *testing.T) {
				application := newTestApplication(t)
				application.files = []media.File{testCase.skipped, local.file}

				importTestEpisodes(t, application, 42, "The Office",
					tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1},
					tmdb.Episode{Name: "Diversity Day", SeasonNumber: 1, EpisodeNumber: 2},
					tmdb.Episode{Name: "Health Care", SeasonNumber: 1, EpisodeNumber: 3},
				)

				if application.files[0].IsEpisodePairing() || application.files[1].IsEpisodePairing() != local.want {
					t.Fatalf("paired %q=%t %q=%t, want only the second to be %t",
						testCase.skipped.Path, application.files[0].IsEpisodePairing(),
						local.file.Path, application.files[1].IsEpisodePairing(), local.want)
				}
			})
		}
	}
}

func TestParentFolderDoesNotHideAnotherShow(t *testing.T) {
	for show, files := range map[string][]media.File{
		"Star Trek": {
			localFile("Star Trek", "Star Trek Voyager", "Star.Trek.Voyager.S01E01.mkv"),
			localFile("Star Trek", "Star.Trek.Voyager.S01E01.mkv"),
			localFile("Star Trek", "Voyager", "Season 1", "voy.S01E01.mkv"),
		},
		"Dexter": {
			localFile("Dexter", "Dexter New Blood", "Dexter.New.Blood.S01E01.mkv"),
		},
	} {
		for _, file := range files {
			t.Run(file.Path, func(t *testing.T) {
				application := newTestApplication(t)
				application.files = []media.File{file}

				importTestEpisodes(t, application, 42, show, tmdb.Episode{Name: "Pilot", SeasonNumber: 1, EpisodeNumber: 1})

				if application.files[0].IsEpisodePairing() {
					t.Fatalf("paired with %s", show)
				}
			})
		}
	}
}
