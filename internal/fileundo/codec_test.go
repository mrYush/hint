package fileundo

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mrYush/hint/internal/tool"
)

func TestWriteFailureDistinguishesPublication(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		t.Run(fmt.Sprintf("save-%d", failAt), func(t *testing.T) {
			f := setup(t)
			path := filepath.Join(f.root.Dir(), "notes")
			original := "base"
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			persist := f.s.persist
			calls := 0
			injected := errors.New("checkpoint disk full")
			f.s.persist = func(name string, b []byte, mtime time.Time) error {
				calls++
				if calls == failAt {
					return injected
				}
				return persist(name, b, mtime)
			}
			added := "base\nappended"
			err := f.s.Write(1, f.id, f.root, path, []byte(added), &original, false)
			var applied *tool.AppliedError
			if !errors.Is(err, injected) || errors.As(err, &applied) != (failAt == 2) {
				t.Fatalf("write: %v", err)
			}
			want := original
			if failAt == 2 {
				want = added
			}
			data, err := os.ReadFile(path)
			if err != nil || string(data) != want {
				t.Fatalf("after fault: %q, %v", data, err)
			}
			f.s = New(f.s.sessions, strings.TrimSuffix(f.s.dir, ".undo"), f.s.ws)
			if failAt == 1 {
				if err := f.s.Write(1, f.id, f.root, path, []byte(added), &original, false); err != nil {
					t.Fatal(err)
				}
			} else {
				// A subsequent approved edit extends the published version once.
				if err := f.s.Write(1, f.id, f.root, path, []byte(added+"!"), &added, false); err != nil {
					t.Fatal(err)
				}
			}
			plan, _ := f.review(t, nil)
			if !plan.HasChanges() {
				t.Fatal("lost the original checkpoint")
			}
			f.review(t, &plan)
			data, err = os.ReadFile(path)
			if err != nil || string(data) != original {
				t.Fatalf("after undo: %q, %v", data, err)
			}
		})
	}
}

func TestRetryPreparedWriteFromPrevious(t *testing.T) {
	for _, shape := range []string{"create", "edit", "second-edit", "manual-replacement"} {
		for _, preview := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/preview=%t", shape, preview), func(t *testing.T) {
				f := setup(t)
				path := filepath.Join(f.root.Dir(), "notes")
				create := shape == "create"
				before := ""
				if !create {
					before = "original"
					if err := os.WriteFile(path, []byte(before), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if shape == "second-edit" {
					f.edit(t, "notes", "published")
					before = "published"
				}

				// Stop after the prepare record has reached disk, before renaming the file.
				persist := f.s.persist
				stop := errors.New("stop before publishing the edit")
				f.s.persist = func(path string, data []byte, mtime time.Time) error {
					if err := persist(path, data, mtime); err != nil {
						return err
					}
					return stop
				}
				err := f.s.Write(1, f.id, f.root, path, []byte("interrupted"), &before, create)
				var applied *tool.AppliedError
				if !errors.Is(err, stop) || errors.As(err, &applied) {
					t.Fatalf("interrupted write: %v", err)
				}
				f.s = New(f.s.sessions, strings.TrimSuffix(f.s.dir, ".undo"), f.s.ws)
				if shape == "manual-replacement" {
					if err := os.Rename(path, path+".bak"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(before), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if preview {
					f.review(t, nil)
				}
				err = f.s.Write(1, f.id, f.root, path, []byte("approved"), &before, create)
				if shape == "manual-replacement" {
					if !errors.Is(err, errConflict) {
						t.Fatalf("manual replacement: %v", err)
					}
					data, err := os.ReadFile(path)
					if err != nil || string(data) != before {
						t.Fatalf("manual replacement after retry = %q, %v", data, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("approved retry: %v", err)
				}
				data, err := os.ReadFile(path)
				if err != nil || string(data) != "approved" {
					t.Fatalf("after retry = %q, %v", data, err)
				}
				plan, _ := f.review(t, nil)
				f.review(t, &plan)
				data, err = os.ReadFile(path)
				if create {
					if !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("after undo of create = %q, %v", data, err)
					}
				} else if err != nil || string(data) != "original" {
					t.Fatalf("after undo of edit = %q, %v", data, err)
				}
			})
		}
	}
}

// oldStamp and oldEntry reproduce the version 1 encoding, including nulls and
// decimal byte arrays. This fixture must remain independent of current tags.
type oldStamp struct {
	ID       string
	Hash     [32]byte
	Mode     os.FileMode
	Modified int64
}
type oldEntry struct {
	Repo                string
	Path, Target        []byte
	Original            oldStamp
	Data                []byte
	Expected            oldStamp
	Previous, Restoring *oldStamp
	Done                bool
}

func oldFingerprint(s stamp) oldStamp {
	return oldStamp{ID: s.ID, Hash: s.Hash, Mode: s.Mode, Modified: s.Modified}
}

func oldFormat(t *testing.T, f fixture, turn int) {
	t.Helper()
	j, _, err := f.s.load(turn)
	if err != nil {
		t.Fatal(err)
	}
	wire := struct {
		Version int
		Entries []oldEntry
	}{Version: 1}
	for i, e := range j.Entries {
		record := oldEntry{Repo: e.Repo, Path: e.Path, Target: e.Target, Original: oldFingerprint(e.Original), Data: e.Data, Expected: oldFingerprint(e.Expected)}
		// Include completed version 1 receipts from an interrupted batch.
		if i < 16 {
			if err := os.Remove(filepath.Join(f.root.Dir(), string(e.Path))); err != nil {
				t.Fatal(err)
			}
			record.Done, record.Expected, record.Restoring = true, oldStamp{}, &oldStamp{}
		}
		wire.Entries = append(wire.Entries, record)
	}
	data, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJournal(f.s.path(turn), data); err != nil {
		t.Fatal(err)
	}
}

// fillCheckpoint writes a valid earlier journal containing three regular file
// preimages. Only the newest turn belongs to the restore under test.
func fillCheckpoint(t *testing.T, f fixture, budget int64) {
	t.Helper()
	j := journal{Version: 2}
	for i := range 3 {
		name := []byte(fmt.Sprintf("old-%d", i))
		orig := stamp{ID: fmt.Sprintf("a:%d", i+1), Hash: sha256.Sum256([]byte("x")), Mode: 0600, Modified: 1}
		j.Entries = append(j.Entries, entry{Repo: f.id, Path: name, Target: name, Original: orig, Expected: orig, Data: []byte("x")})
	}
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	// Each one-byte preimage currently occupies four base64 characters.
	n := (int(budget) - len(b) + 12) / 4 * 3
	for i := range j.Entries {
		take := min(9<<20, n)
		j.Entries[i].Data = make([]byte, take)
		j.Entries[i].Original.Hash = sha256.Sum256(j.Entries[i].Data)
		n -= take
	}
	if n != 0 {
		t.Fatal("fixture too large")
	}
	if err := f.s.save(1, j, 0); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreAtCheckpointLimit(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%t", legacy), func(t *testing.T) {
			f := setup(t)
			for i := range maxFiles {
				f.writeTurn(t, 2, fmt.Sprintf("new-%03d", i), "generated")
			}
			reserve := int64(maxRestorePointerBytes + 8)
			active := maxFiles
			if legacy {
				oldFormat(t, f, 2)
				reserve = 8
				active -= 16
			}
			old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
			if err := os.Chtimes(f.s.path(2), old, old); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(f.s.path(2))
			if err != nil {
				t.Fatal(err)
			}
			fillCheckpoint(t, f, maxJournal-before.Size()-reserve)
			info, err := os.Stat(f.s.path(1))
			if err != nil {
				t.Fatal(err)
			}
			free := maxJournal - before.Size() - info.Size()
			if free < reserve-4 || free > reserve+4 {
				t.Fatalf("fixture headroom = %d, want around %d", free, reserve)
			}
			plan, _, err := f.s.Review(t.Context(), 2, nil)
			if err != nil || len(plan.eligible) != active {
				t.Fatalf("eligible=%d, %v", len(plan.eligible), err)
			}
			after, err := os.Stat(f.s.path(2))
			if err != nil || !after.ModTime().Equal(old) {
				t.Fatalf("expiry changed after preview: %v (%v)", after, err)
			}
			_, report, err := f.s.Review(t.Context(), 0, &plan)
			if err != nil || strings.Contains(report, "pending") {
				t.Fatal(report, err)
			}
			for i := range maxFiles {
				if _, err := os.Stat(filepath.Join(f.root.Dir(), fmt.Sprintf("new-%03d", i))); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("created file %d survived: %v", i, err)
				}
			}
			inv, err := f.s.inventory()
			if err != nil || inv.size > maxJournal-maxRestorePointerBytes {
				t.Fatalf("session bytes=%d: %v", inv.size, err)
			}
		})
	}
}
