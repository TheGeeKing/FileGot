package mediainfo_test

import (
	"encoding/json"
	"testing"

	"github.com/TheGeeKing/FileGot/internal/mediainfo"
)

func videoBindings(t *testing.T, fields map[string]string) map[string]string {
	t.Helper()
	video := map[string]string{"@type": "Video"}
	for name, value := range fields {
		video[name] = value
	}
	input, err := json.Marshal(map[string]any{"media": map[string]any{
		"track": []map[string]string{{"@type": "General"}, video},
	}})
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := mediainfo.DecodeBytes(input)
	if err != nil {
		t.Fatal(err)
	}
	return metadata.Bindings
}

func TestResolutionClassUsesWidthAndHeight(t *testing.T) {
	tests := []struct {
		name, width, height, scanType string
		vf, vk, hd                    string
	}{
		{"cropped 4K", "3840", "1600", "", "2160p", "4K", "UHD"},
		{"cropped 1080p", "1920", "800", "", "1080p", "", "HD"},
		{"cropped 720p", "1280", "534", "", "720p", "", "HD"},
		{"cropped 1440p", "2560", "1072", "", "1440p", "", "HD"},
		{"cropped 8K", "7680", "3200", "", "4320p", "4K", "UHD"},
		{"cropped 480p", "854", "356", "", "480p", "", "SD"},
		{"cropped on both axes", "1916", "796", "", "1080p", "", "HD"},
		{"cropped DCI 4K", "4096", "1716", "", "2160p", "4K", "UHD"},
		{"cropped interlaced", "1920", "800", "Interlaced", "1080i", "", "HD"},

		{"full 4K", "3840", "2160", "Progressive", "2160p", "4K", "UHD"},
		{"full 1080i", "1920", "1080", "Interlaced", "1080i", "", "HD"},
		{"full 720p", "1280", "720", "", "720p", "", "HD"},
		{"padded 1080p", "1920", "1088", "", "1080p", "", "HD"},
		{"4:3 4K", "2880", "2160", "", "2160p", "4K", "UHD"},
		{"4:3 1080p", "1440", "1080", "", "1080p", "", "HD"},
		{"4:3 720p", "960", "720", "", "720p", "", "HD"},
		{"PAL", "720", "576", "Interlaced", "576i", "", "SD"},
		{"NTSC", "720", "480", "", "480p", "", "SD"},
		{"VGA", "640", "480", "", "480p", "", "SD"},
		{"360p", "640", "360", "", "360p", "", "SD"},
		{"cropped DVD", "720", "304", "", "304p", "", "SD"},
		{"cropped 640 wide", "640", "272", "", "272p", "", "SD"},
		{"ultrawide", "2560", "1080", "", "1440p", "", "HD"},
		{"cropped 4:3", "1440", "1072", "", "1080p", "", "HD"},
		{"32:9 1080p", "3840", "1080", "", "1080p", "", "HD"},
		{"32:9 1440p", "5120", "1440", "", "1440p", "", "HD"},
		{"widest film ratio", "3840", "1392", "", "2160p", "4K", "UHD"},
		{"lightly cropped DVD", "720", "464", "", "464p", "", "SD"},
		{"lightly cropped PAL", "720", "496", "", "496p", "", "SD"},
		{"full NTSC", "720", "486", "Interlaced", "480i", "", "SD"},
		{"cropped 900p", "1600", "668", "", "900p", "", "HD"},
		{"cropped 540p", "960", "400", "", "540p", "", "SD"},
		{"4:3 between standards", "1152", "864", "", "864p", "", "HD"},
		{"below every standard", "320", "240", "", "240p", "", "SD"},
		{"between standards", "1600", "900", "", "900p", "", "HD"},
		{"between SD standards", "960", "540", "", "540p", "", "SD"},

		{"portrait 4K", "2160", "3840", "", "2160p", "4K", "UHD"},
		{"portrait 1080p", "1080", "1920", "", "1080p", "", "HD"},
		{"portrait 720p", "720", "1280", "", "720p", "", "HD"},

		{"missing width", "", "2160", "", "", "4K", "UHD"},
		{"missing height", "1920", "", "", "", "", ""},
		{"missing both", "", "", "", "", "", ""},
		{"zero dimensions", "0", "0", "", "", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := videoBindings(t, map[string]string{
				"Width": test.width, "Height": test.height, "ScanType": test.scanType,
			})
			for name, want := range map[string]string{"vf": test.vf, "vk": test.vk, "hd": test.hd} {
				if got[name] != want {
					t.Errorf("%s = %q, want %q", name, got[name], want)
				}
			}
		})
	}
}

func TestExactDimensionBindingsIgnoreResolutionClass(t *testing.T) {
	got := videoBindings(t, map[string]string{"Width": "1920", "Height": "800", "ScanType": "Interlaced"})
	for name, want := range map[string]string{
		"width": "1920", "height": "800", "resolution": "1920x800", "hpi": "800i",
	} {
		if got[name] != want {
			t.Errorf("%s = %q, want %q", name, got[name], want)
		}
	}
}

func TestResolutionClassUsesDisplayAspectRatioForPortrait(t *testing.T) {
	tests := []struct{ name, width, height, ratio, want string }{
		{"PAL broadcast", "544", "576", "1.778", "576p"},
		{"PAL SVCD", "480", "576", "1.333", "576p"},
		{"NTSC half D1", "352", "480", "1.333", "480p"},
		{"half-width HD broadcast", "960", "1080", "1.778", "1080p"},
		{"portrait", "1080", "1920", "0.562", "1080p"},
		{"portrait without ratio", "1080", "1920", "", "1080p"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := videoBindings(t, map[string]string{
				"Width": test.width, "Height": test.height, "DisplayAspectRatio": test.ratio,
			})
			if got["vf"] != test.want {
				t.Errorf("vf = %q, want %q", got["vf"], test.want)
			}
		})
	}
}

func TestResolutionClassOfPackedStereoscopicVideo(t *testing.T) {
	const sideBySide, topBottom = "Side by Side (left eye first)", "Top-Bottom (left eye first)"
	tests := []struct{ name, width, height, ratio, layout, vf, vk, hd string }{
		{"full side by side", "3840", "1080", "3.556", sideBySide, "1080p", "", "HD"},
		{"cropped full side by side", "3840", "800", "4.800", sideBySide, "1080p", "", "HD"},
		{"full side by side 720p", "2560", "720", "3.556", sideBySide, "720p", "", "HD"},
		{"full side by side 4K", "7680", "2160", "3.556", sideBySide, "2160p", "4K", "UHD"},
		{"full top-bottom", "1920", "2160", "0.889", topBottom, "1080p", "", "HD"},
		{"cropped full top-bottom", "1920", "1600", "1.200", topBottom, "1080p", "", "HD"},
		{"full top-bottom 720p", "1280", "1440", "0.889", topBottom, "720p", "", "HD"},
		{"half side by side", "1920", "1080", "1.778", sideBySide, "1080p", "", "HD"},
		{"cropped half side by side", "1920", "696", "2.759", sideBySide, "1080p", "", "HD"},
		{"half top-bottom", "1920", "1080", "1.778", topBottom, "1080p", "", "HD"},
		{"4:3 half top-bottom", "1440", "1080", "1.333", topBottom, "1080p", "", "HD"},
		{"other layout", "1920", "1080", "1.778", "Both Eyes laced in one block (left eye first)", "1080p", "", "HD"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := videoBindings(t, map[string]string{
				"Width": test.width, "Height": test.height,
				"DisplayAspectRatio": test.ratio, "MultiView_Layout": test.layout,
			})
			for name, want := range map[string]string{
				"vf": test.vf, "vk": test.vk, "hd": test.hd, "resolution": test.width + "x" + test.height,
			} {
				if got[name] != want {
					t.Errorf("%s = %q, want %q", name, got[name], want)
				}
			}
		})
	}
}
