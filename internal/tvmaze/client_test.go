package tvmaze

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/TheGeeKing/FileGot/internal/media"
	"github.com/TheGeeKing/FileGot/internal/tv"
)

// These bodies are shortened responses of the live API.
const (
	searchBody = `[
		{"score":0.89,"show":{"id":180,"url":"https://www.tvmaze.com/shows/180/firefly","name":"Firefly",
			"language":"English","genres":["Drama","Science-Fiction"],"premiered":"2002-09-20",
			"image":{"medium":"https://static.tvmaze.com/m/2600.jpg","original":"https://static.tvmaze.com/o/2600.jpg"},
			"summary":"<p>A <b>renegade</b> crew &amp; a ship.</p>"}},
		{"score":0.68,"show":{"id":41101,"name":"Firefly Lane","language":null,"genres":[],"premiered":null,
			"image":null,"summary":null}}]`
	episodesBody = `[
		{"id":2,"name":"Two","season":1,"number":2,"type":"regular","airdate":"2002-09-27","summary":"<p>Second.</p>"},
		{"id":1,"name":"One","season":1,"number":1,"type":"regular","airdate":"2002-09-20","summary":null},
		{"id":9,"name":"Making of","season":1,"number":null,"type":"insignificant_special","airdate":"","summary":null},
		{"id":3,"name":"Three","season":2,"number":1,"type":"regular","airdate":"","summary":null}]`
)

func fixtureClient(t *testing.T, bodies map[string]string) (*Client, *[]*http.Request) {
	t.Helper()
	var requests []*http.Request
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests = append(requests, request)
		body, found := bodies[request.URL.RequestURI()]
		if !found {
			writer.WriteHeader(http.StatusNotFound)
			body = `{"name":"Not Found","message":"Unknown show","code":0,"status":404}`
		}
		_, _ = io.WriteString(writer, body)
	}))
	t.Cleanup(server.Close)
	return NewWithHTTPClient(server.URL, server.Client()), &requests
}

func TestSearchConvertsShows(t *testing.T) {
	client, requests := fixtureClient(t, map[string]string{"/search/shows?q=fire+fly": searchBody})
	got, err := client.SearchTV(context.Background(), "fire fly", 2002, "fr-FR", true)
	if err != nil {
		t.Fatal(err)
	}
	want := []tv.Show{
		{
			Provider: media.ProviderTVmaze, ID: 180, Name: "Firefly", OriginalName: "Firefly", FirstAirDate: "2002-09-20",
			PosterPath: "https://static.tvmaze.com/m/2600.jpg", Overview: "A renegade crew & a ship.",
			Genres: []tv.Genre{{Name: "Drama"}, {Name: "Science-Fiction"}},
		},
		{Provider: media.ProviderTVmaze, ID: 41101, Name: "Firefly Lane", OriginalName: "Firefly Lane"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("shows = %#v\nwant %#v", got, want)
	}
	request := (*requests)[0]
	if agent := request.UserAgent(); agent != "FileGot" {
		t.Errorf("User-Agent = %q, want FileGot alone", agent)
	}
	if request.Header.Get("Authorization") != "" {
		t.Error("TVmaze received credentials")
	}
}

func TestSeasonsAndEpisodesComeFromOneRequest(t *testing.T) {
	client, requests := fixtureClient(t, map[string]string{"/shows/180/episodes": episodesBody})
	ctx := context.Background()
	seasons, err := client.ShowSeasons(ctx, 180, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	wantSeasons := []tv.Season{
		{Name: "Season 1", SeasonNumber: 1, EpisodeCount: 2},
		{Name: "Season 2", SeasonNumber: 2, EpisodeCount: 1},
	}
	if !reflect.DeepEqual(seasons, wantSeasons) {
		t.Errorf("seasons = %#v, want %#v", seasons, wantSeasons)
	}
	episodes, err := client.SeasonEpisodes(ctx, 180, 1, "en-US")
	if err != nil {
		t.Fatal(err)
	}
	wantEpisodes := []tv.Episode{
		{ID: 1, Name: "One", SeasonNumber: 1, EpisodeNumber: 1, AirDate: "2002-09-20"},
		{ID: 2, Name: "Two", SeasonNumber: 1, EpisodeNumber: 2, AirDate: "2002-09-27", Overview: "Second."},
	}
	if !reflect.DeepEqual(episodes, wantEpisodes) {
		t.Errorf("episodes = %#v, want %#v", episodes, wantEpisodes)
	}
	if missing, err := client.SeasonEpisodes(ctx, 180, 7, "en-US"); err != nil || len(missing) != 0 {
		t.Errorf("missing season = %#v, %v; want none", missing, err)
	}
	if len(*requests) != 1 {
		t.Errorf("made %d requests, want 1", len(*requests))
	}
}

func TestShowDetailsAndAliases(t *testing.T) {
	client, _ := fixtureClient(t, map[string]string{
		"/shows/180":      `{"id":180,"name":"Firefly","premiered":"2002-09-20"}`,
		"/shows/180/akas": `[{"name":"Светлячок","country":{"code":"RU"}},{"name":"Firefly: Der Aufbruch","country":null}]`,
	})
	show, err := client.ShowDetails(context.Background(), 180, "en-US")
	if err != nil || show.ID != 180 || show.Name != "Firefly" {
		t.Errorf("show = %#v, %v", show, err)
	}
	aliases, err := client.ShowAliases(context.Background(), 180)
	if want := []string{"Светлячок", "Firefly: Der Aufbruch"}; err != nil || !reflect.DeepEqual(aliases, want) {
		t.Errorf("aliases = %q, %v; want %q", aliases, err, want)
	}

	_, err = client.ShowDetails(context.Background(), 5, "en-US")
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 || !strings.Contains(err.Error(), "TVmaze") {
		t.Errorf("unknown show error = %v", err)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (trip roundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return trip(request)
}

func respond(status int, body, retryAfter string) *http.Response {
	response := &http.Response{
		StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)),
	}
	if retryAfter != "" {
		response.Header.Set("Retry-After", retryAfter)
	}
	return response
}

// The tests below run on the fake clock of synctest.

func TestRateLimitedRequestsAreRetriedAfterAPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				calls++
				switch calls {
				case 1:
					return respond(429, "", ""), nil
				case 2:
					return respond(429, "", "7"), nil
				}
				return respond(200, `{"id":1,"name":"Show"}`, ""), nil
			})})
		start := time.Now()
		show, err := client.ShowDetails(t.Context(), 1, "")
		if err != nil || show.Name != "Show" {
			t.Fatalf("show = %#v, %v", show, err)
		}
		if waited := time.Since(start); waited < 9*time.Second || waited > 15*time.Second {
			t.Errorf("waited %s, want a few seconds and then the 7 asked for", waited)
		}
	})
}

func TestRateLimitBackoffIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				calls++
				return respond(429, "", "86400"), nil
			})})
		start := time.Now()
		_, err := client.ShowDetails(t.Context(), 1, "")
		if err == nil || !strings.Contains(err.Error(), "too many requests") {
			t.Errorf("error = %v, want the rate limit", err)
		}
		if waited := time.Since(start); calls < 2 || calls > 5 || waited > time.Minute {
			t.Errorf("gave up after %d calls and %s", calls, waited)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start = time.Now()
		if _, err := client.ShowDetails(ctx, 2, ""); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cancelled backoff error = %v", err)
		}
		if waited := time.Since(start); waited > time.Second {
			t.Errorf("cancellation took %s", waited)
		}
	})
}

func TestRequestsStayWithinTheRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var times []time.Time
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				times = append(times, time.Now())
				return respond(200, `[]`, ""), nil
			})})
		for id := range 50 {
			if _, err := client.ShowAliases(t.Context(), id+1); err != nil {
				t.Fatal(err)
			}
		}
		if len(times) != 50 {
			t.Fatalf("made %d requests, want 50", len(times))
		}
		for index := 20; index < len(times); index++ {
			if window := times[index].Sub(times[index-20]); window < 10*time.Second {
				t.Fatalf("requests %d to %d took %s, more than 20 in 10 seconds", index-19, index+1, window)
			}
		}
		if times[19].Sub(times[0]) > time.Second {
			t.Error("a small batch is slowed down")
		}
	})
}

func TestLookupFollowsTheRedirectWithinTheRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var requested []string
		var times []time.Time
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(request *http.Request) (*http.Response, error) {
				times = append(times, time.Now())
				requested = append(requested, request.URL.RequestURI())
				if request.UserAgent() != "FileGot" {
					t.Errorf("User-Agent = %q", request.UserAgent())
				}
				switch {
				case strings.HasSuffix(request.URL.RawQuery, "=404"):
					return respond(404, "null", ""), nil
				case request.URL.Path == "/lookup/shows":
					response := respond(301, "", "")
					response.Header.Set("Location", "https://tvmaze.test/shows/169")
					return response, nil
				}
				return respond(200, `{"id":169,"name":"Breaking Bad"}`, ""), nil
			})})
		for index := range 15 {
			identifier := media.Identifier{Source: media.TVDB, Value: fmt.Sprint(index + 1)}
			if index == 0 {
				identifier = media.Identifier{Source: media.IMDB, Value: "tt0903747"}
			}
			show, found, err := client.LookupShow(t.Context(), identifier, "")
			if err != nil || !found || show.ID != 169 || show.Provider != media.ProviderTVmaze {
				t.Fatalf("lookup = %#v, %t, %v", show, found, err)
			}
		}
		if requested[0] != "/lookup/shows?imdb=tt0903747" || requested[2] != "/lookup/shows?thetvdb=2" {
			t.Errorf("requests = %q", requested)
		}
		if len(times) != 30 || times[20].Sub(times[0]) < 10*time.Second {
			t.Errorf("redirects do not count in the rate limit: %d requests", len(times))
		}
		if _, found, err := client.LookupShow(t.Context(), media.Identifier{Source: media.TVDB, Value: "404"}, ""); found || err != nil {
			t.Errorf("unknown ID = %t, %v; want not found without an error", found, err)
		}
	})
}

func TestTransientServerErrorsAreRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				if calls++; calls < 3 {
					return respond(503, "<html>Unavailable</html>", ""), nil
				}
				return respond(200, `{"id":1,"name":"Show"}`, ""), nil
			})})
		if show, err := client.ShowDetails(t.Context(), 1, ""); err != nil || show.Name != "Show" || calls != 3 {
			t.Errorf("show = %#v, %v after %d calls", show, err, calls)
		}
	})
}

func TestMalformedJSONIsAnErrorWithoutARetry(t *testing.T) {
	for _, body := range []string{`{"id":1,`, `<html>`, `{"id":"one"}`, ``} {
		calls := 0
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				calls++
				return respond(200, body, ""), nil
			})})
		_, err := client.ShowDetails(t.Context(), 1, "")
		if err == nil || !strings.Contains(err.Error(), "decode TVmaze response") || calls != 1 {
			t.Errorf("body %q: error = %v after %d calls", body, err, calls)
		}
	}
}

func TestHangingServerFailsSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		transport := newTransport()
		// A server that accepts connections and never answers.
		transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
			calls++
			local, remote := net.Pipe()
			go func() { _, _ = io.Copy(io.Discard, remote) }()
			return local, nil
		}
		client := NewWithHTTPClient("http://tvmaze.test", &http.Client{Transport: transport})
		start := time.Now()
		_, err := client.ShowDetails(t.Context(), 1, "")
		var timeout net.Error
		if !errors.As(err, &timeout) || !timeout.Timeout() {
			t.Errorf("error = %v, want a timeout", err)
		}
		if waited := time.Since(start); calls != 2 || waited > 45*time.Second {
			t.Errorf("gave up after %d calls and %s", calls, waited)
		}
	})
}

func TestFilesOfAShowShareAFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls, broken := 0, true
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				calls++
				if broken {
					return respond(503, "", ""), nil
				}
				return respond(200, `[]`, ""), nil
			})})
		var wait sync.WaitGroup
		for range 4 {
			wait.Go(func() {
				for range 2 {
					if _, err := client.SeasonEpisodes(t.Context(), 1, 1, ""); err == nil {
						t.Error("no error")
					}
				}
			})
		}
		wait.Wait()
		if calls != maxAttempts {
			t.Errorf("made %d calls for 8 files, want %d", calls, maxAttempts)
		}

		broken = false
		time.Sleep(failureLife)
		if _, err := client.SeasonEpisodes(t.Context(), 1, 1, ""); err != nil {
			t.Errorf("a later retry repeats the old failure: %v", err)
		}
	})
}

func TestCancellationIsNotShared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(request *http.Request) (*http.Response, error) {
				select {
				case <-time.After(3 * time.Second):
					return respond(200, `{"id":1,"name":"Show"}`, ""), nil
				case <-request.Context().Done():
					return nil, request.Context().Err()
				}
			})})
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		go func() { _, _ = client.ShowDetails(ctx, 1, "") }()
		synctest.Wait()
		if show, err := client.ShowDetails(t.Context(), 1, ""); err != nil || show.Name != "Show" {
			t.Errorf("show = %#v, %v after another caller gave up", show, err)
		}
	})
}

func TestCancelledWaitsFreeTheirTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) { return respond(200, `[]`, ""), nil })})
		start := time.Now()
		for id := range rateCalls {
			if _, err := client.ShowAliases(t.Context(), id+1); err != nil {
				t.Fatal(err)
			}
		}
		cancelled, cancel := context.WithCancel(t.Context())
		var wait sync.WaitGroup
		for id := range 60 {
			wait.Go(func() { _, _ = client.ShowAliases(cancelled, id+100) })
		}
		synctest.Wait()
		cancel()
		wait.Wait()
		if _, err := client.ShowAliases(t.Context(), 1000); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited != rateWindow {
			t.Errorf("the next call waited %s, want %s", waited, rateWindow)
		}
	})
}

func TestConcurrentRequestsStayWithinTheRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mutex sync.Mutex
		var times []time.Time
		client := NewWithHTTPClient("https://tvmaze.test", &http.Client{Transport: roundTripper(
			func(*http.Request) (*http.Response, error) {
				mutex.Lock()
				defer mutex.Unlock()
				times = append(times, time.Now())
				return respond(200, `[]`, ""), nil
			})})
		var wait sync.WaitGroup
		for id := range 50 {
			wait.Go(func() { _, _ = client.ShowAliases(t.Context(), id+1) })
		}
		wait.Wait()
		for index := rateCalls; index < len(times); index++ {
			if window := times[index].Sub(times[index-rateCalls]); window < rateWindow {
				t.Fatalf("%d requests within %s", rateCalls+1, window)
			}
		}
		if last := times[len(times)-1].Sub(times[0]); len(times) != 50 || last != 2*rateWindow {
			t.Errorf("%d requests took %s, want 50 in %s", len(times), last, 2*rateWindow)
		}
	})
}
