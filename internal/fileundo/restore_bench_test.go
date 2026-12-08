package fileundo

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type restoreScenario struct {
	name                        string
	turns, files, originalBytes int
}

func (s restoreScenario) checkpoint(b *testing.B) fixture {
	b.Helper()
	f := setup(b)
	original := bytes.Repeat([]byte{0xff}, s.originalBytes)
	for i := range s.files {
		name := fmt.Sprintf("file-%03d", i)
		if len(original) > 0 {
			if err := os.WriteFile(filepath.Join(f.root.Dir(), name), original, 0600); err != nil {
				b.Fatal(err)
			}
		}
		for turn := 1; turn <= s.turns; turn++ {
			f.writeTurn(b, turn, name, fmt.Sprintf("revision %d", turn))
		}
	}
	return f
}

func (s restoreScenario) preview(b *testing.B, f fixture) (RangePlan, []Choice) {
	b.Helper()
	plan, choices, report, err := f.s.Range(b.Context(), 1, nil, nil)
	if err != nil || len(choices) != s.files {
		b.Fatalf("preview = %d files, %v: %s", len(choices), err, report)
	}
	return plan, choices
}

func BenchmarkMessageRestore(b *testing.B) {
	for _, s := range []restoreScenario{
		{"100TurnsOneFile", 100, 1, 0},
		{"128FilesOneTurn", 1, 128, 0},
		{"NearSessionLimit", 1, 3, (8 << 20) - 2048},
	} {
		b.Run(s.name+"/Preview", func(b *testing.B) {
			f := s.checkpoint(b)
			b.ReportAllocs()
			for b.Loop() {
				s.preview(b, f)
			}
		})
		b.Run(s.name+"/Confirm", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				f := s.checkpoint(b)
				plan, choices := s.preview(b, f)
				ids := make([]int, len(choices))
				for i, c := range choices {
					ids[i] = c.ID
				}
				b.StartTimer()
				if _, _, _, err := f.s.Range(b.Context(), 0, &plan, ids); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
