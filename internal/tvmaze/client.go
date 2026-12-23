// Package tvmaze reads series and episodes from the public TVmaze API, which
// needs no credentials. See https://www.tvmaze.com/api.
package tvmaze

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/tv"
)

const (
	defaultBaseURL = "https://api.tvmaze.com"
	// maxResponse is above the episode list of a daily soap, about 10 MiB.
	maxResponse = 32 << 20

	// TVmaze allows at least 20 calls every 10 seconds for an IP address.
	rateCalls  = 20
	rateWindow = 10 * time.Second

	maxAttempts = 4
	// maxTimeouts bounds the attempts at a server that does not answer.
	maxTimeouts   = 2
	answerTimeout = 15 * time.Second
	// failureLife is how long a failure stands for its path, so that the files
	// of a show do not repeat it one after the other.
	failureLife   = 5 * time.Second
	maxRedirects  = 3
	maxRetryAfter = 10 * time.Second
)

var (
	breakPattern = regexp.MustCompile(`(?i)</p>|<br\s*/?>`)
	tagPattern   = regexp.MustCompile(`<[^>]*>`)
)

// Client keeps what it has loaded for as long as it lives. It is safe for
// concurrent use.
type Client struct {
	baseURL    string
	httpClient *http.Client

	cacheMu sync.RWMutex
	cache   map[string]any // decoded responses by path; never modified
	// failures are the latest failures by path; a path may load again.
	failures map[string]failedLoad
	// requests holds a lock for each path, so that it is loaded only once.
	requests sync.Map

	rateMu sync.Mutex
	// calls are the times of the latest calls, at most rateCalls of them.
	calls []time.Time
}

type failedLoad struct {
	err  error
	time time.Time
}

// Error is a refusal by TVmaze.
type Error struct {
	StatusCode int
	Message    string
}

func (err *Error) Error() string {
	switch {
	case err.StatusCode == http.StatusTooManyRequests:
		return "TVmaze received too many requests; try again in a moment"
	case err.Message == "":
		return fmt.Sprintf("TVmaze returned HTTP %d", err.StatusCode)
	}
	return fmt.Sprintf("TVmaze returned HTTP %d: %s", err.StatusCode, err.Message)
}

func New() *Client {
	// The whole timeout leaves time to download a long episode list.
	return NewWithHTTPClient(defaultBaseURL, &http.Client{Timeout: 30 * time.Second, Transport: newTransport()})
}

func newTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// TVmaze may block addresses that hold several idle connections.
	transport.MaxIdleConnsPerHost = 1
	transport.ResponseHeaderTimeout = answerTimeout
	return transport
}

func NewWithHTTPClient(baseURL string, httpClient *http.Client) *Client {
	client := &Client{baseURL: strings.TrimRight(baseURL, "/"), cache: make(map[string]any), failures: make(map[string]failedLoad)}
	// A copy, whose redirects count in the rate limit like any other call.
	limited := *httpClient
	limited.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("TVmaze redirects too many times")
		}
		return client.waitForTurn(request.Context())
	}
	client.httpClient = &limited
	return client
}

type showResponse struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Premiered string   `json:"premiered"`
	Genres    []string `json:"genres"`
	Summary   string   `json:"summary"`
	Image     struct {
		Medium string `json:"medium"`
	} `json:"image"`
	Externals struct {
		IMDB string `json:"imdb"`
		TVDB int    `json:"thetvdb"`
	} `json:"externals"`
}

type episodeResponse struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Season  int    `json:"season"`
	Number  int    `json:"number"` // null for a special
	AirDate string `json:"airdate"`
	Summary string `json:"summary"`
}

func (response showResponse) show() tv.Show {
	show := tv.Show{
		// TVmaze has one name for a show and no translations.
		Provider: media.ProviderTVmaze, ID: response.ID, Name: response.Name, OriginalName: response.Name,
		FirstAirDate: response.Premiered, PosterPath: response.Image.Medium,
		Overview: plainText(response.Summary),
	}
	for _, genre := range response.Genres {
		show.Genres = append(show.Genres, tv.Genre{Name: genre})
	}
	return show
}

// Provider identifies the IDs this client returns.
func (client *Client) Provider() media.Provider {
	return media.ProviderTVmaze
}

// SearchTV returns up to ten shows, the most relevant first. TVmaze cannot
// filter by year or adult content and has no translations.
func (client *Client) SearchTV(
	ctx context.Context, query string, _ int, _ string, _ bool,
) ([]tv.Show, error) {
	results, err := load[[]struct {
		Show showResponse `json:"show"`
	}](ctx, client, "/search/shows?"+url.Values{"q": {query}}.Encode())
	if err != nil {
		return nil, err
	}
	shows := make([]tv.Show, len(results))
	for index, result := range results {
		shows[index] = result.Show.show()
	}
	return shows, nil
}

func (client *Client) ShowDetails(ctx context.Context, id int, _ string) (tv.Show, error) {
	response, err := load[showResponse](ctx, client, fmt.Sprintf("/shows/%d", id))
	return response.show(), err
}

// ShowExternalIDs returns the IDs that link a show to other databases.
func (client *Client) ShowExternalIDs(ctx context.Context, id int) (tv.ExternalIDs, error) {
	response, err := load[showResponse](ctx, client, fmt.Sprintf("/shows/%d", id))
	return tv.ExternalIDs(response.Externals), err
}

// LookupShow finds the show with an IMDb or TheTVDB ID, if TVmaze knows it.
func (client *Client) LookupShow(
	ctx context.Context, identifier media.Identifier, _ string,
) (tv.Show, bool, error) {
	parameter := "imdb"
	if identifier.Source == media.TVDB {
		parameter = "thetvdb"
	}
	response, err := load[showResponse](ctx, client, "/lookup/shows?"+url.Values{parameter: {identifier.Value}}.Encode())
	var refusal *Error
	if errors.As(err, &refusal) && refusal.StatusCode == http.StatusNotFound {
		return tv.Show{}, false, nil
	}
	return response.show(), err == nil, err
}

// ShowAliases returns the other names of a show, in any country.
func (client *Client) ShowAliases(ctx context.Context, id int) ([]string, error) {
	response, err := load[[]struct {
		Name string `json:"name"`
	}](ctx, client, fmt.Sprintf("/shows/%d/akas", id))
	var names []string
	for _, alias := range response {
		names = append(names, alias.Name)
	}
	return names, err
}

// ShowSeasons returns the seasons that have numbered episodes. There is no
// season 0: TVmaze does not number specials.
func (client *Client) ShowSeasons(ctx context.Context, id int, _ string) ([]tv.Season, error) {
	episodes, err := client.episodes(ctx, id)
	if err != nil {
		return nil, err
	}
	var seasons []tv.Season
	for _, episode := range episodes {
		if last := len(seasons) - 1; last >= 0 && seasons[last].SeasonNumber == episode.SeasonNumber {
			seasons[last].EpisodeCount++
			continue
		}
		seasons = append(seasons, tv.Season{
			Name: fmt.Sprintf("Season %d", episode.SeasonNumber), SeasonNumber: episode.SeasonNumber, EpisodeCount: 1,
		})
	}
	return seasons, nil
}

func (client *Client) SeasonEpisodes(ctx context.Context, id, season int, _ string) ([]tv.Episode, error) {
	episodes, err := client.episodes(ctx, id)
	return slices.DeleteFunc(episodes, func(episode tv.Episode) bool {
		return episode.SeasonNumber != season
	}), err
}

// episodes returns the numbered episodes of a show in order. One request for
// all of them spares the rate limit a request for each file.
func (client *Client) episodes(ctx context.Context, id int) ([]tv.Episode, error) {
	response, err := load[[]episodeResponse](ctx, client, fmt.Sprintf("/shows/%d/episodes", id))
	if err != nil {
		return nil, err
	}
	episodes := make([]tv.Episode, 0, len(response))
	for _, episode := range response {
		if episode.Number <= 0 {
			continue
		}
		episodes = append(episodes, tv.Episode{
			ID: episode.ID, Name: episode.Name, SeasonNumber: episode.Season, EpisodeNumber: episode.Number,
			AirDate: episode.AirDate, Overview: plainText(episode.Summary),
		})
	}
	slices.SortStableFunc(episodes, func(left, right tv.Episode) int {
		return cmp.Or(cmp.Compare(left.SeasonNumber, right.SeasonNumber),
			cmp.Compare(left.EpisodeNumber, right.EpisodeNumber))
	})
	return episodes, nil
}

// load returns the decoded response of path, which callers must not modify.
func load[T any](ctx context.Context, client *Client, path string) (T, error) {
	var result T
	if cached, found := client.cached(path); found {
		return cached.(T), nil
	}
	value, _ := client.requests.LoadOrStore(path, make(chan struct{}, 1))
	lock := value.(chan struct{})
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	if cached, found := client.cached(path); found {
		return cached.(T), nil
	}
	if err := client.recentFailure(path); err != nil {
		return result, err
	}
	body, err := client.get(ctx, path)
	if err == nil {
		if err = json.Unmarshal(body, &result); err != nil {
			err = fmt.Errorf("decode TVmaze response: %w", err)
		}
	}
	client.cacheMu.Lock()
	defer client.cacheMu.Unlock()
	if err == nil {
		client.cache[path] = result
	} else if ctx.Err() == nil { // giving up is up to each caller
		client.failures[path] = failedLoad{err: err, time: time.Now()}
	}
	return result, err
}

func (client *Client) recentFailure(path string) error {
	client.cacheMu.RLock()
	defer client.cacheMu.RUnlock()
	if latest := client.failures[path]; time.Since(latest.time) < failureLife {
		return latest.err
	}
	return nil
}

func (client *Client) cached(path string) (any, bool) {
	client.cacheMu.RLock()
	defer client.cacheMu.RUnlock()
	value, found := client.cache[path]
	return value, found
}

func (client *Client) get(ctx context.Context, path string) ([]byte, error) {
	timeouts := 0
	for attempt := 1; ; attempt++ {
		if err := client.waitForTurn(ctx); err != nil {
			return nil, err
		}
		body, delay, err := client.request(ctx, path, attempt)
		var failed net.Error
		if errors.As(err, &failed) && failed.Timeout() {
			timeouts++
		}
		if err == nil || delay == 0 || attempt == maxAttempts || timeouts == maxTimeouts || ctx.Err() != nil {
			return body, err
		}
		if err := wait(ctx, delay); err != nil {
			return nil, err
		}
	}
}

// request makes one call. After a failure worth a retry, it also returns how
// long to wait before that.
func (client *Client) request(ctx context.Context, path string, attempt int) ([]byte, time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.baseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "FileGot")
	transient := time.Duration(attempt) * 250 * time.Millisecond

	response, err := client.httpClient.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, 0, ctx.Err()
		}
		return nil, transient, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return nil, transient, err
	}
	if len(body) > maxResponse {
		return nil, 0, errors.New("the TVmaze response is too large")
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return body, 0, nil
	}

	failure := &Error{StatusCode: response.StatusCode}
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		failure.Message = payload.Message
	}
	switch {
	case response.StatusCode == http.StatusTooManyRequests:
		delay := time.Second << attempt
		if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 {
			delay = time.Duration(min(seconds, int(maxRetryAfter/time.Second))) * time.Second
		}
		return nil, delay, failure
	case response.StatusCode >= 500:
		return nil, transient, failure
	}
	return nil, 0, failure
}

// waitForTurn delays a call that would exceed the rate limit. A call only takes
// a place once its wait is over, so a cancelled one leaves none behind.
func (client *Client) waitForTurn(ctx context.Context) error {
	for ctx.Err() == nil {
		delay := client.takeTurn()
		if delay <= 0 {
			return nil
		}
		if err := wait(ctx, delay); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// takeTurn records a call if the rate limit has room for it, and otherwise
// returns how long it has to wait before it tries again.
func (client *Client) takeTurn() time.Duration {
	client.rateMu.Lock()
	defer client.rateMu.Unlock()
	now := time.Now()
	if len(client.calls) == rateCalls {
		if delay := client.calls[0].Add(rateWindow).Sub(now); delay > 0 {
			return delay
		}
		client.calls = client.calls[1:]
	}
	client.calls = append(client.calls, now)
	return 0
}

func wait(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// plainText reads a summary, which is a fragment of HTML.
func plainText(summary string) string {
	text := breakPattern.ReplaceAllString(summary, " ")
	text = html.UnescapeString(tagPattern.ReplaceAllString(text, ""))
	return strings.Join(strings.Fields(text), " ")
}
