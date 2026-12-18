package fileundo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Cancel as soon as the old multi-turn algorithm publishes an unreviewed version.
type cancelAtIntermediate struct {
	context.Context
	cancel context.CancelFunc
	path   string
}

func (c cancelAtIntermediate) Err() error {
	b, _ := os.ReadFile(c.path)
	if string(b) == "middle" {
		c.cancel()
	}
	return c.Context.Err()
}

func TestMessageRestorePublishesOnlyFinalVersion(t *testing.T) {
	f := setup(t)
	path := filepath.Join(f.root.Dir(), "notes")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	f.writeTurn(t, 1, "notes", "middle")
	f.writeTurn(t, 2, "notes", "latest")
	plan, choices, text, err := f.s.Range(t.Context(), 1, nil, nil)
	if err != nil || len(choices) != 1 || strings.Contains(choices[0].Detail, "middle") {
		t.Fatalf("invalid aggregate preview: %v, %s, %v", choices, text, err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	_, _, text, err = f.s.Range(cancelAtIntermediate{ctx, stop, path}, 0, &plan, []int{choices[0].ID})
	if err != nil {
		t.Fatalf("restore: %s (%v)", text, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatalf("file=%q: %v", b, err)
	}
}

func TestSequentialSingleTurnRestoreUsesProvenIdentity(t *testing.T) {
	for _, manual := range []bool{false, true} {
		name := "untouched"
		if manual {
			name = "manual replacement"
		}
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.writeTurn(t, 1, "notes", "first")
			f.writeTurn(t, 2, "notes", "second")
			p, text, err := f.s.Review(t.Context(), 1, nil)
			if err != nil || p.HasChanges() || !strings.Contains(text, "conflict") {
				t.Fatal(text, err)
			}
			p, text, err = f.s.Review(t.Context(), 2, nil)
			if err != nil || !p.HasChanges() {
				t.Fatal(text, err)
			}
			_, text, err = f.s.Review(t.Context(), 0, &p)
			if err != nil || !strings.Contains(text, "restored") {
				t.Fatal(text, err)
			}
			path := filepath.Join(f.root.Dir(), "notes")
			if manual {
				fi, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.Rename(path, path+".keep"); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, []byte("first"), fi.Mode().Perm()); err != nil {
					t.Fatal(err)
				}
				if err = os.Chtimes(path, fi.ModTime(), fi.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			reopened := New(f.s.sessions, strings.TrimSuffix(f.s.dir, ".undo"), f.s.ws)
			p, text, err = reopened.Review(t.Context(), 1, nil)
			if err != nil {
				t.Fatal(err)
			}
			if manual {
				if p.HasChanges() || !strings.Contains(text, "conflict") {
					t.Fatal(text)
				}
				return
			}
			if !p.HasChanges() {
				t.Fatal(text)
			}
			if _, _, err = reopened.Review(t.Context(), 0, &p); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
}

// Store a real prepared intent and reproduce the boundaries around the one rename.
// Restart through the public review path so recovery, retention and authorization run.
func TestReopenMultiTurnIntent(t *testing.T) {
	for _, state := range []string{"prepared", "published", "published then manual", "applied then manual", "partially finalized", "expired pending"} {
		t.Run(state, func(t *testing.T) {
			f := setup(t)
			path := filepath.Join(f.root.Dir(), "notes")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			f.writeTurn(t, 1, "notes", "middle")
			f.writeTurn(t, 2, "notes", "latest")
			inv, err := f.s.inventory()
			if err != nil {
				t.Fatal(err)
			}
			book := f.s.book(&inv)
			a, err := book.load(1)
			if err != nil {
				t.Fatal(err)
			}
			b, err := book.load(2)
			if err != nil {
				t.Fatal(err)
			}
			first := &a.j.Entries[0]
			last := &b.j.Entries[0]
			p := restorePointer{First: 1, Last: 2, Before: last.Expected}
			stop := errors.New("stop before publication")
			err = f.s.replace(first, p.Before, first.Data, first.Original.Mode, false, func(next stamp) error {
				p.After = next
				if err := book.setActive(&p); err != nil {
					return err
				}
				if state == "prepared" {
					return stop
				}
				return nil
			})
			if err != nil && !errors.Is(err, stop) {
				t.Fatal(err)
			}
			if state == "applied then manual" || state == "partially finalized" {
				p.Applied = true
				if err := book.setActive(&p); err != nil {
					t.Fatal(err)
				}
			}
			if state == "partially finalized" {
				last.finish()
				if err := book.save(2); err != nil {
					t.Fatal(err)
				}
			}
			if state == "expired pending" {
				old := time.Now().Add(-retention - time.Hour)
				for turn := 1; turn <= 2; turn++ {
					if err := os.Chtimes(f.s.path(turn), old, old); err != nil {
						t.Fatal(err)
					}
				}
			}
			manual := strings.HasSuffix(state, "manual")
			if manual {
				if err := os.WriteFile(path, []byte("manual"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopened := New(f.s.sessions, strings.TrimSuffix(f.s.dir, ".undo"), f.s.ws)
			plan, text, err := reopened.Review(t.Context(), 2, nil)
			if err != nil {
				t.Fatal(text, err)
			}
			want := "original"
			if state == "prepared" {
				want = "latest"
			} else if manual {
				want = "manual"
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("file=%q want %q (%v)", got, want, err)
			}
			if plan.HasChanges() != (state == "prepared") {
				t.Fatal(text)
			}
			if state == "published then manual" && !strings.Contains(text, "conflict") {
				t.Fatal(text)
			}
			if state != "prepared" && state != "published then manual" {
				for turn := 1; turn <= 2; turn++ {
					j, _, err := reopened.load(turn)
					if err != nil || !j.Entries[0].Done {
						t.Fatalf("turn %d incomplete: %v", turn, err)
					}
				}
			}
			if active, err := reopened.activeRestore(); active != nil || err != nil {
				t.Fatal(active, err)
			}
		})
	}
}

func TestSingleRestoreWithLaterUnpublishedWrite(t *testing.T) {
	for _, earlierWrite := range []bool{false, true} {
		name := "only attempted write"
		if earlierWrite {
			name = "after a published write in the same turn"
		}
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			f.writeTurn(t, 1, "notes", "first")
			f.writeTurn(t, 2, "other", "unrelated")
			if earlierWrite {
				f.writeTurn(t, 2, "notes", "second")
			}
			// Leave the new identity in the journal and stop before the workspace rename.
			stop := errors.New("stop after persisting intent")
			f.s.persist = func(path string, data []byte, at time.Time) error {
				if err := writeJournalAt(path, data, at); err != nil {
					return err
				}
				return stop
			}
			path := filepath.Join(f.root.Dir(), "notes")
			err := f.s.Write(2, f.id, f.root, path, []byte("unpublished"), nil, false)
			if !errors.Is(err, stop) {
				t.Fatal(err)
			}
			f.s.persist = writeJournalAt
			plan, report := f.review(t, nil)
			if earlierWrite {
				if plan.HasChanges() || !strings.Contains(report, "conflict") {
					t.Fatal(report)
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != "second" {
					t.Fatalf("later published write = %q, %v", got, err)
				}
				return
			}
			if !plan.HasChanges() {
				t.Fatal(report)
			}
			_, report = f.review(t, &plan)
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(report, err)
			}
			_, choices, report, err := f.s.Range(t.Context(), 1, nil, nil)
			if err != nil || strings.Contains(report, "conflict") || len(choices) != 1 || !strings.Contains(choices[0].Label, "other") {
				t.Fatal(choices, report, err)
			}
		})
	}
}
