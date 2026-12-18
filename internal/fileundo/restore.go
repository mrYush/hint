package fileundo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrYush/hint/internal/diff"
)

// Plan binds explicit user confirmation to the files eligible at preview time.
type Plan struct {
	Turn     int
	eligible map[int]stamp
}

// HasChanges reports whether the preview contains a restorable file.
func (p Plan) HasChanges() bool { return len(p.eligible) > 0 }

// Review previews a numbered turn, or the latest checkpoint when turn is zero.
// A confirmed plan applies only its previewed files and rechecks each one.
func (s *Store) Review(ctx context.Context, turn int, confirmed *Plan) (plan Plan, report string, err error) {
	lock, err := s.sessions.LockFileEdits()
	if err != nil {
		return plan, "", err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	book, err := s.reviewBook()
	if err != nil {
		return plan, "", err
	}
	if confirmed != nil {
		turn = confirmed.Turn
	} else if turn == 0 {
		turn = book.inv.latest
	}
	journal, err := book.load(turn)
	if errors.Is(err, os.ErrNotExist) {
		return plan, "No retained file checkpoint for this turn.", nil
	}
	if err != nil {
		return plan, "", err
	}
	j := journal.j
	var later map[pathKey][]step
	if turn < book.inv.latest {
		wanted := make(map[pathKey]bool, len(j.Entries))
		for i := range j.Entries {
			e := &j.Entries[i]
			wanted[pathKey{e.Repo, string(e.Target)}] = true
		}
		later, _, err = book.history(ctx, turn+1, wanted)
		if err != nil {
			return plan, "", err
		}
	}
	plan = Plan{Turn: turn, eligible: make(map[int]stamp)}
	aliases := make(map[string]string)
	roots, _ := s.ws.Snapshot()
	for _, root := range roots {
		aliases[root.ID] = root.Alias
	}
	var b strings.Builder
	fmt.Fprintf(&b, "File edits in turn %d:\n", turn)
	for i := range j.Entries {
		if err = ctx.Err(); err != nil {
			return plan, b.String(), err
		}
		e := &j.Entries[i]
		if _, accessErr := s.ws.Resolve(e.Repo, string(e.Path)); accessErr != nil {
			b.WriteString("conflict (workspace path unavailable)\n")
			continue
		}
		name := strconv.Quote(string(e.Path))
		fmt.Fprintf(&b, "%s %s: ", strconv.Quote(aliases[e.Repo]), name)
		if e.Done {
			b.WriteString("restored\n")
			continue
		}
		if _, _, targetErr := s.target(e); targetErr != nil {
			fmt.Fprintf(&b, "conflict (%s)\n", strconv.Quote(targetErr.Error()))
			continue
		}
		actual, data, readErr := s.observe(e.Repo, string(e.Target))
		if readErr != nil {
			fmt.Fprintf(&b, "unavailable (%s)\n", strconv.Quote(readErr.Error()))
			continue
		}
		key := pathKey{e.Repo, string(e.Target)}
		if key == book.conflict {
			b.WriteString("conflict (changed during restore)\n")
			continue
		}
		newer := later[key]
		logical := actual
		if len(newer) > 0 {
			steps, cursor, historyErr := pendingSteps(newer, actual, book.save)
			if historyErr != nil {
				return plan, b.String(), historyErr
			}
			if steps == nil || len(steps) > 0 {
				b.WriteString("conflict (changed after edit)\n")
				continue
			}
			logical = cursor
		}
		if e.restored(logical) {
			e.finish()
			if err := book.save(turn); err != nil {
				return plan, b.String(), err
			}
			b.WriteString("restored\n")
			continue
		}
		if e.Original.ID != "" && sha256.Sum256(e.Data) != e.Original.Hash {
			b.WriteString("unavailable (damaged checkpoint)\n")
			continue
		}
		if !e.matches(logical) {
			b.WriteString("conflict (changed after edit)\n")
			continue
		}
		if logical == e.Original {
			b.WriteString("unchanged\n")
			continue
		}
		if confirmed == nil {
			plan.eligible[i] = actual
			if e.Original.ID == "" {
				b.WriteString("remove created file")
			} else {
				fmt.Fprintf(&b, "restore mode %04o", e.Original.Mode)
			}
			fmt.Fprintf(&b, " (%d -> %d bytes)\n", len(data), len(e.Data))
			b.WriteString(preview(name, data, e.Data))
			continue
		}
		if allowed, ok := confirmed.eligible[i]; !ok || allowed != actual {
			b.WriteString("skipped (preview again)\n")
			continue
		}
		participants := append([]step{{turn: turn, index: i, file: e}}, newer...)
		published, applyErr := book.apply(ctx, participants, actual)
		if applyErr != nil {
			if errors.Is(applyErr, errConflict) && book.inv.active == nil {
				b.WriteString("conflict (changed after preview)\n")
				continue
			}
			if published {
				b.WriteString("restored; checkpoint finalization pending\n")
			} else {
				b.WriteString("pending\n")
			}
			return plan, b.String(), applyErr
		}
		b.WriteString("restored\n")
	}
	return plan, strings.TrimSuffix(b.String(), "\n"), nil
}

func preview(name string, from, to []byte) string {
	for _, b := range [][]byte{from, to} {
		if len(b) > 8192 || bytes.Count(b, []byte{'\n'}) > 200 || !utf8.Valid(b) || bytes.IndexFunc(b, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) >= 0 {
			return "  Binary or large file (size summary above).\n"
		}
	}
	return strings.ReplaceAll(diff.Unified(name, string(from), string(to)), "\r", "\\r")
}
