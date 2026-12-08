// Package fileundo keeps private, turn-scoped checkpoints for recorded sessions.
package fileundo

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrYush/hint/internal/session"
	"github.com/mrYush/hint/internal/tool"
	"github.com/mrYush/hint/internal/workspace"
)

const (
	maxFile    = 10 << 20
	maxJournal = 32 << 20
	maxFiles   = 128
	retention  = 7 * 24 * time.Hour
)

var errConflict = errors.New("file changed since the recorded edit")

// Store belongs to a single recorded session and reuses its workspace authority.
type Store struct {
	dir      string
	sessions *session.Store
	ws       *workspace.Session
	persist  func(string, []byte, time.Time) error
}

// New opens checkpoints lazily beside the private session journal.
func New(s *session.Store, journal string, ws *workspace.Session) *Store {
	return &Store{dir: journal + ".undo", sessions: s, ws: ws, persist: writeJournalAt}
}

// Fingerprints include native identity so an identical replacement is still a conflict.
type stamp struct {
	ID       string      `json:",omitempty"`
	Hash     digest      `json:",omitzero"`
	Mode     os.FileMode `json:",omitempty"`
	Modified int64       `json:",omitempty"`
}

type entry struct {
	Repo string
	// Paths are byte strings so JSON preserves non-UTF-8 filesystem names.
	Path, Target []byte
	Original     stamp  `json:",omitzero"`
	Data         []byte `json:",omitempty"`
	Expected     stamp  `json:",omitzero"`
	// Previous identifies an interrupted write whose rename did not take place.
	Previous *stamp `json:",omitempty"`
	// Restoring links the published restore to Original across retries and later restores.
	Restoring *stamp `json:",omitempty"`
	Receipt   []byte `json:",omitempty"`
	Done      bool
}

type journal struct {
	Version int
	Entries []entry
}

type inventory struct {
	active  *restorePointer
	turns   []int
	expired int
	latest  int
	size    int64
}

func (s *Store) inventory() (inventory, error) {
	var result inventory
	files, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	result.active, err = s.activeRestore()
	if err != nil {
		return result, err
	}
	// Record the highest expired turn before deleting any journal it covers.
	floor := filepath.Join(s.dir, "expired-through")
	raw, readErr := os.ReadFile(floor)
	if readErr == nil {
		result.expired, err = strconv.Atoi(string(raw))
		if err != nil || result.expired < 1 {
			return result, errors.New("invalid checkpoint expiry record")
		}
	} else if !errors.Is(readErr, os.ErrNotExist) {
		return result, readErr
	}
	for _, file := range files {
		if file.Name() == "expired-through" || file.Name() == activeRestoreName {
			continue
		}
		path := filepath.Join(s.dir, file.Name())
		// A process may have stopped after syncing the journal but before renaming it.
		if strings.HasPrefix(file.Name(), ".pending-") {
			if err := os.Remove(path); err != nil {
				return result, err
			}
			continue
		}
		turn, err := strconv.Atoi(strings.TrimSuffix(file.Name(), ".json"))
		if err != nil || turn < 1 || file.Name() != strconv.Itoa(turn)+".json" {
			return result, fmt.Errorf("unexpected undo journal entry %q", file.Name())
		}
		info, err := file.Info()
		if err != nil {
			return result, err
		}
		if !info.Mode().IsRegular() {
			return result, fmt.Errorf("invalid undo journal file")
		}
		pinned := result.active != nil && turn >= result.active.First && turn <= result.active.Last
		if !pinned && time.Since(info.ModTime()) >= retention {
			if turn > result.expired {
				if err := writeJournal(floor, []byte(strconv.Itoa(turn))); err != nil {
					return result, err
				}
				result.expired = turn
			}
			if err := os.Remove(path); err != nil {
				return result, err
			}
			continue
		}
		result.size += info.Size()
		result.latest = max(result.latest, turn)
		result.turns = append(result.turns, turn)
	}
	slices.Sort(result.turns)
	if result.size > maxJournal-maxRestorePointerBytes {
		if err := s.compactLegacy(&result); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (s *Store) path(turn int) string { return filepath.Join(s.dir, strconv.Itoa(turn)+".json") }

func (s *Store) load(turn int) (journal, int64, error) {
	path := s.path(turn)
	info, err := os.Stat(path)
	if err != nil {
		return journal{}, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxJournal {
		return journal{}, 0, errors.New("invalid undo journal size")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return journal{}, 0, err
	}
	var j journal
	if err = json.Unmarshal(b, &j); err != nil {
		return j, 0, err
	}
	if (j.Version != 1 && j.Version != 2) || len(j.Entries) > maxFiles {
		return j, 0, errors.New("unsupported undo journal")
	}
	for i := range j.Entries {
		e := &j.Entries[i]
		if e.Done && e.Restoring != nil {
			e.finish()
		}
	}
	return j, info.Size(), nil
}

func (s *Store) save(turn int, j journal, otherBytes int64) error {
	j.Version = 2
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if int64(len(b))+otherBytes > maxJournal {
		return errors.New("session undo budget exceeded (32 MiB)")
	}
	if err = os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	return s.persist(s.path(turn), b, time.Time{})
}

func writeJournal(path string, b []byte) error {
	return writeJournalAt(path, b, time.Time{})
}

func writeJournalAt(path string, b []byte, mtime time.Time) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".pending-")
	if err != nil {
		return err
	}
	defer func() {
		if removeErr := os.Remove(f.Name()); !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, err = f.Write(b)
	if err == nil && !mtime.IsZero() {
		err = os.Chtimes(f.Name(), mtime, mtime)
	}
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func canonical(abs string) (string, error) {
	real, err := filepath.EvalSymlinks(abs)
	if !errors.Is(err, os.ErrNotExist) {
		return real, err
	}
	// A dangling final link is distinct from an absent file.
	if _, linkErr := os.Lstat(abs); !errors.Is(linkErr, os.ErrNotExist) {
		return "", fmt.Errorf("unresolved file: %w", err)
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(abs)), nil
}

func (s *Store) observe(repo, rel string) (st stamp, data []byte, err error) {
	l, err := s.ws.Resolve(repo, rel)
	if err != nil {
		return st, nil, err
	}
	f, err := l.OpenRegular()
	if errors.Is(err, os.ErrNotExist) && !errors.Is(err, workspace.ErrRootUnavailable) {
		return st, nil, nil
	}
	if err != nil {
		return st, nil, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return st, nil, err
	}
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return st, nil, errors.New("special file mode cannot be checkpointed")
	}
	if info.Size() > maxFile {
		return st, nil, errors.New("file exceeds 10 MiB undo limit")
	}
	data, err = io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return st, nil, err
	}
	after, err := l.Stat()
	if err != nil {
		return st, nil, err
	}
	if !os.SameFile(info, after) || int64(len(data)) != info.Size() || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) || after.Mode() != info.Mode() {
		return st, nil, errConflict
	}
	id, err := fileID(f, info)
	if err != nil {
		return st, nil, err
	}
	return stamp{ID: id, Hash: sha256.Sum256(data), Mode: info.Mode().Perm(), Modified: info.ModTime().UnixNano()}, data, nil
}

// target rechecks the logical path and its saved canonical destination.
func (s *Store) target(e *entry) (tool.Root, string, error) {
	root, _, err := s.ws.ToolRoot(e.Repo)
	if err != nil {
		return root, "", err
	}
	rel := string(e.Path)
	if !filepath.IsLocal(rel) || !filepath.IsLocal(string(e.Target)) {
		return root, "", tool.ErrOutsideRoot
	}
	abs, err := root.ResolveExact(rel)
	if err != nil {
		return root, "", err
	}
	real, err := canonical(abs)
	if err != nil {
		return root, "", err
	}
	if root.Rel(real) != string(e.Target) {
		return root, "", errConflict
	}
	abs, err = root.ResolveExact(real)
	return root, abs, err
}

func (e *entry) matches(st stamp) bool {
	return st == e.Expected || (e.Previous != nil && st == *e.Previous)
}

// replace persists the intended identity before publishing a staged file or deletion.
func (s *Store) replace(e *entry, current stamp, data []byte, mode os.FileMode, remove bool, prepare func(stamp) error) (err error) {
	root, abs, err := s.target(e)
	if err != nil {
		return err
	}
	var tmp string
	var next stamp
	if !remove {
		tmp, err = root.StageFile(abs, data, mode)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil {
				return
			}
			if cleanup := root.Remove(tmp); !errors.Is(cleanup, os.ErrNotExist) {
				err = errors.Join(err, cleanup)
			}
		}()
		next, _, err = s.observe(e.Repo, root.Rel(tmp))
		if err != nil {
			return err
		}
	}
	if err := prepare(next); err != nil {
		return err
	}
	if _, _, err = s.target(e); err != nil {
		return err
	}
	actual, _, err := s.observe(e.Repo, string(e.Target))
	if err != nil {
		return err
	}
	if actual != current {
		return errConflict
	}
	if remove {
		return root.Remove(abs)
	}
	return root.Rename(tmp, abs)
}

// Write captures the first preimage and records the expected result of each approved edit.
func (s *Store) Write(turn int, repo string, root tool.Root, abs string, data []byte, before *string, create bool) (err error) {
	lock, err := s.sessions.LockFileEdits()
	if err != nil {
		return fmt.Errorf("acquire file edit lock: %w", err)
	}
	applied := false
	defer func() {
		err = errors.Join(err, lock.Close())
		if applied && err != nil {
			err = &tool.AppliedError{Err: err}
		}
	}()
	if turn < 1 || len(data) > maxFile {
		return errors.New("recorded edit requires a valid turn and at most 10 MiB per file")
	}
	// Check the actual session location even when XDG_DATA_HOME uses a symlink.
	storage, err := filepath.EvalSymlinks(filepath.Dir(s.dir))
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root.Dir(), storage); err == nil && filepath.IsLocal(rel) {
		return errors.New("undo storage must be outside the edited workspace root")
	}
	inv, err := s.inventory()
	if err != nil {
		return err
	}
	real, err := canonical(abs)
	if err != nil {
		return err
	}
	target := root.Rel(real)
	if err := s.recoverForWrite(&inv, repo, target); err != nil {
		return err
	}
	j, size, err := s.load(turn)
	if errors.Is(err, os.ErrNotExist) {
		j = journal{Version: 2}
	} else if err != nil {
		return err
	}
	other := inv.size - size + maxRestorePointerBytes
	current, old, err := s.observe(repo, target)
	if err != nil {
		return err
	}
	if before != nil && ((current.ID == "") != create || string(old) != *before) {
		return errConflict
	}
	var e *entry
	for i := range j.Entries {
		item := &j.Entries[i]
		if item.Repo == repo && string(item.Target) == target {
			e = item
			break
		}
	}
	if e == nil {
		if len(j.Entries) >= maxFiles {
			return errors.New("turn undo budget exceeded (128 files)")
		}
		j.Entries = append(j.Entries, entry{Repo: repo, Path: []byte(root.Rel(abs)), Target: []byte(target), Original: current, Data: old})
		e = &j.Entries[len(j.Entries)-1]
	} else if e.Done || !e.matches(current) {
		return errConflict
	}
	mode := current.Mode
	if current.ID == "" {
		mode = 0644
	}
	err = s.replace(e, current, data, mode, false, func(next stamp) error {
		e.Previous = &current
		e.Expected = next
		return s.save(turn, j, other)
	})
	if err != nil {
		return err
	}
	applied = true
	e.Previous = nil
	return s.save(turn, j, other)
}
