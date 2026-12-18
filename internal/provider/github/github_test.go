package github_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/giantswarm/gitops-commit/forge"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/giantswarm/workspace-manager/internal/provider"
	"github.com/giantswarm/workspace-manager/internal/provider/github"
	"github.com/giantswarm/workspace-manager/internal/provider/github/githubtest"
	"github.com/giantswarm/workspace-manager/internal/provider/providertest"
)

func instance(t *testing.T, s *githubtest.Server) provider.Kind {
	t.Helper()
	k, err := github.Factory(github.Options{Clock: s.Clock})(s.Values())
	require.NoError(t, err)
	return k
}

// credential is the owner's sync credential against the stub.
func credential(t *testing.T, k provider.Kind, s *githubtest.Server, owner string) oauth2.TokenSource {
	t.Helper()
	cred, err := k.SyncCredential(context.Background(), s.Secrets(), owner)
	require.NoError(t, err)
	return cred
}

func TestListsAUserAccountAcrossPages(t *testing.T) {
	s := githubtest.NewServer(t)
	s.User("someone")
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		s.Put(provider.Item{Owner: "someone", Name: name, LastChange: time.Now()})
	}
	k := instance(t, s)
	items, err := k.List(context.Background(), credential(t, k, s, "someone"), "someone")
	require.NoError(t, err)
	assert.Len(t, items, 5)
	assert.Equal(t, 3, s.Listed(), "three pages of %d", githubtest.DefaultPageSize)
}

func TestServesHundredsOfRepositoriesFromTheCache(t *testing.T) {
	s := githubtest.NewServer(t)
	s.PageSize = 100
	for i := range 500 {
		s.Put(provider.Item{Owner: "acme", Name: fmt.Sprintf("repo-%03d", i), SizeKiB: int64(i + 1), LastChange: time.Now()})
	}
	k := instance(t, s)
	cred := credential(t, k, s, "acme")

	items, err := k.List(context.Background(), cred, "acme")
	require.NoError(t, err)
	require.Len(t, items, 500)
	for i, it := range items {
		assert.EqualValues(t, i+1, it.SizeKiB, "%s carries its size", it.Name)
	}
	assert.Equal(t, 5, s.Listed(), "five pages of 100")
	assert.Equal(t, 7, s.Requests(), "the installation, its token and five pages")

	for range 20 {
		again, err := k.List(context.Background(), cred, "acme")
		require.NoError(t, err)
		assert.Len(t, again, 500)
	}
	assert.Equal(t, 5, s.Listed(), "served from the cache after one listing")

	s.Clock.Advance(provider.ListingFreshness)
	_, err = k.List(context.Background(), cred, "acme")
	require.NoError(t, err)
	assert.Equal(t, 10, s.Listed(), "listed again once the freshness passed")
	assert.Equal(t, 1, s.Minted(), "on the same installation token")
}

func TestATopicGainedIsSelectedByTheNextListing(t *testing.T) {
	s := githubtest.NewServer(t)
	s.Put(provider.Item{Owner: "acme", Name: "docs", LastChange: time.Now()})
	k := instance(t, s)
	cred := credential(t, k, s, "acme")
	src := provider.Source{Owner: "acme", Topics: []string{"platform"}}

	items, err := k.List(context.Background(), cred, "acme")
	require.NoError(t, err)
	assert.Empty(t, provider.Select(items, src), "no topic yet")

	s.Put(provider.Item{Owner: "acme", Name: "docs", Topics: []string{"platform"}, LastChange: time.Now()})
	items, err = k.List(context.Background(), cred, "acme")
	require.NoError(t, err)
	selected := provider.Select(items, src)
	require.Len(t, selected, 1)
	assert.Equal(t, "acme/docs", selected[0].Key())
}

func TestRenewsTheInstallationTokenBeforeExpiry(t *testing.T) {
	s := githubtest.NewServer(t)
	s.Put(provider.Item{Owner: "acme", Name: "api"})
	type listingKey struct{}
	var mintingListings []string
	client := &http.Client{Transport: roundTripperFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method == http.MethodPost {
			listing, _ := request.Context().Value(listingKey{}).(string)
			mintingListings = append(mintingListings, listing)
		}
		return http.DefaultTransport.RoundTrip(request)
	})}
	k, err := github.Factory(github.Options{Clock: s.Clock, HTTP: client})(s.Values())
	require.NoError(t, err)
	cred := credential(t, k, s, "acme")
	list := func(name string) {
		t.Helper()
		ctx := context.WithValue(t.Context(), listingKey{}, name)
		_, err := k.List(ctx, cred, "acme")
		require.NoError(t, err)
	}

	list("first listing")
	s.Clock.Advance(30 * time.Minute)
	list("cached token")
	assert.Equal(t, 1, s.Minted(), "the hour-long token serves half an hour in")
	s.Clock.Advance(26 * time.Minute)
	list("renewal")
	assert.Equal(t, 2, s.Minted(), "renewed five minutes before its expiry")
	assert.Equal(t, 3, s.Listed(), "each listing after the freshness passed went to the API")
	require.Equal(t, []string{"first listing", "renewal"}, mintingListings)
}

func TestNotInstalled(t *testing.T) {
	s := githubtest.NewServer(t)
	k := instance(t, s)
	_, err := k.List(context.Background(), credential(t, k, s, "nobody"), "nobody")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the GitHub App 4242 is not installed on nobody")
}

func TestRefusesAnotherOwnersCredential(t *testing.T) {
	s := githubtest.NewServer(t)
	s.Put(provider.Item{Owner: "acme", Name: "api"})
	s.Put(provider.Item{Owner: "umbrella", Name: "theirs"})
	k := instance(t, s)
	_, err := k.List(context.Background(), credential(t, k, s, "umbrella"), "acme")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "listing acme: the credential is the App's installation on umbrella")
}

func TestMissingPrivateKey(t *testing.T) {
	s := githubtest.NewServer(t)
	k := instance(t, s)
	_, err := k.SyncCredential(context.Background(), providertest.Secrets{}, "acme")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Secret github-app/private-key")
}

func TestRateLimits(t *testing.T) {
	setup := func(t *testing.T) (*githubtest.Server, provider.Kind, oauth2.TokenSource) {
		t.Helper()
		s := githubtest.NewServer(t)
		s.Put(provider.Item{Owner: "acme", Name: "api"})
		k := instance(t, s)
		cred := credential(t, k, s, "acme")
		// The token is minted ahead, so the limits below hit the listing.
		_, err := cred.Token()
		require.NoError(t, err)
		return s, k, cred
	}

	t.Run("a secondary limit's Retry-After is waited out", func(t *testing.T) {
		s, k, cred := setup(t)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"7"}}, Message: "You have exceeded a secondary rate limit."})
		items, err := k.List(context.Background(), cred, "acme")
		require.NoError(t, err)
		assert.Len(t, items, 1)
		assert.Equal(t, []time.Duration{7 * time.Second}, s.Clock.Slept())
	})

	t.Run("the primary limit's reset is waited for", func(t *testing.T) {
		s, k, cred := setup(t)
		reset := s.Clock.Now().Add(42 * time.Second)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusForbidden, Header: http.Header{
			"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
		}, Message: "API rate limit exceeded for installation ID 1."})
		_, err := k.List(context.Background(), cred, "acme")
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{43 * time.Second}, s.Clock.Slept(), "a second past the reset")
	})

	t.Run("a repeated secondary limit without headers backs off", func(t *testing.T) {
		s, k, cred := setup(t)
		s.LimitNext(2, githubtest.Limit{Status: http.StatusForbidden, Message: "You have exceeded a secondary rate limit. Please wait a few minutes before you try again."})
		_, err := k.List(t.Context(), cred, "acme")
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{time.Minute, 2 * time.Minute}, s.Clock.Slept())
	})

	t.Run("a Retry-After HTTP date is waited out", func(t *testing.T) {
		s, k, cred := setup(t)
		retryAt := s.Clock.Now().Add(13 * time.Second).UTC().Format(http.TimeFormat)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {retryAt}}})
		_, err := k.List(t.Context(), cred, "acme")
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{13 * time.Second}, s.Clock.Slept())
	})

	t.Run("a reset too far off fails with the limit", func(t *testing.T) {
		s, k, cred := setup(t)
		reset := s.Clock.Now().Add(40 * time.Minute)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusForbidden, Header: http.Header{
			"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {strconv.FormatInt(reset.Unix(), 10)},
		}, Message: "API rate limit exceeded for installation ID 1."})
		_, err := k.List(context.Background(), cred, "acme")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "403 Forbidden API rate limit exceeded for installation ID 1. (rate limit resets in 40m1s)")
		assert.Empty(t, s.Clock.Slept())
	})

	t.Run("retries end", func(t *testing.T) {
		s, k, cred := setup(t)
		s.LimitNext(4, githubtest.Limit{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"1"}}, Message: "Slow down."})
		_, err := k.List(context.Background(), cred, "acme")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "429 Too Many Requests Slow down. (rate limit resets in 1s)")
		assert.Len(t, s.Clock.Slept(), 3)
	})

	t.Run("a context cancelled during the wait ends it", func(t *testing.T) {
		s := githubtest.NewServer(t)
		s.Put(provider.Item{Owner: "acme", Name: "api"})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// The limited answer cancels the context, before the wait it asks for.
		hc := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			resp, err := http.DefaultTransport.RoundTrip(r)
			if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
				cancel()
			}
			return resp, err
		})}
		k, err := github.Factory(github.Options{HTTP: hc, Clock: s.Clock})(s.Values())
		require.NoError(t, err)
		cred := credential(t, k, s, "acme")
		_, err = cred.Token()
		require.NoError(t, err)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusTooManyRequests, Header: http.Header{"Retry-After": {"30"}}, Message: "Slow down."})
		_, err = k.List(ctx, cred, "acme")
		require.ErrorIs(t, err, context.Canceled)
		assert.Empty(t, s.Clock.Slept())
	})

	t.Run("a forbidden answer without a limit is not retried", func(t *testing.T) {
		s, k, cred := setup(t)
		s.LimitNext(1, githubtest.Limit{Status: http.StatusForbidden, Message: "Resource not accessible by integration"})
		_, err := k.List(context.Background(), cred, "acme")
		var authError *forge.AuthError
		require.ErrorAs(t, err, &authError)
		assert.Equal(t, http.StatusForbidden, authError.Status)
		assert.NotContains(t, err.Error(), "rate limit")
		assert.Empty(t, s.Clock.Slept())
	})
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicGitHubUploadHost(t *testing.T) {
	for _, test := range []struct {
		name, web, api string
		wantUpload     bool
	}{
		{name: "public GitHub", wantUpload: true},
		{name: "enterprise", web: "https://ghe.example.com"},
		{name: "separate enterprise API", web: "https://ghe.example.com", api: "https://api.ghe.example.com"},
		{name: "custom API", web: "https://github.com", api: "https://api.example.com"},
		{name: "insecure GitHub URL", web: "http://github.com"},
	} {
		t.Run(test.name, func(t *testing.T) {
			kind, err := github.New(github.Values{
				URL: test.web, APIURL: test.api,
				App: github.AppValues{ID: "1", PrivateKey: provider.SecretRef{Name: "a", Key: "k"}},
			}, github.Options{})
			require.NoError(t, err)
			var uploads []provider.Host
			for _, host := range kind.Hosts().API {
				if host.Name == "uploads.github.com" {
					uploads = append(uploads, host)
				}
			}
			if test.wantUpload {
				require.Equal(t, []provider.Host{{Name: "uploads.github.com", Scheme: provider.SchemeBearer}}, uploads)
			} else {
				require.Empty(t, uploads)
			}
		})
	}
}

func TestEnterpriseServer(t *testing.T) {
	k, err := github.New(github.Values{
		URL: "https://ghe.example.com/",
		App: github.AppValues{ID: "1", PrivateKey: provider.SecretRef{Name: "a", Key: "k"}},
	}, github.Options{})
	require.NoError(t, err)
	assert.Equal(t, provider.Hosts{
		Git: []provider.Host{{Name: "ghe.example.com", Scheme: provider.SchemeBasic, User: "x-access-token"}},
		CLI: "gh",
	}, k.Hosts(), "the API under the git host takes the git host's one credential")
}

func TestRefusesInvalidValues(t *testing.T) {
	_, err := github.New(github.Values{URL: "ghe.example.com"}, github.Options{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `url must be an absolute http(s) URL, got "ghe.example.com"`)

	_, err = github.New(github.Values{}, github.Options{})
	require.Error(t, err)
	assert.Equal(t, "values: app.id, app.privateKey.key, app.privateKey.name required", err.Error())
}

// org is an organization of n repositories, r0000 on, every one of them read
// by the person whose token it returns, listed 100 a page.
func org(t *testing.T, n int) (*githubtest.Server, provider.Kind, oauth2.TokenSource) {
	t.Helper()
	s := githubtest.NewServer(t)
	s.PageSize = 100
	reads := make([]string, n)
	for i := range n {
		name := fmt.Sprintf("r%04d", i)
		s.Put(provider.Item{Owner: "acme", Name: name})
		reads[i] = "acme/" + name
	}
	return s, instance(t, s), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: s.Person(reads...)})
}

func names(n int) []string {
	out := make([]string, n)
	for i := range n {
		out[i] = fmt.Sprintf("r%04d", i)
	}
	return out
}

func TestReadableAsksForAFewRepositoriesOnTheirOwn(t *testing.T) {
	s, k, person := org(t, 2000)
	items, err := k.Readable(context.Background(), person, "acme", []string{"r0042", "R1999", "missing"})
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, "r0042", items[0].Name)
	assert.Equal(t, "r1999", items[1].Name, "names match whatever their case")
	assert.Equal(t, 0, s.Listed(), "no listing of the owner's 2,000 repositories")
	assert.Equal(t, 3, s.Requests(), "one request a name")
}

func TestReadableRetriesARateLimitWithoutTreatingItAsDenial(t *testing.T) {
	server, kind, person := org(t, 1)
	limit := githubtest.Limit{Status: http.StatusForbidden, Header: http.Header{"Retry-After": {"7"}}, Message: "API rate limit exceeded."}
	server.LimitNext(1, limit)
	items, err := kind.Readable(t.Context(), person, "acme", []string{"r0000"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "r0000", items[0].Name)
	assert.Equal(t, []time.Duration{7 * time.Second}, server.Clock.Slept())

	server.LimitNext(4, limit)
	_, err = kind.Readable(t.Context(), person, "acme", []string{"r0000"})
	require.ErrorContains(t, err, "rate limit resets in 7s")
}

func TestReadableKeepsTheCredentialOnTheConfiguredAPIOrigin(t *testing.T) {
	testCredential := t.Name()
	var redirected atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		writer.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(foreign.Close)

	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		assert.Equal(t, "Bearer "+testCredential, request.Header.Get("Authorization"))
		switch request.URL.Path {
		case "/forge/repos/acme/fleet":
			_, _ = fmt.Fprint(writer, `{"name":"fleet","default_branch":"main","size":12,"owner":{"login":"acme"}}`)
		case "/forge/repos/acme/moved":
			http.Redirect(writer, request, foreign.URL, http.StatusFound)
		default:
			t.Errorf("unexpected GitHub API path %s", request.URL.Path)
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	kind, err := github.New(github.Values{
		URL: "https://github.example", APIURL: api.URL + "/forge",
		App: github.AppValues{ID: "1", PrivateKey: provider.SecretRef{Name: "github", Key: "key"}},
	}, github.Options{})
	require.NoError(t, err)
	person := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: testCredential})
	items, err := kind.Readable(t.Context(), person, "acme", []string{"fleet"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "main", items[0].DefaultBranch)
	assert.EqualValues(t, 12, items[0].SizeKiB)

	_, err = kind.Readable(t.Context(), person, "acme", []string{"moved"})
	require.Error(t, err)
	assert.False(t, redirected.Load())
}

func TestReadableAsksConcurrently(t *testing.T) {
	s, k, person := org(t, 2000)
	s.Latency = 200 * time.Millisecond
	start := time.Now()
	items, err := k.Readable(context.Background(), person, "acme", names(40))
	require.NoError(t, err)
	assert.Len(t, items, 40)
	assert.Less(t, time.Since(start), 8*s.Latency, "40 requests in about five rounds, not 40 one after the other")
}

func TestReadableListsForMoreNamesThanAPageHolds(t *testing.T) {
	s, k, person := org(t, 2000)
	s.Latency = 200 * time.Millisecond
	start := time.Now()
	items, err := k.Readable(context.Background(), person, "acme", append(names(150), "missing"))
	require.NoError(t, err)
	assert.Len(t, items, 150)
	assert.Equal(t, 20, s.Listed(), "every page of the listing, once")
	assert.Equal(t, 20, s.Requests(), "and nothing else")
	assert.Less(t, time.Since(start), 10*s.Latency, "the pages after the first fetched concurrently, not 20 one after the other")
}

func TestListFollowsNextLinksWithoutALastOne(t *testing.T) {
	s := githubtest.NewServer(t)
	s.NoLastLink = true
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		s.Put(provider.Item{Owner: "acme", Name: name})
	}
	k := instance(t, s)
	items, err := k.List(context.Background(), credential(t, k, s, "acme"), "acme")
	require.NoError(t, err)
	assert.Len(t, items, 5)
	assert.Equal(t, 3, s.Listed())
}

func TestReadableEndsWithTheContext(t *testing.T) {
	s, k, person := org(t, 10)
	s.Latency = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := k.Readable(ctx, person, "acme", names(3))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Less(t, time.Since(start), 5*time.Second)
}

// TestIgnoresRetiredOAuth: an instance that still configures the retired
// OAuth client of the person's sign-in starts; muster holds the grant.
func TestIgnoresRetiredOAuth(t *testing.T) {
	_, err := github.Factory(github.Options{})([]byte(`{"app": {"id": "1", "privateKey": {"name": "gh", "key": "private-key"}}, "oauth": {"clientID": "Iv1.abc", "clientSecret": {"name": "gh", "key": "client-secret"}}}`))
	require.NoError(t, err)
}
