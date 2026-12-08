package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/mrYush/hint/internal/config"
	"github.com/mrYush/hint/internal/fileundo"
	"github.com/mrYush/hint/internal/rpc"
)

// Undo handles user-initiated previews and their one-time confirmations between turns.
func (s *rpcSession) Undo(ctx context.Context, req rpc.UndoRequest) (rpc.UndoResult, error) {
	if s.undo == nil {
		return rpc.UndoResult{}, fmt.Errorf("%w: file undo requires a recorded session", rpc.ErrInvalid)
	}
	release, err := s.workspace.BeginTurn()
	if err != nil {
		return rpc.UndoResult{}, rpc.ErrBusy
	}
	defer release()
	confirmed := req.Confirm != ""
	if confirmed && (s.undoToken == "" || req.Confirm != s.undoToken) {
		return rpc.UndoResult{}, fmt.Errorf("%w: preview the turn again before confirming", rpc.ErrInvalid)
	}
	s.undoToken = ""
	var result rpc.UndoResult
	if req.BeforeTurn > 0 || (confirmed && s.rangePlan.From > 0) {
		if !confirmed {
			if p, ok := s.Parent(); req.BeforeTurn > s.RecordedTurn() || (ok && req.BeforeTurn <= p.Turn) {
				return result, fmt.Errorf("%w: select a recorded message from this session", rpc.ErrInvalid)
			}
		}
		var prior *fileundo.RangePlan
		if confirmed {
			prior = &s.rangePlan
		}
		var files []fileundo.Choice
		s.rangePlan, files, result.Text, err = s.undo.Range(ctx, req.BeforeTurn, prior, req.Files)
		secrets := s.eng.secrets()
		for _, f := range files {
			result.Files = append(result.Files, rpc.UndoFile{ID: f.ID, Label: config.Redact(f.Label, secrets), Detail: config.Redact(f.Detail, secrets)})
		}
		if err == nil && len(files) > 0 {
			s.undoToken = rand.Text()
			result.Confirmation = s.undoToken
		}
	} else if len(req.Files) > 0 {
		return result, fmt.Errorf("%w: file selection requires a message restore preview", rpc.ErrInvalid)
	} else if confirmed {
		_, result.Text, err = s.undo.Review(ctx, 0, &s.undoPlan)
	} else {
		s.rangePlan = fileundo.RangePlan{}
		s.undoPlan, result.Text, err = s.undo.Review(ctx, req.Turn, nil)
		if err == nil && s.undoPlan.HasChanges() {
			s.undoToken = rand.Text()
			result.Confirmation = s.undoToken
		}
	}
	secrets := s.eng.secrets()
	if err != nil {
		if !confirmed || result.Text == "" {
			if msg := config.Redact(err.Error(), secrets); msg != err.Error() {
				return rpc.UndoResult{}, fmt.Errorf("file undo: %s", msg)
			}
			return rpc.UndoResult{}, fmt.Errorf("file undo: %w", err)
		}
		result.Incomplete = true
		result.Text = strings.TrimSpace(result.Text) + "\nRestore interrupted: " + err.Error() + ". Preview the same turn or message again."
	}
	result.Text = config.Redact(result.Text, secrets)
	return result, nil
}
