package fileundo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Only one file is published at a time under the existing edit lock.
// Turn bounds identify all its participating entries without copying any preimage.
const maxRestorePointerBytes = 1024
const activeRestoreName = "restore-active"

type restorePointer struct {
	First, Last, Index int
	Before, After      stamp
	Applied            bool
}

// journalBook loads each needed journal once and keeps its byte accounting current.
type journalBook struct {
	store    *Store
	inv      *inventory
	journals map[int]*rangeJournal
	conflict pathKey
}

func (s *Store) book(inv *inventory) *journalBook {
	return &journalBook{store: s, inv: inv, journals: make(map[int]*rangeJournal)}
}

func (book *journalBook) load(turn int) (*rangeJournal, error) {
	if j := book.journals[turn]; j != nil {
		return j, nil
	}
	j, size, err := book.store.load(turn)
	if err != nil {
		return nil, err
	}
	record := &rangeJournal{j, size}
	book.journals[turn] = record
	return record, nil
}

func (book *journalBook) save(turn int) error {
	j := book.journals[turn]
	other := book.inv.size - j.size
	if err := book.store.save(turn, j.j, other); err != nil {
		return err
	}
	info, err := os.Stat(book.store.path(turn))
	if err != nil {
		return err
	}
	j.size = info.Size()
	book.inv.size = other + j.size
	return nil
}

func (s *Store) activeRestore() (*restorePointer, error) {
	f, err := os.Open(filepath.Join(s.dir, activeRestoreName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxRestorePointerBytes+1))
	if err := errors.Join(readErr, f.Close()); err != nil {
		return nil, err
	}
	var p restorePointer
	if len(data) > maxRestorePointerBytes || json.Unmarshal(data, &p) != nil ||
		p.First < 1 || p.Last < p.First || p.Index < 0 || p.Index >= maxFiles {
		return nil, errors.New("invalid file restore intent")
	}
	return &p, nil
}

func (book *journalBook) setActive(p *restorePointer) error {
	path := filepath.Join(book.store.dir, activeRestoreName)
	if p == nil {
		if err := os.Remove(path); err != nil {
			return err
		}
	} else {
		data, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if len(data) > maxRestorePointerBytes {
			return errors.New("file restore intent is too large")
		}
		if err = writeJournal(path, data); err != nil {
			return err
		}
	}
	book.inv.active = p
	return nil
}

// apply publishes the reviewed endpoint once. A pending intent on return requires
// reconciliation before another file can use the slot.
func (book *journalBook) apply(ctx context.Context, steps []step, actual stamp) (published bool, err error) {
	anchor := steps[0]
	for len(steps) > 1 && steps[len(steps)-1].file.Done {
		steps = steps[:len(steps)-1]
	}
	e := anchor.file
	p := restorePointer{First: anchor.turn, Last: steps[len(steps)-1].turn, Index: anchor.index, Before: actual}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	err = book.store.replace(e, actual, e.Data, e.Original.Mode, e.Original.ID == "", func(next stamp) error {
		p.After = next
		if err := ctx.Err(); err != nil {
			return err
		}
		return book.setActive(&p)
	})
	if err != nil {
		// Conflicts are detected before publication, so other selected files may proceed.
		if errors.Is(err, errConflict) && book.inv.active != nil {
			if cleanErr := book.setActive(nil); cleanErr != nil {
				return false, errors.Join(err, cleanErr)
			}
		}
		return false, err
	}
	p.Applied = true
	if err := book.setActive(&p); err != nil {
		return true, err
	}
	return true, book.finishRestore(&p, steps)
}

func (book *journalBook) finishRestore(p *restorePointer, steps []step) error {
	for _, item := range steps {
		e := item.file
		if e.Done {
			continue
		}
		if item.turn == p.First {
			e.Restoring = &p.After
		} else {
			e.Restoring = nil
		}
		e.finish()
		if err := book.save(item.turn); err != nil {
			return err
		}
	}
	return book.setActive(nil)
}

// recoverRestore only reconciles journals. A later manual edit must never trigger
// a second workspace write or be treated as evidence of a published replacement.
func (book *journalBook) recoverRestore() (conflict pathKey, err error) {
	p := book.inv.active
	if p == nil {
		return pathKey{}, nil
	}
	first, err := book.load(p.First)
	if err != nil {
		return pathKey{}, err
	}
	if p.Index >= len(first.j.Entries) {
		return pathKey{}, errors.New("invalid file restore checkpoint position")
	}
	e := &first.j.Entries[p.Index]
	key := pathKey{e.Repo, string(e.Target)}
	if !p.Applied {
		var actual stamp
		_, _, accessErr := book.store.target(e)
		if accessErr == nil {
			actual, _, accessErr = book.store.observe(e.Repo, key.path)
		}
		if accessErr != nil || actual != p.After {
			// Before means the old operation no longer has permission to publish.
			// An unknown state belongs to the user and leaves the original checkpoints intact.
			if accessErr != nil || actual != p.Before {
				conflict = key
			}
			return conflict, book.setActive(nil)
		}
		applied := *p
		applied.Applied = true
		if err := book.setActive(&applied); err != nil {
			return pathKey{}, err
		}
		p = &applied
	}
	var steps []step
	for _, turn := range book.inv.turns {
		if turn < p.First || turn > p.Last {
			continue
		}
		j, err := book.load(turn)
		if err != nil {
			return pathKey{}, err
		}
		for i := range j.j.Entries {
			e := &j.j.Entries[i]
			if e.Repo == key.repo && string(e.Target) == key.path {
				steps = append(steps, step{turn: turn, index: i, file: e})
				break
			}
		}
	}
	return pathKey{}, book.finishRestore(p, steps)
}

func (s *Store) recoverForWrite(inv *inventory, repo, target string) error {
	if inv.active == nil {
		return nil
	}
	conflict, err := s.book(inv).recoverRestore()
	if err != nil {
		return fmt.Errorf("reconcile file restore: %w", err)
	}
	if conflict == (pathKey{repo, target}) {
		return errConflict
	}
	return nil
}

func (s *Store) reviewBook() (*journalBook, error) {
	inv, err := s.inventory()
	if err != nil {
		return nil, err
	}
	book := s.book(&inv)
	if inv.active != nil {
		conflictedKey, recoverErr := book.recoverRestore()
		if recoverErr != nil {
			return nil, fmt.Errorf("reconcile file restore: %w", recoverErr)
		}
		// Expiry was deferred for the active interval until its recovery finished.
		inv, err = s.inventory()
		if err != nil {
			return nil, err
		}
		book = s.book(&inv)
		book.conflict = conflictedKey
	}
	return book, nil
}

// history indexes the requested paths in one pass over the retained turn journals.
func (book *journalBook) history(ctx context.Context, from int, wanted map[pathKey]bool) (map[pathKey][]step, []pathKey, error) {
	histories := make(map[pathKey][]step)
	var order []pathKey
	for _, turn := range book.inv.turns {
		if turn < from {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		j, err := book.load(turn)
		if err != nil {
			return nil, nil, err
		}
		for i := range j.j.Entries {
			e := &j.j.Entries[i]
			k := pathKey{e.Repo, string(e.Target)}
			if wanted != nil && !wanted[k] {
				continue
			}
			if len(histories[k]) == 0 {
				order = append(order, k)
			}
			histories[k] = append(histories[k], step{turn: turn, index: i, file: e})
		}
	}
	return histories, order, nil
}
