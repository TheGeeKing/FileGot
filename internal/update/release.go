// Package update finds newer FileGot releases on GitHub and installs them.
package update

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
)

const (
	latestReleaseURL = "https://api.github.com/repos/TheGeeKing/FileGot/releases/latest"

	checksumsName = "SHA256SUMS"
	signatureName = checksumsName + ".sig"

	// developmentVersion is what `fyne package` stamps when FyneApp.toml has no
	// version, as in a local build-windows.ps1 build.
	developmentVersion = "0.0.1"

	maxReleaseResponse = 1 << 20
)

// ErrNoDownload reports a newer release that has no file for this platform,
// usually because CI is still uploading it.
var ErrNoDownload = errors.New("no download for this system yet")

// Asset is one file attached to a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Release is a newer version with a download for this platform.
type Release struct {
	Version string
	Notes   string
	PageURL string

	archive   Asset
	checksums Asset
	signature Asset
}

// Client reads releases from GitHub.
type Client struct {
	HTTP   *http.Client
	APIURL string
	GOOS   string
	GOARCH string
	// Key verifies release checksums. Without it nothing can be installed.
	Key ed25519.PublicKey
}

// NewClient returns a client for FileGot's releases on this platform.
func NewClient() *Client {
	return &Client{
		HTTP: http.DefaultClient, APIURL: latestReleaseURL,
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, Key: PublicKey(),
	}
}

// IsDevelopment reports whether version belongs to a build that no release
// should replace.
func IsDevelopment(version string) bool {
	if version == developmentVersion {
		return true
	}
	_, ok := parseVersion(version)
	return !ok
}

// Latest returns the latest release if it is newer than current, or nil if it is
// not. A newer release without a download for this platform is ErrNoDownload.
func (client *Client) Latest(ctx context.Context, current string) (*Release, error) {
	installed, ok := parseVersion(current)
	if !ok {
		return nil, fmt.Errorf("unrecognized installed version %q", current)
	}
	body, err := client.get(ctx, client.APIURL)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	var payload struct {
		Tag     string  `json:"tag_name"`
		Notes   string  `json:"body"`
		PageURL string  `json:"html_url"`
		Assets  []Asset `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(body, maxReleaseResponse)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("read latest release: %w", err)
	}
	version := strings.TrimPrefix(payload.Tag, "v")
	latest, ok := parseVersion(version)
	if !ok {
		return nil, fmt.Errorf("unrecognized release tag %q", payload.Tag)
	}
	if !latest.newerThan(installed) {
		return nil, nil
	}

	release := &Release{Version: version, Notes: payload.Notes, PageURL: payload.PageURL}
	wanted := fmt.Sprintf("FileGot-%s-%s-%s.zip", version, client.GOOS, client.GOARCH)
	for _, asset := range payload.Assets {
		switch asset.Name {
		case wanted:
			release.archive = asset
		case checksumsName:
			release.checksums = asset
		case signatureName:
			release.signature = asset
		}
	}
	// CI publishes a release once its files are uploaded, but one made or edited
	// by hand can lack them.
	if release.archive.URL == "" {
		return nil, fmt.Errorf("FileGot %s: %w", version, ErrNoDownload)
	}
	return release, nil
}

func (client *Client) get(ctx context.Context, url string) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// GitHub rejects API requests without a User-Agent.
	request.Header.Set("User-Agent", "FileGot-updater")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, response.Status)
	}
	return response.Body, nil
}

type version [3]int

func parseVersion(value string) (version, bool) {
	var parsed version
	parts := strings.Split(value, ".")
	if len(parts) > len(parsed) {
		return version{}, false
	}
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return version{}, false
		}
		parsed[index] = number
	}
	return parsed, true
}

func (value version) newerThan(other version) bool {
	for index := range value {
		if value[index] != other[index] {
			return value[index] > other[index]
		}
	}
	return false
}
