package fileundo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Choice identifies one file in a message restore preview.
type Choice struct {
	ID     int
	Label  string
	Detail string
}

// RangePlan binds each selectable path to the version shown to the user.
type RangePlan struct {
	From  int
	files map[int]rangeVersion
}

type pathKey struct{ repo, path string }
type rangeVersion struct {
	pathKey
	current stamp
}
type step struct {
	turn  int
	index int
	file  *entry
}
type rangeJournal struct {
	j    journal
	size int64
}

// Range previews retained tool edits from the selected turn inclusive.
// Confirmation revalidates complete file histories before undoing the selected paths.
func (s *Store) Range(ctx context.Context, from int, confirmed *RangePlan, ids []int) (plan RangePlan, choices []Choice, report string, err error) {
	lock, err := s.sessions.LockFileEdits()
	if err != nil {
		return plan, nil, "", err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	selected := make(map[pathKey]stamp)
	if confirmed != nil {
		from = confirmed.From
		if len(ids) == 0 {
			return plan, nil, "", errors.New("select at least one file")
		}
		for _, id := range ids {
			v, ok := confirmed.files[id]
			if _, dup := selected[v.pathKey]; !ok || dup {
				return plan, nil, "", errors.New("invalid file selection for this preview")
			}
			selected[v.pathKey] = v.current
		}
	}
	book, err := s.reviewBook()
	if err != nil {
		return plan, nil, "", err
	}
	if from < 1 || from <= book.inv.expired {
		return plan, nil, "", errors.New("checkpoint history for this range is unavailable or expired")
	}
	histories, order, err := book.history(ctx, from, nil)
	if err != nil {
		return plan, nil, "", err
	}
	plan = RangePlan{From: from, files: make(map[int]rangeVersion)}
	var b strings.Builder
	previewBytes := 0
	fmt.Fprintf(&b, "Restore retained Hint edits from turn %d through the latest turn.\n", from)
	if len(order) == 0 {
		b.WriteString("No retained file edits in this range.\n")
	}
	for _, key := range order {
		if err := ctx.Err(); err != nil {
			return plan, nil, b.String(), err
		}
		expected, picked := selected[key]
		if confirmed != nil && !picked {
			continue
		}
		chain := histories[key]
		first := chain[0].file
		_, root, authErr := s.ws.ToolRoot(key.repo)
		if authErr != nil {
			b.WriteString("Conflict: workspace unavailable.\n")
			continue
		}
		valid := true
		for i, item := range chain {
			if i > 0 && bytes.Equal(item.file.Path, chain[i-1].file.Path) {
				continue
			}
			if _, err := s.ws.Resolve(item.file.Repo, string(item.file.Path)); err != nil {
				valid = false
				break
			}
			if _, _, err := s.target(item.file); err != nil {
				valid = false
				break
			}
		}
		if !valid {
			b.WriteString("Conflict: workspace path unavailable or redirected.\n")
			continue
		}
		label := strconv.Quote(root.Alias + "/" + string(first.Path))
		actual, data, err := s.observe(key.repo, key.path)
		if err != nil {
			fmt.Fprintf(&b, "%s: unavailable\n", label)
			continue
		}
		steps, _, err := pendingSteps(chain, actual, book.save)
		if err != nil {
			return plan, nil, b.String(), err
		}
		if book.conflict == key || steps == nil || (confirmed != nil && actual != expected) {
			fmt.Fprintf(&b, "%s: conflict; file preserved\n", label)
			continue
		}
		if len(steps) == 0 {
			fmt.Fprintf(&b, "%s: already restored or unchanged\n", label)
			continue
		}
		oldest := steps[0].file
		if confirmed == nil {
			id := len(choices) + 1
			detail := fmt.Sprintf("Restore mode %04o (%d -> %d bytes)\n", oldest.Original.Mode, len(data), len(oldest.Data))
			if oldest.Original.ID == "" {
				detail = fmt.Sprintf("Remove created file (%d bytes)\n", len(data))
			}
			detail += preview(label, data, oldest.Data)
			previewBytes += len(label) + len(detail)
			if previewBytes > 2<<20 {
				return plan, nil, "", errors.New("restore preview exceeds 2 MiB; select a more recent message")
			}
			choices = append(choices, Choice{ID: id, Label: label, Detail: detail})
			plan.files[id] = rangeVersion{key, actual}
			continue
		}
		published, applyErr := book.apply(ctx, steps, actual)
		if applyErr != nil {
			if errors.Is(applyErr, errConflict) && book.inv.active == nil {
				fmt.Fprintf(&b, "%s: conflict; file preserved\n", label)
				continue
			}
			if published {
				fmt.Fprintf(&b, "%s: restored; checkpoint finalization pending\n", label)
			} else {
				fmt.Fprintf(&b, "%s: pending\n", label)
			}
			return plan, nil, b.String(), applyErr
		}
		fmt.Fprintf(&b, "%s: restored\n", label)
	}
	return plan, choices, strings.TrimSpace(b.String()), nil
}

// pendingSteps walks backwards in memory before any workspace file is changed.
// It returns the suffix starting at the oldest effective edit, including later unpublished
// writes that become obsolete when that edit is restored. A nil suffix is a conflict.
func pendingSteps(chain []step, actual stamp, save func(int) error) ([]step, stamp, error) {
	first := len(chain)
	cursor := actual
	for i, item := range slices.Backward(chain) {
		e := item.file
		if e.restored(cursor) {
			if !e.Done {
				e.finish()
				if err := save(item.turn); err != nil {
					return nil, stamp{}, err
				}
			}
			cursor = e.Original
			continue
		}
		if e.Done {
			continue
		}
		if !e.matches(cursor) || (e.Original.ID != "" && sha256.Sum256(e.Data) != e.Original.Hash) {
			return nil, stamp{}, nil
		}
		if cursor != e.Original {
			first = i
		}
		cursor = e.Original
	}
	return chain[first:], cursor, nil
}
