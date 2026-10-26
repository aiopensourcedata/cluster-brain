package batch

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/aiopensourcedata/cluster-brain/internal/evidence"
	"github.com/aiopensourcedata/cluster-brain/internal/experiments"
	"github.com/aiopensourcedata/cluster-brain/internal/jsoncheck"
)

const LedgerSchema = "cluster-brain/batch-ledger/v1"

// Events are immutable intent/finish records. An intent is not proof of a request.
type Event struct {
	SchemaVersion string    `json:"schemaVersion"`
	PlanID        string    `json:"planId"`
	SlotID        string    `json:"slotId"`
	Kind          string    `json:"kind"`
	At            time.Time `json:"at"`
	ResultSHA256  string    `json:"resultSha256,omitempty"`
	Outcome       string    `json:"outcome,omitempty"`
	Recovered     bool      `json:"recovered,omitempty"`
}

type store struct {
	root *os.Root
	lock *os.File
}

func (s *store) close() { s.lock.Close(); s.root.Close() }

func private(info os.FileInfo, directory bool) bool {
	return info != nil && info.Mode().Perm()&0077 == 0 && ((directory && info.IsDir()) || (!directory && info.Mode().IsRegular()))
}

func openStore(directory string, p experiments.Plan, dry bool) (_ *store, err error) {
	info, err := os.Lstat(directory)
	if os.IsNotExist(err) {
		if dry {
			return nil, nil
		}
		if err := os.Mkdir(directory, 0700); err != nil {
			return nil, err
		}
		parent, openErr := os.Open(filepath.Dir(directory))
		if openErr != nil {
			return nil, openErr
		}
		syncErr := parent.Sync()
		parent.Close()
		if syncErr != nil {
			return nil, syncErr
		}
		info, err = os.Lstat(directory)
	}
	if err != nil || !private(info, true) {
		return nil, errors.New("batch directory must be private (0700), regular and not a symlink")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	s := &store{root: root}
	defer func() {
		if err != nil {
			if s.lock != nil {
				s.lock.Close()
			}
			root.Close()
		}
	}()
	allowed := map[string]bool{"runner.lock": true, "plan.json": true, "ledger": true, "results": true}
	if err = s.entries(".", allowed, 4); err != nil {
		return nil, err
	}
	// Nonblocking OS locks release on process exit, including a crash. The file
	// itself stays in place; deleting it could create two independent locks.
	flags := os.O_RDWR
	if !dry {
		flags |= os.O_CREATE
	}
	if info, statErr := root.Lstat("runner.lock"); statErr == nil && !private(info, false) {
		return nil, errors.New("unsafe runner lock")
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return nil, statErr
	}
	s.lock, err = root.OpenFile("runner.lock", flags, 0600)
	if err != nil {
		return nil, errors.New("batch has no readable runner lock; use a new directory for execution")
	}
	if err = lockFile(s.lock); err != nil {
		return nil, errors.New("batch directory is locked by another runner or filesystem locking is unavailable")
	}
	if err = s.entries(".", allowed, 4); err != nil {
		return nil, err
	}
	for _, name := range []string{"ledger", "results"} {
		info, statErr := root.Lstat(name)
		if os.IsNotExist(statErr) && !dry {
			statErr = root.Mkdir(name, 0700)
			info, _ = root.Lstat(name)
		}
		if statErr != nil || !private(info, true) {
			return nil, errors.New("batch requires private ledger and results directories")
		}
	}
	raw, readErr := s.read("plan.json")
	if os.IsNotExist(readErr) && !dry {
		if err = s.entries("ledger", map[string]bool{}, 0); err != nil {
			return nil, err
		}
		if err = s.entries("results", map[string]bool{}, 0); err != nil {
			return nil, err
		}
		if err = s.write("plan.json", p); err != nil {
			return nil, err
		}
	} else {
		if readErr != nil {
			return nil, readErr
		}
		saved, decodeErr := experiments.DecodePlan(raw)
		if decodeErr != nil || saved.ID != p.ID {
			return nil, errors.New("batch directory belongs to another or invalid plan")
		}
	}
	ledger, results := map[string]bool{}, map[string]bool{}
	for _, slot := range p.Slots {
		ledger[slot.ID+"-intent.json"], ledger[slot.ID+"-finish.json"] = true, true
		results[slot.ID+".json"] = true
	}
	if err = s.entries("ledger", ledger, experiments.MaxSlots*2); err != nil {
		return nil, err
	}
	if err = s.entries("results", results, experiments.MaxSlots); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *store) entries(name string, allowed map[string]bool, limit int) error {
	f, err := s.root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && err != io.EOF {
		return err
	}
	if len(entries) > limit {
		return errors.New("unexpected files or directory entry bound exceeded")
	}
	for _, e := range entries {
		if !allowed[e.Name()] {
			return errors.New("unexpected file in batch directory")
		}
	}
	return nil
}

func (s *store) read(name string) ([]byte, error) {
	before, err := s.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !private(before, false) {
		return nil, errors.New("batch files must be private regular files, not symlinks")
	}
	f, err := s.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return nil, errors.New("batch file identity changed")
	}
	raw, err := io.ReadAll(io.LimitReader(f, evidence.MaxBundleBytes+1))
	if err != nil || len(raw) > evidence.MaxBundleBytes {
		return nil, errors.New("batch file unreadable or exceeds 2 MiB")
	}
	return raw, nil
}

func (s *store) write(name string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := s.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	// Keep a partial record on failure. Refusing it on resume is safer than
	// deleting an invocation intent whose durability is unknown.
	if _, err = f.Write(append(raw, '\n')); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return s.syncDirectory(name)
}

func (s *store) syncDirectory(name string) error {
	dir := "."
	if len(name) > 7 && name[:7] == "ledger/" {
		dir = "ledger"
	} else if len(name) > 8 && name[:8] == "results/" {
		dir = "results"
	}
	f, err := s.root.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func (s *store) event(name string, p experiments.Plan, slot experiments.Slot) (*Event, error) {
	raw, err := s.read(name)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e Event
	if jsoncheck.Unique(raw, 8) != nil || !jsoncheck.Fields(raw, reflect.TypeOf(e)) {
		return nil, errors.New("ambiguous ledger event")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || e.SchemaVersion != LedgerSchema || e.PlanID != p.ID || e.SlotID != slot.ID || e.At.IsZero() {
		return nil, errors.New("invalid ledger event")
	}
	switch e.Kind {
	case "intent", "unrecorded":
		if e.ResultSHA256 != "" || e.Outcome != "" || e.Recovered {
			return nil, errors.New("invalid non-result ledger event")
		}
	case "recorded":
		if !experiments.Digest.MatchString(e.ResultSHA256) || (e.Outcome != "complete" && e.Outcome != "failed") {
			return nil, errors.New("invalid recorded ledger event")
		}
	default:
		return nil, errors.New("unknown ledger event")
	}
	return &e, nil
}
