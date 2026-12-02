package mirror

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultConsolidateAbove is the number of packs above which a borrowed
	// mirror is consolidated.
	DefaultConsolidateAbove = 20
	// DefaultSupersededFor is how long the packs a consolidation supersedes
	// stay before a sync deletes them.
	DefaultSupersededFor = time.Hour
	// supersededFile records, in the mirror's root, the packs a
	// consolidation superseded. git ignores a file there it does not know.
	supersededFile = "workspace-manager-superseded-packs.json"
)

// packExtensions are the files of a pack, the .idx first: git finds a pack
// by its .idx, so a git scanning the pack directory meanwhile no longer
// finds the pack before its data goes.
var packExtensions = []string{".idx", ".pack", ".rev", ".bitmap", ".mtimes", ".promisor"}

// packName is a pack's base name, which a record may hold.
var packName = regexp.MustCompile(`^pack-[0-9a-f]{40,64}$`)

// superseded records a consolidation: the pack it wrote and the packs it
// superseded, which a sync deletes once the record is old enough that no
// reader still has them open.
type superseded struct {
	At time.Time `json:"at"`
	// By is the pack the consolidation wrote, which is never deleted.
	By    string   `json:"by"`
	Packs []string `json:"packs"`
	// Pruned is set when the consolidation left out the unreachable
	// objects, so the superseded packs hold objects By lacks. Refs digests
	// the mirror's refs then: the superseded packs go only while they are
	// unchanged, since a fetch may have made an object only they hold
	// reachable again without transferring it.
	Pruned bool   `json:"pruned,omitempty"`
	Refs   string `json:"refs,omitempty"`
}

// maintainPacks keeps a mirror's packs bounded without deleting an object
// file a Session may be reading. A consolidation only adds a file, one pack
// holding every object, and records the packs it supersedes. A later sync, once the record is older than
// SupersededFor, deletes the recorded packs, the loose objects the new pack
// holds and, after a consolidation that pruned, the unreachable loose
// objects. A borrowed mirror is consolidated when it holds more than
// ConsolidateAbove packs and keeps its unreachable objects; one nothing
// borrows is consolidated whenever it holds more than one pack or a loose
// object, leaving the unreachable ones out. It reports whether it changed
// the mirror's files.
func (s *Syncer) maintainPacks(ctx context.Context, g *git, dir, relPath string, now time.Time) (bool, error) {
	if err := removeStaleLocks(dir); err != nil {
		return false, err
	}
	changed := false
	rec, err := readSuperseded(dir)
	if err != nil {
		return false, err
	}
	if rec != nil {
		if now.Sub(rec.At) < s.supersededFor() {
			s.log().Info("superseded packs kept until no reader can have them open", "mirror", relPath, "packs", len(rec.Packs), "since", rec.At)
			return false, nil
		}
		if err := s.deleteSuperseded(ctx, g, dir, relPath, rec); err != nil {
			return false, err
		}
		changed = true
	}

	sessions, err := borrowers(s.Volume, relPath)
	if err != nil {
		return changed, err
	}
	packs, err := listPacks(dir)
	if err != nil {
		return changed, err
	}
	if len(sessions) > 0 {
		if len(packs) <= s.consolidateAbove() {
			s.log().Info("borrowed, not consolidated", "mirror", relPath, "borrowers", sessions, "packs", len(packs))
			return changed, nil
		}
		s.log().Info("borrowed, consolidating, keeping unreachable objects", "mirror", relPath, "borrowers", sessions, "packs", len(packs))
		return true, s.consolidate(ctx, g, dir, packs, false, now)
	}
	loose, err := hasLooseObjects(ctx, g, dir)
	if err != nil {
		return changed, err
	}
	if len(packs) <= 1 && !loose {
		return changed, nil
	}
	// No git of the sync writes a commit-graph; one an older git left goes
	// before a consolidation that prunes, since a commit it lists may go
	// with the superseded packs. While the mirror is borrowed it stays:
	// deleting a file a reader may have open is the hazard this step
	// avoids, and none of its commits goes.
	if err := removeCommitGraph(dir); err != nil {
		return changed, err
	}
	s.log().Info("consolidating, pruning unreachable objects later", "mirror", relPath, "packs", len(packs))
	return true, s.consolidate(ctx, g, dir, packs, true, now)
}

// consolidate packs every object of the mirror into one pack and records
// the packs it supersedes. It runs the pack-objects of a `repack -a` without
// the repack: the repack's only deletions are its -d, and pack-objects names
// the pack it wrote, also when a pack holding exactly these objects already
// exists and nothing new is written. It writes no bitmap, and the pack's
// .idx last, so a reader finds the pack only once it is complete.
func (s *Syncer) consolidate(ctx context.Context, g *git, dir string, before []string, prune bool, now time.Time) error {
	args := []string{"pack-objects", "--all", "--reflog", "--indexed-objects", "--keep-true-parents",
		"--honor-pack-keep", "--non-empty", "--delta-base-offset", "--quiet"}
	if !prune {
		args = append(args, "--keep-unreachable", "--pack-loose-unreachable")
	}
	args = append(args, filepath.Join("objects", "pack", "pack"))
	rec := &superseded{At: now, Pruned: prune}
	if prune {
		// Refs do not move during the sync's maintenance: it is the
		// mirror's only writer, and its fetches are done.
		var err error
		if rec.Refs, err = refsDigest(ctx, g, dir); err != nil {
			return err
		}
	}
	out, err := g.output(ctx, dir, args...)
	if err != nil {
		return err
	}
	if out == "" {
		return nil
	}
	rec.By = "pack-" + out
	if !packName.MatchString(rec.By) {
		return fmt.Errorf("consolidate: unexpected pack name %q", out)
	}
	for _, p := range before {
		// A kept pack's objects are left out of the new pack.
		if p == rec.By || fileExists(filepath.Join(dir, "objects", "pack", p+".keep")) {
			continue
		}
		rec.Packs = append(rec.Packs, p)
	}
	if len(rec.Packs) == 0 && !prune {
		return nil
	}
	// A record without packs still prunes the loose objects once due.
	return writeSuperseded(dir, rec)
}

// deleteSuperseded deletes the packs a consolidation recorded, then the loose
// objects a pack holds and, after a consolidation that pruned, the
// unreachable loose objects, and removes the record. It deletes only packs
// the record names, never the one that replaced them, and nothing when that
// one is gone or the mirror's refs moved since a consolidation that pruned.
func (s *Syncer) deleteSuperseded(ctx context.Context, g *git, dir, relPath string, rec *superseded) error {
	packDir := filepath.Join(dir, "objects", "pack")
	switch {
	case !packName.MatchString(rec.By):
		s.log().Warn("superseded packs record malformed, nothing deleted", "mirror", relPath, "by", rec.By)
		return removeSuperseded(dir)
	case !fileExists(filepath.Join(packDir, rec.By+".idx")) || !fileExists(filepath.Join(packDir, rec.By+".pack")):
		s.log().Warn("the pack that superseded the recorded ones is gone, nothing deleted", "mirror", relPath, "by", rec.By)
		return removeSuperseded(dir)
	}
	if rec.Pruned {
		refs, err := refsDigest(ctx, g, dir)
		if err != nil {
			return err
		}
		if refs != rec.Refs {
			s.log().Info("refs moved since a consolidation that pruned, superseded packs kept for the next one", "mirror", relPath)
			return removeSuperseded(dir)
		}
	}
	for _, p := range rec.Packs {
		if p == rec.By || !packName.MatchString(p) {
			continue
		}
		for _, ext := range packExtensions {
			if err := os.Remove(filepath.Join(packDir, p+ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("delete superseded pack: %w", err)
			}
		}
	}
	loose := []string{"prune-packed", "--quiet"}
	if rec.Pruned {
		loose = []string{"prune", "--expire=now"}
	}
	if _, err := g.run(ctx, dir, loose...); err != nil {
		return err
	}
	s.log().Info("superseded packs deleted", "mirror", relPath, "packs", len(rec.Packs), "by", rec.By, "pruned", rec.Pruned)
	return removeSuperseded(dir)
}

// removeCommitGraph deletes the mirror's commit-graph. The chain goes first,
// so a reader never follows it to a deleted layer.
func removeCommitGraph(dir string) error {
	info := filepath.Join(dir, "objects", "info")
	for _, p := range []string{
		filepath.Join(info, "commit-graphs", "commit-graph-chain"),
		filepath.Join(info, "commit-graphs"),
		filepath.Join(info, "commit-graph"),
	} {
		if err := os.RemoveAll(p); err != nil {
			return fmt.Errorf("remove commit-graph: %w", err)
		}
	}
	return nil
}

// listPacks lists the base names of the mirror's packs, sorted.
func listPacks(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "objects", "pack"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list packs: %w", err)
	}
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".pack")
		if ok && e.Type().IsRegular() && packName.MatchString(name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// hasLooseObjects reports whether the mirror holds a loose object.
func hasLooseObjects(ctx context.Context, g *git, dir string) (bool, error) {
	out, err := g.output(ctx, dir, "count-objects")
	if err != nil {
		return false, err
	}
	n, err := strconv.Atoi(strings.Fields(out + " ")[0])
	if err != nil {
		return false, fmt.Errorf("count loose objects: %q: %w", out, err)
	}
	return n > 0, nil
}

// refsDigest digests the mirror's refs and the objects they name.
func refsDigest(ctx context.Context, g *git, dir string) (string, error) {
	out, err := g.run(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname)")
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(out))
	return hex.EncodeToString(sum[:]), nil
}

func readSuperseded(dir string) (*superseded, error) {
	raw, err := os.ReadFile(filepath.Join(dir, supersededFile)) //nolint:gosec // the path is the volume's own
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read superseded packs: %w", err)
	}
	rec := &superseded{}
	if err := json.Unmarshal(raw, rec); err != nil {
		// A record that cannot be read deletes nothing; the next
		// consolidation writes a new one.
		return &superseded{}, nil
	}
	return rec, nil
}

// writeSuperseded writes the record by rename, so a sync never reads a
// partial one.
func writeSuperseded(dir string, rec *superseded) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("encode superseded packs: %w", err)
	}
	final := filepath.Join(dir, supersededFile)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil { //nolint:gosec // the mirrors are shared with the sessions
		return fmt.Errorf("write superseded packs: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return fmt.Errorf("write superseded packs: %w", err)
	}
	return nil
}

func removeSuperseded(dir string) error {
	if err := os.Remove(filepath.Join(dir, supersededFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove superseded packs record: %w", err)
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (s *Syncer) consolidateAbove() int {
	if s.ConsolidateAbove <= 0 {
		return DefaultConsolidateAbove
	}
	return s.ConsolidateAbove
}

func (s *Syncer) supersededFor() time.Duration {
	if s.SupersededFor <= 0 {
		return DefaultSupersededFor
	}
	return s.SupersededFor
}
