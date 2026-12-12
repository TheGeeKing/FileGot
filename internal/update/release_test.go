package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatest(t *testing.T) {
	tests := []struct {
		name    string
		current string
		tag     string
		assets  []string
		want    string
		wantErr error
	}{
		{"newer", "0.4.0", "v0.5.0", []string{"FileGot-0.5.0-windows-amd64.zip"}, "0.5.0", nil},
		{"numeric not lexical", "0.9.0", "v0.10.0", []string{"FileGot-0.10.0-windows-amd64.zip"}, "0.10.0", nil},
		{"same", "0.5.0", "v0.5.0", []string{"FileGot-0.5.0-windows-amd64.zip"}, "", nil},
		{"older", "0.6.0", "v0.5.0", []string{"FileGot-0.5.0-windows-amd64.zip"}, "", nil},
		{"files not uploaded yet", "0.4.0", "v0.5.0", nil, "", ErrNoDownload},
		{"other platform only", "0.4.0", "v0.5.0", []string{"FileGot-0.5.0-linux-amd64.zip"}, "", ErrNoDownload},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				var assets []Asset
				for _, name := range test.assets {
					assets = append(assets, Asset{Name: name, URL: "https://example.invalid/" + name})
				}
				_ = json.NewEncoder(writer).Encode(map[string]any{"tag_name": test.tag, "assets": assets})
			}))
			defer server.Close()
			client := &Client{HTTP: server.Client(), APIURL: server.URL, GOOS: "windows", GOARCH: "amd64"}

			release, err := client.Latest(context.Background(), test.current)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Latest() error = %v, want %v", err, test.wantErr)
			}
			got := ""
			if release != nil {
				got = release.Version
			}
			if got != test.want {
				t.Fatalf("Latest() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestLatestReportsServerErrors(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	client := &Client{HTTP: server.Client(), APIURL: server.URL}
	if _, err := client.Latest(context.Background(), "0.4.0"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestIsDevelopment(t *testing.T) {
	for value, want := range map[string]bool{
		"": true, "dev": true, "0.0.1": true, "0.4.0": false, "1": false,
	} {
		if got := IsDevelopment(value); got != want {
			t.Errorf("IsDevelopment(%q) = %v, want %v", value, got, want)
		}
	}
}
