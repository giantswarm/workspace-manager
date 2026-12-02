package mirror

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMain lets git run this test binary as the credential helper: the sync
// under test configures `<test binary> <credential dir>` as git's helper, and
// git appends the operation.
func TestMain(m *testing.M) {
	if os.Getenv("WORKSPACE_MANAGER_TEST_CREDENTIAL_HELPER") == "1" && len(os.Args) == 3 {
		if err := ServeCredential(os.Args[1], os.Args[2], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

var (
	t0 = time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	t1 = t0.Add(time.Hour)
	t2 = t0.Add(2 * time.Hour)
)

type harness struct {
	t        *testing.T
	upstream *gitServer
	volume   string
	logs     *bytes.Buffer
	syncer   *Syncer
}

// newHarness wires a sync against the fixture: the credential of the
// provider "github" for the owner "acme" holding the fixture's token, and
// this test binary as the credential helper.
func newHarness(t *testing.T) *harness {
	t.Helper()
	upstream := newGitServer(t)
	creds := t.TempDir()
	exe, err := os.Executable()
	require.NoError(t, err)
	t.Setenv("WORKSPACE_MANAGER_TEST_CREDENTIAL_HELPER", "1")
	logs := &bytes.Buffer{}
	h := &harness{t: t, upstream: upstream, volume: t.TempDir(), logs: logs}
	h.syncer = &Syncer{
		Volume:           h.volume,
		CredentialsDir:   creds,
		CredentialHelper: []string{exe},
		Parallel:         2,
		Log:              slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	h.credential("acme", upstream.token)
	return h
}

// credential writes the owner's credential for the provider "github" where
// the sync Job's Secret projects it: <provider>/<owner>/{username,token}.
func (h *harness) credential(owner, token string) {
	h.t.Helper()
	dir := filepath.Join(h.syncer.CredentialsDir, "github", owner)
	require.NoError(h.t, os.MkdirAll(dir, 0o700))
	require.NoError(h.t, os.WriteFile(filepath.Join(dir, "username"), []byte(fixtureUsername+"\n"), 0o600))
	require.NoError(h.t, os.WriteFile(filepath.Join(dir, "token"), []byte(token+"\n"), 0o600))
}

func (h *harness) repo(owner, name string, pushedAt time.Time) Repository {
	return Repository{Provider: "github", Owner: owner, Name: name, CloneURL: h.upstream.url(owner, name),
		DefaultBranch: "main", PushedAt: pushedAt}
}

func (h *harness) sync(repos ...Repository) *Result {
	h.t.Helper()
	res, err := h.syncer.Run(context.Background(), &Selection{Repositories: repos})
	require.NoError(h.t, err)
	return res
}

func (h *harness) mirror(owner, name string) string {
	return filepath.Join(h.volume, MirrorsDir, owner, name+".git")
}

// borrow gives a session directory a clone borrowing the mirror's objects
// (git alternates), as a Session's setup does.
func (h *harness) borrow(session, owner, name string) string {
	h.t.Helper()
	dir := filepath.Join(h.volume, SessionsDir, session, name)
	require.NoError(h.t, os.MkdirAll(filepath.Dir(dir), 0o700))
	runGit(h.t, "", "clone", "--quiet", "--shared", "--no-checkout", h.mirror(owner, name), dir)
	return dir
}

func (h *harness) manifest() *Manifest {
	h.t.Helper()
	m, err := ReadManifest(h.volume)
	require.NoError(h.t, err)
	return m
}

// assertNoToken greps the volume, every file of it, and the sync's logs for
// the fixture's token.
func (h *harness) assertNoToken() {
	h.t.Helper()
	token := []byte(h.upstream.token)
	err := filepath.WalkDir(h.volume, func(p string, d fs.DirEntry, err error) error {
		require.NoError(h.t, err)
		if !d.Type().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(p) //nolint:gosec // every file of the test's own volume
		require.NoError(h.t, err)
		require.False(h.t, bytes.Contains(raw, token), "token found on the volume in %s", p)
		return nil
	})
	require.NoError(h.t, err)
	require.NotContains(h.t, h.logs.String(), h.upstream.token, "token found in the logs")
}

func TestSyncAddsFetchesAndDrops(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	alpha1 := h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.upstream.create("acme", "beta")
	beta1 := h.upstream.commit("acme", "beta", "README.md", "beta")

	// Add: both repositories are new.
	res := h.sync(h.repo("acme", "alpha", t0), h.repo("acme", "beta", t0))
	require.Equal(t, []string{"acme/alpha", "acme/beta"}, res.Added)
	require.Empty(t, res.Fetched)
	require.DirExists(t, h.mirror("acme", "alpha"))
	require.Equal(t, "true", runGit(t, h.mirror("acme", "alpha"), "rev-parse", "--is-bare-repository"))
	require.Equal(t, "never", runGit(t, h.mirror("acme", "alpha"), "config", "gc.pruneExpire"))
	m := h.manifest()
	require.Len(t, m.Repositories, 2)
	require.Equal(t, alpha1, m.Entry("acme", "alpha").Head)
	require.Equal(t, beta1, m.Entry("acme", "beta").Head)
	require.Equal(t, "mirrors/acme/alpha.git", m.Entry("acme", "alpha").Path)
	require.Positive(t, m.Entry("acme", "alpha").SizeBytes)
	require.Nil(t, m.Entry("acme", "alpha").DroppedAt)
	require.Positive(t, h.upstream.requestsFor("acme", "alpha"))
	require.Positive(t, h.upstream.requestsFor("acme", "beta"))

	// Change: alpha was pushed to, beta was not. Only alpha is fetched; the
	// fixture sees no request for beta.
	h.upstream.resetRequests()
	alpha2 := h.upstream.commit("acme", "alpha", "second.txt", "second")
	res = h.sync(h.repo("acme", "alpha", t1), h.repo("acme", "beta", t0))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched)
	require.Equal(t, []string{"acme/beta"}, res.Unchanged)
	require.Empty(t, res.Added)
	m = h.manifest()
	require.Equal(t, alpha2, m.Entry("acme", "alpha").Head)
	require.Equal(t, t1, m.Entry("acme", "alpha").PushedAt)
	require.Equal(t, beta1, m.Entry("acme", "beta").Head)
	require.Positive(t, h.upstream.requestsFor("acme", "alpha"))
	require.Zero(t, h.upstream.requestsFor("acme", "beta"), "an unchanged repository is not contacted")

	// Drop: beta leaves the selection while a session directory borrows
	// from it. Its mirror stays, marked; nothing is contacted.
	h.upstream.resetRequests()
	h.borrow("s1", "acme", "beta")
	res = h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, []string{"acme/beta"}, res.Dropped)
	require.Equal(t, []string{"acme/alpha"}, res.Unchanged)
	require.Empty(t, res.Deleted)
	m = h.manifest()
	require.NotNil(t, m.Entry("acme", "beta").DroppedAt)
	require.Equal(t, []string{"s1"}, m.Entry("acme", "beta").BorrowedBy)
	require.Equal(t, beta1, m.Entry("acme", "beta").Head)
	require.DirExists(t, h.mirror("acme", "beta"))
	require.Zero(t, h.upstream.requestsFor("acme", "alpha"))
	require.Zero(t, h.upstream.requestsFor("acme", "beta"))

	// Back: beta is selected again at its old push time; the mark goes
	// without a fetch.
	res = h.sync(h.repo("acme", "alpha", t1), h.repo("acme", "beta", t0))
	require.Equal(t, []string{"acme/alpha", "acme/beta"}, res.Unchanged)
	require.Nil(t, h.manifest().Entry("acme", "beta").DroppedAt)
	require.Empty(t, h.manifest().Entry("acme", "beta").BorrowedBy)
	require.Zero(t, h.upstream.requestsFor("acme", "beta"))

	// No token on the volume, in a mirror's configuration or in the logs.
	config, err := os.ReadFile(filepath.Join(h.mirror("acme", "alpha"), "config"))
	require.NoError(t, err)
	require.NotContains(t, string(config), h.upstream.token)
	require.NotContains(t, string(config), "credential")
	h.assertNoToken()
}

func TestSyncKeepsObjectsBorrowedBySessions(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	c1 := h.upstream.commit("acme", "alpha", "one.txt", "one")
	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	h.sync(h.repo("acme", "alpha", t0))

	// A Session's clone borrows the mirror's objects (git alternates) before
	// the force-push.
	session := filepath.Join(h.volume, SessionsDir, "s1", "alpha")
	require.NoError(t, os.MkdirAll(filepath.Dir(session), 0o700))
	runGit(t, "", "clone", "--quiet", "--shared", "--no-checkout", h.mirror("acme", "alpha"), session)
	require.Equal(t, c2, runGit(t, session, "rev-parse", "HEAD"))

	// Upstream rewinds main below c2 and force-pushes c3: c2 is unreachable
	// upstream and, after the fetch, in the mirror.
	c3 := h.upstream.forcePush("acme", "alpha", c1, "three.txt", "three")
	res := h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched)
	require.Equal(t, c3, h.manifest().Entry("acme", "alpha").Head)
	require.Equal(t, c3, runGit(t, h.mirror("acme", "alpha"), "rev-parse", "HEAD"))
	require.Contains(t, h.logs.String(), "borrowed, not consolidated")

	// The gc kept c2 for the borrowing clone: its fsck reads every object.
	runGit(t, session, "fsck", "--full", "--strict")
	require.Equal(t, c2, runGit(t, session, "rev-parse", "HEAD"))
	runGit(t, session, "cat-file", "-e", c2+"^{commit}")
	runGit(t, h.mirror("acme", "alpha"), "cat-file", "-e", c2+"^{commit}")
	require.Equal(t, "never", runGit(t, h.mirror("acme", "alpha"), "config", "gc.pruneExpire"))
	h.assertNoToken()
}

// TestSyncPrunesUnborrowedObjects: with no session directory borrowing from
// the mirror, a fetch's sync consolidates it into a new pack without the
// force-pushed away commit and deletes nothing; a sync once the superseded
// packs are old enough deletes them and the commit with them.
func TestSyncPrunesUnborrowedObjects(t *testing.T) {
	h := newHarness(t)
	clock := h.clock(t0)
	h.upstream.create("acme", "alpha")
	c1 := h.upstream.commit("acme", "alpha", "one.txt", "one")
	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	h.sync(h.repo("acme", "alpha", t0))
	mirror := h.mirror("acme", "alpha")

	h.upstream.forcePush("acme", "alpha", c1, "three.txt", "three")
	before := objectFiles(t, mirror)
	h.sync(h.repo("acme", "alpha", t1))
	require.Contains(t, h.logs.String(), "consolidating, pruning unreachable objects later")
	after := objectFiles(t, mirror)
	requireKept(t, before, after)
	require.Len(t, packs(after), 3, "the clone's, the fetch's and the consolidated pack")
	runGit(t, mirror, "cat-file", "-e", c2+"^{commit}")
	runGit(t, mirror, "fsck", "--full", "--strict")

	// Before the margin, a sync deletes nothing.
	*clock = t0.Add(DefaultSupersededFor - time.Minute)
	h.sync(h.repo("acme", "alpha", t1))
	requireKept(t, after, objectFiles(t, mirror))
	require.Len(t, objectFiles(t, mirror), len(after))

	// Past it, the superseded packs go, and c2 with them.
	*clock = t0.Add(DefaultSupersededFor)
	h.sync(h.repo("acme", "alpha", t1))
	require.Contains(t, h.logs.String(), "superseded packs deleted")
	require.True(t, gitFails(t, mirror, "cat-file", "-e", c2+"^{commit}"), "c2 should be pruned")
	runGit(t, mirror, "fsck", "--full", "--strict")
	files := objectFiles(t, mirror)
	require.Len(t, packs(files), 1)
	require.Empty(t, looseObjects(files))
	require.NoFileExists(t, filepath.Join(mirror, supersededFile))
}

// TestSyncPrunesAnUnborrowedMirrorsLooseObjectsLater: the loose objects an
// older sync left in a mirror nothing borrows from go a margin after the
// sync that found them, not in it, in syncs that do not fetch the mirror.
func TestSyncPrunesAnUnborrowedMirrorsLooseObjectsLater(t *testing.T) {
	h := newHarness(t)
	clock := h.clock(t0)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "one.txt", "one")
	h.sync(h.repo("acme", "alpha", t0))
	mirror := h.mirror("acme", "alpha")
	loose := filepath.Join(t.TempDir(), "loose.txt")
	require.NoError(t, os.WriteFile(loose, []byte("loose"), 0o600))
	runGit(t, mirror, "hash-object", "-w", loose)

	before := objectFiles(t, mirror)
	res := h.sync(h.repo("acme", "alpha", t0))
	require.Equal(t, []string{"acme/alpha"}, res.Unchanged)
	requireKept(t, before, objectFiles(t, mirror))

	*clock = t0.Add(DefaultSupersededFor)
	h.sync(h.repo("acme", "alpha", t0))
	files := objectFiles(t, mirror)
	require.Empty(t, looseObjects(files))
	require.Len(t, packs(files), 1)
	runGit(t, mirror, "fsck", "--full", "--strict")
}

// TestSyncConsolidatesABorrowedMirrorAboveTheThreshold: a borrowed mirror
// with more packs than the threshold is consolidated, keeping every object
// and every file; the packs it superseded go once the record is old enough,
// in a sync that does not fetch the mirror, and the packs fetched since stay.
func TestSyncConsolidatesABorrowedMirrorAboveTheThreshold(t *testing.T) {
	h := newHarness(t)
	h.syncer.ConsolidateAbove = 2
	clock := h.clock(t0)
	h.upstream.create("acme", "alpha")
	c1 := h.upstream.commit("acme", "alpha", "one.txt", "one")
	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	h.sync(h.repo("acme", "alpha", t0))
	mirror := h.mirror("acme", "alpha")
	session := h.borrow("s1", "acme", "alpha")

	// A force-push leaves c2 unreachable in the mirror; one more push makes
	// three packs, above the threshold.
	h.upstream.forcePush("acme", "alpha", c1, "three.txt", "three")
	h.sync(h.repo("acme", "alpha", t1))
	require.Len(t, packs(objectFiles(t, mirror)), 2)
	h.upstream.commit("acme", "alpha", "four.txt", "four")
	before := objectFiles(t, mirror)
	h.sync(h.repo("acme", "alpha", t2))
	require.Contains(t, h.logs.String(), "borrowed, consolidating, keeping unreachable objects")
	after := objectFiles(t, mirror)
	requireKept(t, before, after)
	require.Len(t, packs(after), 4, "the clone's, two fetches' and the consolidated pack")
	consolidated := added(packs(before), packs(after))
	require.Len(t, consolidated, 2)
	superseded := packs(after)

	// A fetch before the margin adds its pack and deletes nothing.
	*clock = t0.Add(10 * time.Minute)
	t3 := t2.Add(time.Hour)
	h.upstream.commit("acme", "alpha", "five.txt", "five")
	h.sync(h.repo("acme", "alpha", t3))
	pending := objectFiles(t, mirror)
	requireKept(t, after, pending)
	fetched := added(packs(after), packs(pending))
	require.Len(t, fetched, 1)

	// Past the margin, a sync that does not fetch the mirror deletes exactly
	// the recorded packs: the consolidated one and the later fetch's stay.
	*clock = t0.Add(DefaultSupersededFor)
	res := h.sync(h.repo("acme", "alpha", t3))
	require.Equal(t, []string{"acme/alpha"}, res.Unchanged)
	final := objectFiles(t, mirror)
	byPack := ""
	for _, p := range consolidated {
		if _, ok := final[p]; ok {
			byPack = p
		}
	}
	require.NotEmpty(t, byPack, "the consolidated pack stays")
	require.ElementsMatch(t, []string{byPack, fetched[0]}, packs(final))
	for _, p := range superseded {
		if p != byPack {
			require.NotContains(t, final, p)
		}
	}
	require.NoFileExists(t, filepath.Join(mirror, supersededFile))
	runGit(t, mirror, "fsck", "--full", "--strict")
	runGit(t, mirror, "cat-file", "-e", c2+"^{commit}")
	runGit(t, session, "fsck", "--full", "--strict")
	require.Equal(t, c2, runGit(t, session, "rev-parse", "HEAD"))
}

// TestSyncKeepsSupersededPacksWhoseRefsMoved: a commit a consolidation left
// out as unreachable, which upstream makes reachable again before the
// superseded packs go, is not deleted with them.
func TestSyncKeepsSupersededPacksWhoseRefsMoved(t *testing.T) {
	h := newHarness(t)
	clock := h.clock(t0)
	h.upstream.create("acme", "alpha")
	c1 := h.upstream.commit("acme", "alpha", "one.txt", "one")
	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	h.sync(h.repo("acme", "alpha", t0))
	mirror := h.mirror("acme", "alpha")

	h.upstream.forcePush("acme", "alpha", c1, "three.txt", "three")
	h.sync(h.repo("acme", "alpha", t1))
	require.FileExists(t, filepath.Join(mirror, supersededFile))

	// Upstream restores c2, which the mirror still holds in a superseded
	// pack.
	h.upstream.git(h.upstream.workClone("acme", "alpha"), "push", "--quiet", "--force", "origin", c2+":refs/heads/main")
	*clock = t0.Add(10 * time.Minute)
	h.sync(h.repo("acme", "alpha", t2))
	require.Equal(t, c2, h.manifest().Entry("acme", "alpha").Head)

	*clock = t0.Add(DefaultSupersededFor)
	h.sync(h.repo("acme", "alpha", t2))
	require.Contains(t, h.logs.String(), "refs moved since a consolidation that pruned")
	runGit(t, mirror, "cat-file", "-e", c2+"^{commit}")
	runGit(t, mirror, "fsck", "--full", "--strict")

	// The next consolidation's packs go a margin later; c2 stays.
	*clock = t0.Add(2 * DefaultSupersededFor)
	h.sync(h.repo("acme", "alpha", t2))
	runGit(t, mirror, "cat-file", "-e", c2+"^{commit}")
	runGit(t, mirror, "fsck", "--full", "--strict")
	require.Len(t, packs(objectFiles(t, mirror)), 1)
}

// TestSyncKeepsEveryObjectFileWhileBorrowed: a fetch into a mirror a session
// directory borrows from deletes no object file a Session may be reading,
// loose objects, packs and the commit-graph alike, and adds the fetched
// objects as one new pack, not as loose objects.
func TestSyncKeepsEveryObjectFileWhileBorrowed(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "one.txt", "one")
	h.sync(h.repo("acme", "alpha", t0))
	mirror := h.mirror("acme", "alpha")
	require.Equal(t, "1", runGit(t, mirror, "config", "fetch.unpackLimit"))
	session := h.borrow("s1", "acme", "alpha")

	// A loose object and a commit-graph an older sync left, in a mirror
	// cloned before its configuration kept every fetched pack.
	loose := filepath.Join(t.TempDir(), "loose.txt")
	require.NoError(t, os.WriteFile(loose, []byte("loose"), 0o600))
	runGit(t, mirror, "hash-object", "-w", loose)
	runGit(t, mirror, "commit-graph", "write", "--reachable")
	runGit(t, mirror, "config", "--unset", "fetch.unpackLimit")
	before := objectFiles(t, mirror)
	require.Len(t, looseObjects(before), 1)
	require.Len(t, packs(before), 1)

	// A small push, which git would store as loose objects.
	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	res := h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched)
	require.Equal(t, c2, h.manifest().Entry("acme", "alpha").Head)

	after := objectFiles(t, mirror)
	requireKept(t, before, after)
	require.Equal(t, looseObjects(before), looseObjects(after), "the fetch added loose objects")
	require.Len(t, packs(after), 2, "the fetch adds one pack")
	runGit(t, mirror, "fsck", "--full", "--strict")
	runGit(t, session, "cat-file", "-e", c2+"^{commit}")
	require.Contains(t, h.logs.String(), "borrowed, not consolidated")
}

// clock makes the sync's clock one the test sets.
func (h *harness) clock(start time.Time) *time.Time {
	now := start
	h.syncer.Now = func() time.Time { return now }
	return &now
}

// requireKept requires every file of before in after, the same file.
func requireKept(t *testing.T, before, after map[string]os.FileInfo) {
	t.Helper()
	for p, info := range before {
		require.Contains(t, after, p, "%s was deleted", p)
		require.True(t, os.SameFile(info, after[p]), "%s was replaced", p)
	}
}

// added lists the entries of after missing from before.
func added(before, after []string) []string {
	var out []string
	for _, a := range after {
		if !slices.Contains(before, a) {
			out = append(out, a)
		}
	}
	return out
}

// objectFiles maps the files under the mirror's objects directory, by path
// relative to it.
func objectFiles(t *testing.T, mirror string) map[string]os.FileInfo {
	t.Helper()
	objects := filepath.Join(mirror, "objects")
	out := map[string]os.FileInfo{}
	err := filepath.WalkDir(objects, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(objects, p)
		out[rel] = info
		return err
	})
	require.NoError(t, err)
	return out
}

// looseObjects lists the loose objects among the object files.
func looseObjects(files map[string]os.FileInfo) []string {
	var out []string
	for p := range files {
		if len(filepath.Dir(p)) == 2 {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// packs lists the packs among the object files.
func packs(files map[string]os.FileInfo) []string {
	var out []string
	for p := range files {
		if filepath.Dir(p) == "pack" && strings.HasSuffix(p, ".pack") {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func TestSyncLeavesNoCommitGraph(t *testing.T) {
	for name, written := range map[string]string{
		"split": filepath.Join("objects", "info", "commit-graphs", "commit-graph-chain"),
		"plain": filepath.Join("objects", "info", "commit-graph"),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.upstream.create("acme", "alpha")
			h.upstream.commit("acme", "alpha", "one.txt", "one")
			h.sync(h.repo("acme", "alpha", t0))
			mirror := h.mirror("acme", "alpha")
			require.Equal(t, "false", runGit(t, mirror, "config", "maintenance.auto"))

			// A commit-graph an earlier sync's git left, and a mirror cloned
			// before maintenance.auto=false, whose git would write one in the
			// foreground after every fetch.
			args := []string{"commit-graph", "write", "--reachable"}
			if name == "split" {
				args = append(args, "--split")
			}
			runGit(t, mirror, args...)
			require.FileExists(t, filepath.Join(mirror, written))
			for key, value := range map[string]string{
				"maintenance.auto":                 "true",
				"maintenance.commit-graph.enabled": "true",
				"maintenance.commit-graph.auto":    "-1",
				"maintenance.autoDetach":           "false",
				"gc.autoDetach":                    "false",
			} {
				runGit(t, mirror, "config", key, value)
			}

			c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
			res := h.sync(h.repo("acme", "alpha", t1))
			require.Equal(t, []string{"acme/alpha"}, res.Fetched)
			require.Equal(t, c2, h.manifest().Entry("acme", "alpha").Head)
			require.NoDirExists(t, filepath.Join(mirror, "objects", "info", "commit-graphs"))
			require.NoFileExists(t, filepath.Join(mirror, "objects", "info", "commit-graph"))
			runGit(t, mirror, "fsck", "--full", "--strict")
		})
	}
}

func TestSyncRemovesStaleLocks(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "one.txt", "one")
	h.sync(h.repo("acme", "alpha", t0))

	// The locks a killed git left: the fetch updates refs/heads/main and
	// fails while its lock stays.
	mirror := h.mirror("acme", "alpha")
	locks := []string{
		"config.lock",
		"packed-refs.lock",
		filepath.Join("refs", "heads", "main.lock"),
		filepath.Join("objects", "maintenance.lock"),
		filepath.Join("objects", "pack", "multi-pack-index.lock"),
		filepath.Join("objects", "pack", "pack-"+strings.Repeat("0", 40)+".keep"),
		filepath.Join("objects", "pack", "tmp_pack_abc123"),
	}
	for _, l := range locks {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(mirror, l)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(mirror, l), nil, 0o600))
	}

	c2 := h.upstream.commit("acme", "alpha", "two.txt", "two")
	res := h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched)
	require.Equal(t, c2, h.manifest().Entry("acme", "alpha").Head)
	for _, l := range locks {
		require.NoFileExists(t, filepath.Join(mirror, l))
	}
}

func TestSyncFollowsAMovedDefaultBranch(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	c1 := h.upstream.commit("acme", "alpha", "one.txt", "one")
	w := h.upstream.workClone("acme", "alpha")
	runGit(t, w, "switch", "--quiet", "-c", "develop")
	require.NoError(t, os.WriteFile(filepath.Join(w, "dev.txt"), []byte("dev"), 0o600))
	runGit(t, w, "add", "dev.txt")
	runGit(t, w, "commit", "--quiet", "-m", "dev")
	runGit(t, w, "push", "--quiet", "origin", "develop")
	c2 := runGit(t, w, "rev-parse", "HEAD")

	h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, c1, h.manifest().Entry("acme", "alpha").Head)

	// The provider's default branch changes without a push: HEAD and the
	// manifest follow locally, nothing is contacted.
	h.upstream.resetRequests()
	r := h.repo("acme", "alpha", t1)
	r.DefaultBranch = "develop"
	res := h.sync(r)
	require.Equal(t, []string{"acme/alpha"}, res.Unchanged)
	require.Equal(t, c2, h.manifest().Entry("acme", "alpha").Head)
	require.Equal(t, "refs/heads/develop", runGit(t, h.mirror("acme", "alpha"), "symbolic-ref", "HEAD"))
	require.Zero(t, h.upstream.requestsFor("acme", "alpha"))
}

func TestSyncFailsClosed(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.sync(h.repo("acme", "alpha", t0))
	before, err := os.ReadFile(filepath.Join(h.volume, ManifestFile))
	require.NoError(t, err)

	// A repository the server does not have fails the run: the manifest is
	// untouched and no partial mirror remains.
	_, err = h.syncer.Run(context.Background(), &Selection{Repositories: []Repository{
		h.repo("acme", "alpha", t0), h.repo("acme", "missing", t0)}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "acme/missing")
	after, err := os.ReadFile(filepath.Join(h.volume, ManifestFile))
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
	require.NoDirExists(t, h.mirror("acme", "missing"))
	entries, err := os.ReadDir(filepath.Join(h.volume, MirrorsDir, "acme"))
	require.NoError(t, err)
	for _, e := range entries {
		require.False(t, strings.HasPrefix(e.Name(), tmpPrefix), "leftover %s", e.Name())
	}
	h.assertNoToken()
}

func TestSyncRemovesAnInterruptedClone(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	leftover := filepath.Join(h.volume, MirrorsDir, "acme", tmpPrefix+"alpha.git")
	require.NoError(t, os.MkdirAll(leftover, 0o700))

	res := h.sync(h.repo("acme", "alpha", t0))
	require.Equal(t, []string{"acme/alpha"}, res.Added)
	require.NoDirExists(t, leftover)
}

func TestSyncRecordsAMirrorTheManifestNeverSaw(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.upstream.create("acme", "beta")
	beta1 := h.upstream.commit("acme", "beta", "README.md", "beta")
	h.sync(h.repo("acme", "alpha", t0), h.repo("acme", "beta", t0))

	// A sync interrupted between the clone and the manifest leaves a mirror
	// the manifest does not know; once unselected it is recorded as dropped,
	// and kept while a session directory borrows from it.
	h.borrow("s1", "acme", "beta")
	require.NoError(t, (&Manifest{}).Write(h.volume))
	res := h.sync(h.repo("acme", "alpha", t0))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched, "a mirror unknown to the manifest is fetched")
	require.Equal(t, []string{"acme/beta"}, res.Dropped)
	e := h.manifest().Entry("acme", "beta")
	require.NotNil(t, e.DroppedAt)
	require.Equal(t, beta1, e.Head)
	require.Positive(t, e.SizeBytes)
}

// TestSyncRewritesTheOriginOnlyWhenItMoved: a fetch leaves the mirror's
// config as it is while its origin is the repository's clone URL, so a
// Session's setup reading it never meets the rename of a rewrite, and sets
// an origin that differs.
func TestSyncRewritesTheOriginOnlyWhenItMoved(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.sync(h.repo("acme", "alpha", t0))
	config := filepath.Join(h.mirror("acme", "alpha"), "config")
	before, err := os.Stat(config)
	require.NoError(t, err)

	moved := h.upstream.commit("acme", "alpha", "README.md", "moved")
	res := h.sync(h.repo("acme", "alpha", t1))
	require.Equal(t, []string{"acme/alpha"}, res.Fetched)
	require.Equal(t, moved, h.manifest().Entry("acme", "alpha").Head)
	after, err := os.Stat(config)
	require.NoError(t, err)
	require.True(t, os.SameFile(before, after), "the config was rewritten")

	runGit(t, h.mirror("acme", "alpha"), "remote", "set-url", "origin", "http://stale.invalid/acme/alpha")
	h.upstream.commit("acme", "alpha", "README.md", "again")
	h.sync(h.repo("acme", "alpha", t2))
	require.Equal(t, h.upstream.url("acme", "alpha"), runGit(t, h.mirror("acme", "alpha"), "config", "--get", "remote.origin.url"))
}

func TestSyncRefusesACredentialInTheURL(t *testing.T) {
	h := newHarness(t)
	r := h.repo("acme", "alpha", t0)
	r.CloneURL = strings.Replace(r.CloneURL, "http://", "http://user:"+h.upstream.token+"@", 1)
	_, err := h.syncer.Run(context.Background(), &Selection{Repositories: []Repository{r}})
	require.Error(t, err)
	require.Contains(t, err.Error(), "carries a credential")
	require.Zero(t, h.upstream.requestsFor("acme", "alpha"))
}

func TestSyncAnonymousWithoutACredentialDirectory(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	r := h.repo("acme", "alpha", t0)
	r.Provider = "public"

	// The fixture wants its token, so an anonymous clone fails, and it fails
	// closed; the log names the provider, not a credential.
	_, err := h.syncer.Run(context.Background(), &Selection{Repositories: []Repository{r}})
	require.Error(t, err)
	require.Contains(t, h.logs.String(), "fetching anonymously")
	h.assertNoToken()
}

// TestSyncUsesEachOwnersCredential: two owners of one provider instance,
// each accepting only its own token, sync side by side, each with the
// credential the Job projects for it; an owner without one is fetched
// anonymously.
func TestSyncUsesEachOwnersCredential(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.upstream.create("globex", "gamma")
	h.upstream.commit("globex", "gamma", "README.md", "gamma")
	h.credential("globex", h.upstream.ownerToken("globex"))

	res := h.sync(h.repo("acme", "alpha", t0), h.repo("globex", "gamma", t0))
	require.Equal(t, []string{"acme/alpha", "globex/gamma"}, res.Added)
	require.DirExists(t, h.mirror("globex", "gamma"))

	h.upstream.create("initech", "delta")
	h.upstream.commit("initech", "delta", "README.md", "delta")
	_, err := h.syncer.Run(context.Background(), &Selection{Repositories: []Repository{h.repo("initech", "delta", t0)}})
	require.Error(t, err)
	require.Contains(t, h.logs.String(), "fetching anonymously")
}

func TestSyncReportsTheRemovedMirror(t *testing.T) {
	h := newHarness(t)
	h.upstream.create("acme", "alpha")
	h.upstream.commit("acme", "alpha", "README.md", "alpha")
	h.upstream.create("acme", "beta")
	h.upstream.commit("acme", "beta", "README.md", "beta")
	h.sync(h.repo("acme", "alpha", t0), h.repo("acme", "beta", t0))
	h.borrow("s1", "acme", "beta")
	h.sync(h.repo("acme", "alpha", t0))
	require.NotNil(t, h.manifest().Entry("acme", "beta").DroppedAt)

	// Something else removed the dropped mirror: the entry leaves the
	// manifest.
	require.NoError(t, os.RemoveAll(h.mirror("acme", "beta")))
	res := h.sync(h.repo("acme", "alpha", t0))
	require.Equal(t, []string{"acme/beta"}, res.Removed)
	require.Nil(t, h.manifest().Entry("acme", "beta"))
	require.Len(t, h.manifest().Repositories, 1)
	_ = t2
}
