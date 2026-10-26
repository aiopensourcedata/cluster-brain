package evaluation

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/sanitize"
)

type Dataset struct {
	Report  Report
	records map[string]loaded
}

// Load reads only bounded regular JSON files beneath an explicit directory.
// Symlinks are not followed; rooted opens also prevent path escapes during races.
func Load(ctx context.Context, directory string) (Dataset, error) {
	var result Dataset
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("input must be an existing directory, not a symlink")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return result, errors.New("could not open artifact directory")
	}
	defer root.Close()
	r := Report{SchemaVersion: SchemaVersion, Attempts: []Attempt{}, Cohorts: []Cohort{}, Snapshots: []Snapshot{}, Rejected: []Issue{}, Ignored: []Issue{}}
	groups := map[string][]loaded{}
	entries := 0
	err = filepath.WalkDir(directory, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			return errors.New("could not enumerate artifact directory")
		}
		entries++
		if entries > 4096 {
			return errors.New("artifact scan exceeds 4096 entries")
		}
		rel, err := filepath.Rel(directory, path)
		if err != nil {
			return errors.New("invalid artifact path")
		}
		if len(strings.Split(rel, string(filepath.Separator))) > 8 {
			return errors.New("artifact scan exceeds eight path components")
		}
		if entry.IsDir() {
			return nil
		}
		file := sanitize.Bound(sanitize.Text(filepath.ToSlash(rel)), 1024)
		if entry.Type()&os.ModeSymlink != 0 {
			r.Rejected = append(r.Rejected, Issue{file, "symlink_refused"})
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
			return nil
		}
		r.JSONFiles++
		if r.JSONFiles > MaxFiles {
			return errors.New("artifact scan exceeds 512 JSON files")
		}
		before, err := root.Lstat(rel)
		if err != nil || !before.Mode().IsRegular() {
			r.Rejected = append(r.Rejected, Issue{file, "nonregular_or_unreadable_file"})
			return nil
		}
		f, err := root.Open(rel)
		if err != nil {
			r.Rejected = append(r.Rejected, Issue{file, "unreadable_file"})
			return nil
		}
		after, statErr := f.Stat()
		if statErr != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
			f.Close()
			r.Rejected = append(r.Rejected, Issue{file, "file_identity_changed"})
			return nil
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, evidence.MaxBundleBytes+1))
		f.Close()
		if readErr != nil {
			r.Rejected = append(r.Rejected, Issue{file, "unreadable_file"})
			return nil
		}
		l, code := decode(raw)
		if code == "other_schema" {
			r.Ignored = append(r.Ignored, Issue{file, code})
			return nil
		}
		if code != "" {
			r.Rejected = append(r.Rejected, Issue{file, code})
			return nil
		}
		l.attempt.Files = []string{file}
		groups[l.executionID] = append(groups[l.executionID], l)
		return nil
	})
	if err != nil {
		return result, err
	}
	result.records = map[string]loaded{}
	for _, copies := range groups {
		ids := map[string]bool{}
		for _, l := range copies {
			ids[l.attempt.ID] = true
		}
		if len(ids) > 1 {
			for _, l := range copies {
				r.Rejected = append(r.Rejected, Issue{l.attempt.Files[0], "conflicting_execution_records"})
			}
			continue
		}
		l := copies[0]
		for _, copy := range copies[1:] {
			l.attempt.Files = append(l.attempt.Files, copy.attempt.Files...)
			r.DuplicateCopies++
		}
		sort.Strings(l.attempt.Files)
		result.records[l.attempt.ID] = l
		r.Attempts = append(r.Attempts, l.attempt)
	}
	sort.Slice(r.Attempts, func(i, j int) bool {
		a, b := r.Attempts[i], r.Attempts[j]
		if a.StartedAt.Equal(b.StartedAt) {
			return a.ID < b.ID
		}
		return a.StartedAt.Before(b.StartedAt)
	})
	sort.Slice(r.Rejected, func(i, j int) bool { return r.Rejected[i].File < r.Rejected[j].File })
	result.Report = r
	result.summarize()
	return result, nil
}
