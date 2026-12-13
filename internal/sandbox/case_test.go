//go:build (darwin && !ios) || windows || (linux && !android)

package sandbox

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMirrorCaseComparison(t *testing.T) {
	const original = "src/Allowed.txt"
	for _, tc := range []struct {
		path        string
		insensitive bool
		want        bool
	}{
		{original, false, true},
		{original, true, true},
		{"src/allowed.txt", false, false},
		{"SRC/allowed.txt", true, true},
		{"other/allowed.txt", true, false},
	} {
		if got := samePath(original, tc.path, tc.insensitive); got != tc.want {
			t.Errorf("samePath(%q, %q, %t) = %t, want %t", original, tc.path, tc.insensitive, got, tc.want)
		}
	}
}

func TestMirrorAllowedCaseVariant(t *testing.T) {
	r := testRoot(t)
	put(t, r.Dir(), "Allowed.txt", "original")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()

	// The project and temporary directory can live on different volumes.
	for name, side := range map[string]*tree{"project": m.host, "copy": m.job} {
		t.Run(name, func(t *testing.T) {
			dir := side.root.Dir()
			original, err := os.Stat(filepath.Join(dir, "Allowed.txt"))
			if err != nil {
				t.Fatal(err)
			}
			variant, err := os.Stat(filepath.Join(dir, "allowed.txt"))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			aliases := err == nil
			if runtime.GOOS == "darwin" && side.caseInsensitive != aliases {
				t.Fatalf("case-insensitive policy = %t, actual alias = %t", side.caseInsensitive, aliases)
			}
			var data strings.Builder
			if !aliases {
				if _, _, err := side.inspect("allowed.txt", &data); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("case variant on a sensitive volume: %v", err)
				}
				return
			}
			if !os.SameFile(original, variant) {
				t.Fatal("case variant resolved to a different file")
			}
			if side.caseInsensitive {
				if _, _, err := side.inspect("allowed.txt", &data); err != nil || data.String() != "original" {
					t.Fatalf("case variant read %q, %v", data.String(), err)
				}
			}
		})
	}
}

func TestMirrorDeniedCaseVariant(t *testing.T) {
	r := testRoot(t)
	r = r.Deny(filepath.Join(r.Dir(), "Protected.txt"))
	put(t, r.Dir(), "protected.txt", "private")
	put(t, r.Dir(), "Protected.txt.bak", "allowed")
	m, err := newMirror(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.close(); err != nil {
			t.Error(err)
		}
	}()
	missing(t, m.dir, "Protected.txt")
	missing(t, m.dir, "protected.txt")
	checkFile(t, m.dir, "Protected.txt.bak", "allowed")
	put(t, m.dir, "PROTECTED.TXT", "pending")
	if err := m.sync(); err == nil || !strings.Contains(err.Error(), "protected path") {
		t.Fatalf("expected rejection of a protected case variant, got %v", err)
	}
	checkFile(t, r.Dir(), "protected.txt", "private")
}
