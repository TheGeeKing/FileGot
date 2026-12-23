package media

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseSpecials(t *testing.T) {
	special := func(episode int) Parsed { return Parsed{Kind: Episode, Query: "Lost", Episode: episode} }
	several := Parsed{Kind: Episode, Query: "Lost", Episode: 1, Episodes: []int{1, 2}, MultiEpisode: true}
	for _, test := range []struct {
		path string
		want Parsed
	}{
		{"Lost.S00E01.mkv", special(1)},
		{"Lost.0x01.mkv", special(1)},
		{"Lost.S00E01E02.mkv", several},
		{"Lost - Specials - S00E01.mkv", special(1)},
		{"Lost (2004) Specials 0x01.mkv", Parsed{Kind: Episode, Query: "Lost", Year: 2004, Episode: 1}},
		{"Lost - Special 1.mkv", special(1)},
		{"Lost Special #1.mkv", special(1)},
		{"Lost Specials 1.mkv", special(1)},
		{"Lost.Special.01.The.Title.1080p.mkv", special(1)},
		{"Lost - Special 1 - The Title.mkv", special(1)},
		{"Lost.-.Special.1.1080p.WEB-DL.mkv", special(1)},
		{"Lost - Special #3 [1080p].mkv", special(3)},
		{"Lost.Specials.E03.mkv", special(3)},
		{"Lost Special 01-02.mkv", several},

		{filepath.Join("Lost", "0x01.mkv"), special(1)},
		{filepath.Join("Lost", "Specials", "S00E01.mkv"), special(1)},
		{filepath.Join("Lost", "Specials", "Specials - S00E01.mkv"), special(1)},
		{filepath.Join("Lost", "Specials", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Specials [1080p]", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Season 00 - Specials", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Season 0", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Season 1", "Specials", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Specials", "E01-E02.mkv"), several},
		{filepath.Join("Lost", "Specials", "Special 1.mkv"), special(1)},
		{filepath.Join("Lost", "Specials", "Season 1", "E03.mkv"), special(3)},
		{filepath.Join("Lost", "Specials", "Lost Special 1.mkv"), special(1)},
		{filepath.Join("Lost - Specials", "E01.mkv"), special(1)},
		{filepath.Join("Lost.-.Specials.1080p", "S00E01.mkv"), special(1)},
		{filepath.Join("Lost (2004) - Specials", "01.mkv"), Parsed{Kind: Episode, Query: "Lost", Year: 2004, Episode: 1}},
		{filepath.Join("Lost", "Season 1 - Specials", "E01.mkv"), special(1)},
		{filepath.Join("Lost - Specials", "Season 1", "E01.mkv"), special(1)},
		{"Lost S00 Special 3.mkv", special(3)},
		{"Lost - S00 - Special 3 - The Title.mkv", special(3)},
		// Without a show folder the title is unknown, not the number.
		{filepath.Join("Specials", "E01.mkv"), Parsed{Kind: Episode, Episode: 1}},
		{filepath.Join("Specials", "0x01.mkv"), Parsed{Kind: Episode, Episode: 1}},
		{filepath.Join("Specials", "1x01.mkv"), Parsed{Kind: Episode, Season: 1, Episode: 1}},
		// Specials have no show-wide number.
		{filepath.Join("Lost", "Specials", "03.mkv"), special(3)},
		{filepath.Join("Lost", "Specials", "Lost.E03.mkv"), special(3)},
		{filepath.Join("Lost", "Specials", "Lost.E01-E02.mkv"), several},
		// A regular number wins over the folder.
		{filepath.Join("Lost", "Specials", "S01E05.mkv"), Parsed{Kind: Episode, Query: "Lost", Season: 1, Episode: 5}},
	} {
		t.Run(test.path, func(t *testing.T) {
			got := Parse(test.path)
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", test.path, got, test.want)
			}
			if got.UnnumberedSpecial() {
				t.Error("a numbered episode is reported as an unnumbered special")
			}
		})
	}
}

func TestParseSpecialsWithoutANumber(t *testing.T) {
	for _, path := range []string{
		"Lost - Special - The Title.mkv",
		"Lost.-.Special.-.The.Title.mkv",
		"Lost - Specials [1080p].mkv",
		"Lost.S00.The.Title.mkv",
		"Lost.S00E00.The.Title.mkv",
		filepath.Join("Lost", "Specials", "The Title.mkv"),
		filepath.Join("Lost", "Specials", "The Title (2009).mkv"),
		filepath.Join("Lost", "Specials", "01 - The Title.mkv"),
		filepath.Join("Lost - Specials", "The Title.mkv"),
		filepath.Join("Lost", "Specials", "Lost - Christmas Special 2.mkv"),
		filepath.Join("Lost", "Specials", "Behind the Scenes Special 1.mkv"),
		"Lost.S00.Christmas.Special.2.mkv",
		filepath.Join("Lost", "Season 0", "Lost - The Title.mkv"),
	} {
		t.Run(path, func(t *testing.T) {
			if got, want := Parse(path), (Parsed{Kind: Episode, Query: "Lost"}); !reflect.DeepEqual(got, want) || !got.UnnumberedSpecial() {
				t.Fatalf("Parse(%q) = %#v, want %#v", path, got, want)
			}
		})
	}
}

func TestParseKeepsSpecialAsATitleWord(t *testing.T) {
	movie := func(query string, year int) Parsed { return Parsed{Kind: Movie, Query: query, Year: year} }
	for _, test := range []struct {
		path string
		want Parsed
	}{
		{"The Special Relationship (2010).mkv", movie("The Special Relationship", 2010)},
		{"Special 26 (2013).mkv", movie("Special 26", 2013)},
		{filepath.Join("Movies", "Special 26.mkv"), movie("Special 26", 0)},
		{"Doctor Who Christmas Special 2010.mkv", movie("Doctor Who Christmas Special", 2010)},
		{"The Star Wars Holiday Special.mkv", movie("The Star Wars Holiday Special", 0)},
		{"Dune - Special Edition.mkv", movie("Dune Special Edition", 0)},
		{"Lioness - Special-Ops.mkv", movie("Lioness Special Ops", 0)},
		{"A Special 7 Days.mkv", movie("A Special 7 Days", 0)},
		{"Today's Special 5.1.mkv", movie("Today's Special 5 1", 0)},
		{filepath.Join("Movies", "Specials", "Dune {tmdb-438631}.mkv"), movie("Dune", 0)},
		{"Law.and.Order.Special.Victims.Unit.S01E02.mkv", Parsed{Kind: Episode, Query: "Law and Order Special Victims Unit", Season: 1, Episode: 2}},
		{"Special.Ops.Lioness.S00E02.mkv", Parsed{Kind: Episode, Query: "Special Ops Lioness", Episode: 2}},
		{"Special.S01E02.mkv", Parsed{Kind: Episode, Query: "Special", Season: 1, Episode: 2}},
		{"Today's Special E05.mkv", Parsed{Kind: Episode, Query: "Today's Special", ShowEpisode: 5}},
		{"Today's Special 2.mkv", movie("Today's Special 2", 0)},
		{"Kevin.Hart.Special.2.1080p.mkv", movie("Kevin Hart Special 2", 0)},
		{filepath.Join("Beat Holiday Specials", "E01.mkv"), Parsed{Kind: Episode, Query: "Beat Holiday Specials", ShowEpisode: 1}},
		{filepath.Join("Dune - Special Edition", "Dune.mkv"), movie("Dune", 0)},
		{"Today's Special 2 (2015).mkv", movie("Today's Special 2", 2015)},
		{"Something Special 12 (2012).mkv", movie("Something Special 12", 2012)},
		{"Aliens - Special (1986).mkv", movie("Aliens Special", 1986)},
		{"The Dish - Special - 2010.mkv", movie("The Dish Special", 2010)},
		{"Terminator 2 (1991) - Special 1080p BluRay.mkv", movie("Terminator 2 Special", 1991)},
		{"Lost E05 - Special.mkv", Parsed{Kind: Episode, Query: "Lost", ShowEpisode: 5}},
		{"Lost - E05 - Special - Title.mkv", Parsed{Kind: Episode, Query: "Lost", ShowEpisode: 5}},
		{filepath.Join("Lost", "Season 1", "Lost E05 - Special 1.mkv"), Parsed{Kind: Episode, Query: "Lost", ShowEpisode: 5}},
		{"The Specials S00E01.mkv", Parsed{Kind: Episode, Query: "The Specials", Episode: 1}},
		{filepath.Join("Special", "E03.mkv"), Parsed{Kind: Episode, Query: "Special", ShowEpisode: 3}},
		{filepath.Join("Special Ops Lioness", "Season 1", "E03.mkv"), Parsed{Kind: Episode, Query: "Special Ops Lioness", Season: 1, Episode: 3}},
	} {
		t.Run(test.path, func(t *testing.T) {
			if got := Parse(test.path); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("Parse(%q) = %#v, want %#v", test.path, got, test.want)
			}
		})
	}
}

func TestParseRefusesSpecialsMixedWithRegularEpisodes(t *testing.T) {
	for _, name := range []string{"Lost.S00E01-S01E01.mkv", "Lost.S00E01S01E01.mkv", "Lost.0x01-1x01.mkv"} {
		if got := Parse(name); !got.MultiEpisode || got.Problem == "" {
			t.Errorf("Parse(%q) = %#v, want an unsupported file", name, got)
		}
	}
}

func TestSpecialsFolderIsNotAShow(t *testing.T) {
	for _, folder := range []string{"Specials", "specials", "Specials.1080p", "Season 0", "Season 00 Specials"} {
		hints := ParentHints(filepath.Join("Lost", folder, "S00E01.mkv"))
		if len(hints) != 1 || hints[0].Query != "Lost" {
			t.Errorf("%s: hints = %#v, want Lost alone", folder, hints)
		}
	}
	if IsSeasonFolder("The Specials") || IsSeasonFolder("Special") {
		t.Error("a show title is taken for a specials folder")
	}
}
