// Package github is the GitHub provider kind: github.com or a GitHub
// Enterprise Server. A GitHub App is the provider on an installation: its
// installation token on an owner is the sync credential, the installation's
// repositories are the listing, and its user-to-server token, muster's grant
// of the person, is the person's token. Only internal/provider/kinds imports
// this package.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/giantswarm/gitops-commit/forge"
	forgegithub "github.com/giantswarm/gitops-commit/forge/github"
	gogithub "github.com/google/go-github/v93/github"
	"golang.org/x/oauth2"
	"golang.org/x/sync/errgroup"

	"github.com/giantswarm/workspace-manager/internal/provider"
)

// KindName is the kind's name in the provider configuration.
const KindName = "github"

// Values are an instance's settings.
type Values struct {
	// URL is the web URL: https://github.com (the default) or a GitHub
	// Enterprise Server's. It is the git host.
	URL string `json:"url,omitempty"`
	// APIURL is the REST API's base URL. Empty derives it from URL:
	// https://api.github.com for github.com, `<url>/api/v3` otherwise.
	APIURL string `json:"apiURL,omitempty"`
	// App is the GitHub App the sync authenticates as.
	App AppValues `json:"app"`
	// OAuth is the retired OAuth client of the person's sign-in, ignored: the
	// person's token is muster's grant of the App. Accepted so a deployment
	// that still configures it starts.
	OAuth json.RawMessage `json:"oauth,omitempty"`
}

// AppValues identify the GitHub App.
type AppValues struct {
	// ID is the App's ID or client ID, the issuer of its JWTs.
	ID string `json:"id"`
	// PrivateKey is the App's PEM private key.
	PrivateKey provider.SecretRef `json:"privateKey"`
}

// Options are an instance's dependencies beyond its Values.
type Options struct {
	// HTTP is the client the API calls use; nil for http.DefaultClient.
	HTTP *http.Client
	// Clock is what the instance tells time and waits by; nil for the wall
	// clock.
	Clock provider.Clock
}

// Factory builds GitHub instances with o.
func Factory(o Options) provider.Factory {
	return func(raw json.RawMessage) (provider.Kind, error) {
		var v Values
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&v); err != nil {
			return nil, fmt.Errorf("values: %w", err)
		}
		return New(v, o)
	}
}

// Kind is a configured GitHub instance.
type Kind struct {
	v     Values
	web   *url.URL
	api   *url.URL
	http  *http.Client
	clock provider.Clock
	cache *provider.ListingCache
}

// New validates v and builds the instance.
func New(v Values, o Options) (*Kind, error) {
	if v.URL == "" {
		v.URL = "https://github.com"
	}
	web, err := parseBase("url", v.URL)
	if err != nil {
		return nil, err
	}
	if v.APIURL == "" {
		if web.Host == "github.com" {
			v.APIURL = "https://api.github.com"
		} else {
			v.APIURL = strings.TrimSuffix(web.String(), "/") + "/api/v3"
		}
	}
	api, err := parseBase("apiURL", v.APIURL)
	if err != nil {
		return nil, err
	}
	var missing []string
	for field, empty := range map[string]bool{
		"app.id":              v.App.ID == "",
		"app.privateKey.name": v.App.PrivateKey.Name == "",
		"app.privateKey.key":  v.App.PrivateKey.Key == "",
	} {
		if empty {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, fmt.Errorf("values: %s required", strings.Join(missing, ", "))
	}
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	if o.Clock == nil {
		o.Clock = provider.RealClock{}
	}
	client := *o.HTTP
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = rateLimitTransport{base: base, clock: o.Clock}
	return &Kind{v: v, web: web, api: api, http: &client, clock: o.Clock, cache: provider.NewListingCache(o.Clock)}, nil
}

func parseBase(field, raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("values: %s must be an absolute http(s) URL, got %q", field, raw)
	}
	return u, nil
}

// SecretRefs implements provider.Kind.
func (k *Kind) SecretRefs() []provider.SecretRef {
	return []provider.SecretRef{k.v.App.PrivateKey}
}

// Person implements provider.Kind: the login GET /user answers for the
// person's user-to-server token.
func (k *Kind) Person(ctx context.Context, cred oauth2.TokenSource) (string, error) {
	remote, err := k.remoteFor(ctx, cred)
	if err != nil {
		return "", err
	}
	login, err := remote.AuthenticatedUserLogin(ctx)
	return login, credentialError(err)
}

// Owners implements provider.Kind: the accounts of the App's installations
// the person's user-to-server token can access (GET /user/installations),
// which are the owners the App's installation token lists.
func (k *Kind) Owners(ctx context.Context, cred oauth2.TokenSource) ([]provider.Owner, error) {
	remote, err := k.remoteFor(ctx, cred)
	if err != nil {
		return nil, err
	}
	accounts, err := remote.ListUserInstallationAccounts(ctx)
	if err != nil {
		return nil, credentialError(err)
	}
	owners := make([]provider.Owner, 0, len(accounts))
	for _, account := range accounts {
		kind := provider.OwnerOrganization
		if account.Type == "User" {
			kind = provider.OwnerUser
		}
		owners = append(owners, provider.Owner{Name: account.Login, Kind: kind})
	}
	return owners, nil
}

// Hosts implements provider.Kind. git takes a token as the password of any
// user; `x-access-token` is the name GitHub documents for App tokens.
func (k *Kind) Hosts() provider.Hosts {
	h := provider.Hosts{
		Git: []provider.Host{{Name: k.web.Host, Scheme: provider.SchemeBasic, User: "x-access-token"}},
		CLI: "gh",
	}
	// A GitHub Enterprise Server serves its API under the git host
	// (`/api/v3`): one host takes one credential, and GitHub's API takes the
	// git host's Basic token too.
	if k.api.Host != k.web.Host {
		h.API = []provider.Host{{Name: k.api.Host, Scheme: provider.SchemeBearer}}
	}
	if k.web.Scheme == "https" && k.web.Host == "github.com" && k.api.Scheme == "https" && k.api.Host == "api.github.com" {
		h.API = append(h.API, provider.Host{Name: "uploads.github.com", Scheme: provider.SchemeBearer})
	}
	return h
}

// List implements provider.Kind: the repositories of the App's installation
// on owner, which is what cred, the owner's SyncCredential, can see and the
// sync can fetch; from the listing cache within provider.ListingFreshness, unless
// ctx asks for a provider.FreshListing.
func (k *Kind) List(ctx context.Context, cred oauth2.TokenSource, owner string) ([]provider.Item, error) {
	return k.cache.Get(ctx, owner, func() ([]provider.Item, error) { return k.list(ctx, cred, owner) })
}

func (k *Kind) list(ctx context.Context, cred oauth2.TokenSource, owner string) ([]provider.Item, error) {
	remote, err := k.remoteFor(ctx, cred)
	if err != nil {
		return nil, err
	}
	repositories, err := remote.ListInstallationRepositories(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing %s: %w", owner, credentialError(err))
	}
	items := make([]provider.Item, 0, len(repositories))
	for _, repository := range repositories {
		if !strings.EqualFold(repository.Repository.Owner, owner) {
			return nil, fmt.Errorf("listing %s: the credential is the App's installation on %s", owner, repository.Repository.Owner)
		}
		items = append(items, repositoryItem(owner, repository))
	}
	return items, nil
}

// perPage is a listing page's size, GitHub's maximum. Up to as many named
// repositories cost fewer requests asked for one by one than one listing of
// an owner with more repositories than a page holds.
const perPage = 100

// concurrency bounds individual repository requests in one access check.
const concurrency = 8

// Readable implements provider.Kind with the person's user-to-server token,
// which reads what both the person and the App's installation can. Up to
// perPage names are each asked for on their own, concurrently, so the check
// costs what the workspace selects, not what the owner holds. More names
// take one listing of the owner's repositories as an organization, its pages
// fetched concurrently; on a user account, whose listing shows only public
// repositories, each named repository the listing left out is asked for on
// its own. A repository GitHub answers 404 or 403 for is one the person
// cannot read.
func (k *Kind) Readable(ctx context.Context, cred oauth2.TokenSource, owner string, names []string) ([]provider.Item, error) {
	if len(names) <= perPage {
		return k.readEach(ctx, cred, owner, names)
	}
	listed, isUser, err := k.listAs(ctx, cred, owner)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(names))
	for _, n := range names {
		wanted[strings.ToLower(n)] = true
	}
	var items []provider.Item
	for _, it := range listed {
		if wanted[strings.ToLower(it.Name)] {
			items = append(items, it)
			delete(wanted, strings.ToLower(it.Name))
		}
	}
	if !isUser {
		return items, nil
	}
	var rest []string
	for _, n := range names {
		if wanted[strings.ToLower(n)] {
			rest = append(rest, n)
		}
	}
	more, err := k.readEach(ctx, cred, owner, rest)
	return append(items, more...), err
}

// readEach asks for each of owner's repositories named in names on its own,
// concurrently: those the person reads, in the order of names.
func (k *Kind) readEach(ctx context.Context, cred oauth2.TokenSource, owner string, names []string) ([]provider.Item, error) {
	reader, err := k.remoteFor(ctx, cred)
	if err != nil {
		return nil, err
	}
	found := make([]*provider.Item, len(names))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(concurrency)
	for i, n := range names {
		g.Go(func() error {
			metadata, readable, err := reader.ReadRepository(gctx, forge.Repository{Owner: url.PathEscape(owner), Name: url.PathEscape(n)})
			authError, isAuthError := errors.AsType[*forge.AuthError](err)
			switch {
			case isAuthError && authError.Status == http.StatusForbidden:
				return nil
			case isAuthError && authError.Status == http.StatusUnauthorized:
				return fmt.Errorf("reading %s/%s: %w: %w", owner, n, provider.ErrCredentialRefused, err)
			case err != nil:
				return fmt.Errorf("reading %s/%s: %w", owner, n, err)
			case !readable:
				return nil
			}
			item := repositoryItem(owner, metadata)
			found[i] = &item
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	var items []provider.Item
	for _, it := range found {
		if it != nil {
			items = append(items, *it)
		}
	}
	return items, nil
}

func (k *Kind) remoteFor(ctx context.Context, credential oauth2.TokenSource) (*forgegithub.Remote, error) {
	if installation, ok := credential.(*installationTokens); ok {
		token, err := installation.tokenForContext(ctx)
		if err != nil {
			return nil, err
		}
		credential = oauth2.StaticTokenSource(token)
	}
	client := *k.http
	if credential != nil {
		client.Transport = &oauth2.Transport{Base: client.Transport, Source: credential}
	}
	checkRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		// OAuth transports can reattach credentials on a redirect.
		if request.URL.Scheme != k.api.Scheme || !strings.EqualFold(request.URL.Host, k.api.Host) {
			return http.ErrUseLastResponse
		}
		if checkRedirect != nil {
			return checkRedirect(request, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	apiURL := strings.TrimRight(k.api.String(), "/") + "/"
	return forgegithub.NewWithClient(&client, gogithub.WithURLs(&apiURL, nil), gogithub.WithDisableRateLimitCheck())
}

func (k *Kind) listAs(ctx context.Context, cred oauth2.TokenSource, owner string) ([]provider.Item, bool, error) {
	remote, err := k.remoteFor(ctx, cred)
	if err != nil {
		return nil, false, err
	}
	repositories, user, err := remote.OwnerRepositories(ctx, owner)
	if err != nil {
		return nil, user, fmt.Errorf("listing %s: %w", owner, credentialError(err))
	}
	items := make([]provider.Item, 0, len(repositories))
	for _, repository := range repositories {
		items = append(items, repositoryItem(owner, repository))
	}
	return items, user, nil
}

func repositoryItem(owner string, metadata forge.RepositoryMetadata) provider.Item {
	return provider.Item{
		Owner: owner, Name: metadata.Repository.Name, Language: metadata.Language, Topics: metadata.Topics,
		Archived: metadata.Archived, Fork: metadata.Fork, LastChange: metadata.PushedAt, SizeKiB: metadata.SizeKiB,
		CloneURL: metadata.CloneURL, DefaultBranch: metadata.DefaultBranch,
	}
}

func credentialError(err error) error {
	if auth, ok := errors.AsType[*forge.AuthError](err); ok && auth.Status == http.StatusUnauthorized {
		return errors.Join(provider.ErrCredentialRefused, err)
	}
	return err
}

// A rate limit is waited out as GitHub says: `Retry-After` on a secondary
// limit, the primary limit's reset time once `x-ratelimit-remaining` is 0,
// else exponential backoff from a minute. A wait beyond maxRateLimitWait, or more than rateLimitRetries
// of them, fails the call with the limit instead, for the caller's next cycle.
const (
	maxRateLimitWait = 5 * time.Minute
	rateLimitRetries = 3
)

type rateLimitTransport struct {
	base  http.RoundTripper
	clock provider.Clock
}

func (transport rateLimitTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	req := request.Clone(request.Context())
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	for attempt := 0; ; attempt++ {
		resp, err := transport.base.RoundTrip(req)
		if err != nil || (resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests) {
			return resp, err
		}
		prefix, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			_ = resp.Body.Close()
			return nil, err
		}
		message := readErrorMessage(bytes.NewReader(prefix))
		wait, limited := rateLimitWait(resp, message, transport.clock.Now(), attempt)
		if !limited {
			resp.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(prefix), resp.Body), resp.Body}
			return resp, nil
		}
		_ = resp.Body.Close()
		limitError := &rateLimitError{method: req.Method, path: req.URL.Path, status: resp.StatusCode, message: message, resetIn: wait}
		if attempt == rateLimitRetries || wait > maxRateLimitWait || (request.Body != nil && request.GetBody == nil) {
			return nil, limitError
		}
		if err := transport.clock.Sleep(req.Context(), wait); err != nil {
			return nil, fmt.Errorf("%w (while waiting out a rate limit: %w)", err, limitError)
		}
		if request.GetBody != nil {
			req = req.Clone(req.Context())
			req.Body, err = request.GetBody()
			if err != nil {
				return nil, err
			}
		}
	}
}

func readErrorMessage(body io.Reader) string {
	var response struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(body).Decode(&response)
	return response.Message
}

// rateLimitWait reads a rate-limited answer's wait: false for any other
// answer.
func rateLimitWait(resp *http.Response, message string, now time.Time, attempt int) (time.Duration, bool) {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return 0, false
	}
	retryAfter := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseUint(retryAfter, 10, 64); err == nil {
		return time.Duration(min(seconds, uint64(maxRateLimitWait/time.Second)+1)) * time.Second, true
	}
	if retryAt, err := http.ParseTime(retryAfter); err == nil {
		return max(retryAt.Sub(now), 0), true
	}
	if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		if reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			// A second past the reset, so the retry lands after it.
			return max(time.Unix(reset, 0).Sub(now), 0) + time.Second, true
		}
	}
	if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(message), "rate limit") {
		return time.Minute << attempt, true
	}
	return 0, false
}

type rateLimitError struct {
	method, path string
	status       int
	message      string
	resetIn      time.Duration
}

func (e *rateLimitError) Error() string {
	return fmt.Sprintf("%s %s: %d %s %s (rate limit resets in %s)", e.method, e.path, e.status, http.StatusText(e.status), e.message, e.resetIn)
}

// UsesPublicEndpoints reports whether OAuth tokens from GitHub.com can be sent to this instance.
func (k *Kind) UsesPublicEndpoints() bool {
	return k.web.String() == "https://github.com" && k.api.String() == "https://api.github.com"
}
