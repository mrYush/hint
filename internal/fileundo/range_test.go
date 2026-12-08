package fileundo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (f fixture) writeTurn(t testing.TB, turn int, name, body string) {
	t.Helper()
	if err := f.s.Write(turn, f.id, f.root, filepath.Join(f.root.Dir(), name), []byte(body), nil, false); err != nil {
		t.Fatal(err)
	}
}

func TestMessageRestoreBoundariesAndSelection(t *testing.T) {
	f := setup(t)
	f.writeTurn(t, 1, "notes", "before")
	f.writeTurn(t, 2, "notes", "middle")
	f.writeTurn(t, 3, "other", "created")
	f.writeTurn(t, 4, "notes", "latest")
	plan, choices, report, err := f.s.Range(t.Context(), 2, nil, nil)
	if err != nil || len(choices) != 2 || !strings.Contains(choices[0].Detail, "-latest") || !strings.Contains(choices[0].Detail, "+before") || strings.Contains(choices[0].Detail, "middle") {
		t.Fatalf("preview %v: %v (%s)", choices, err, report)
	}
	for _, invalid := range [][]int{nil, {999}, {1, 1}} {
		if _, _, _, err := f.s.Range(t.Context(), 0, &plan, invalid); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	if _, _, report, err = f.s.Range(t.Context(), 0, &plan, []int{choices[0].ID}); err != nil || !strings.Contains(report, "restored") {
		t.Fatal(report, err)
	}
	for name, want := range map[string]string{"notes": "before", "other": "created"} {
		data, err := os.ReadFile(filepath.Join(f.root.Dir(), name))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q, %v", name, data, err)
		}
	}
	// The previous restore published the selected endpoint with a fresh identity.
	plan, choices, _, err = f.s.Range(t.Context(), 1, nil, nil)
	if err != nil || len(choices) != 2 || !strings.Contains(choices[0].Detail, "Remove created file") {
		t.Fatalf("earlier preview: %v %v", choices, err)
	}
	_, _, _, err = f.s.Range(t.Context(), 0, &plan, []int{choices[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.root.Dir(), "notes")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestMessageRestorePreservesExternalEdits(t *testing.T) {
	for _, when := range []string{"between turns", "after preview"} {
		t.Run(when, func(t *testing.T) {
			f := setup(t)
			name := filepath.Join(f.root.Dir(), "notes")
			manual := func() {
				if err := os.WriteFile(name, []byte("manual"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			f.writeTurn(t, 1, "notes", "first")
			if when == "between turns" {
				manual()
			}
			f.writeTurn(t, 2, "notes", "latest")
			plan, choices, report, err := f.s.Range(t.Context(), 1, nil, nil)
			want := "latest"
			if when == "after preview" {
				if err != nil || len(choices) != 1 {
					t.Fatal(choices, err)
				}
				manual()
				_, _, report, err = f.s.Range(t.Context(), 0, &plan, []int{choices[0].ID})
				want = "manual"
			} else if len(choices) != 0 {
				t.Fatal(choices)
			}
			if err != nil || !strings.Contains(report, "conflict") {
				t.Fatal(report, err)
			}
			data, err := os.ReadFile(name)
			if err != nil || string(data) != want {
				t.Fatalf("file = %q, %v", data, err)
			}
		})
	}
}

func TestMessageRestoreContinuesAfterInterruptedPublication(t *testing.T) {
	f := setup(t)
	f.writeTurn(t, 1, "notes", "first")
	f.writeTurn(t, 2, "notes", "second")
	// Simulate losing the process after publishing the second turn's restore.
	j, _, err := f.s.load(2)
	if err != nil {
		t.Fatal(err)
	}
	e := &j.Entries[0]
	if err := f.s.replace(e, e.Expected, e.Data, e.Original.Mode, false, func(next stamp) error { e.Restoring = &next; return f.s.save(2, j, 0) }); err != nil {
		t.Fatal(err)
	}
	plan, choices, report, err := f.s.Range(t.Context(), 1, nil, nil)
	if err != nil || len(choices) != 1 || !strings.Contains(choices[0].Detail, "Remove created file") {
		t.Fatal(choices, report, err)
	}
	_, _, report, err = f.s.Range(t.Context(), 0, &plan, []int{choices[0].ID})
	if err != nil || !strings.Contains(report, "restored") {
		t.Fatal(report, err)
	}
	if _, err := os.Stat(filepath.Join(f.root.Dir(), "notes")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestExpiredMessageRestoreRefusesPartialRange(t *testing.T) {
	f := setup(t)
	f.writeTurn(t, 1, "old", "a")
	f.writeTurn(t, 3, "new", "b")
	old := time.Now().Add(-retention - time.Hour)
	if err := os.Chtimes(f.s.path(1), old, old); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, _, _, err := f.s.Range(t.Context(), 1, nil, nil); err == nil {
			t.Fatal("accepted expired range")
		}
	}
	if _, choices, _, err := f.s.Range(t.Context(), 2, nil, nil); err != nil || len(choices) != 1 {
		t.Fatal(choices, err)
	}
}
