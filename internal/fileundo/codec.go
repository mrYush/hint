package fileundo

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Version 1 hashes were numeric JSON arrays; encoding/json also accepts those
// arrays when reading a byte slice. Version 2 writes the shorter base64 form.
type digest [sha256.Size]byte

func (h digest) MarshalJSON() ([]byte, error) { return json.Marshal(h[:]) }

func (h *digest) UnmarshalJSON(data []byte) error {
	var raw []byte
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if len(raw) != len(h) {
		return errors.New("invalid undo fingerprint length")
	}
	copy(h[:], raw)
	return nil
}

// fingerprint identifies the complete native stamp even when equal content
// is published by a different file. The variable-length ID is the last field.
func (s stamp) fingerprint() [sha256.Size]byte {
	b := make([]byte, 0, len(s.Hash)+12+len(s.ID))
	b = append(b, s.Hash[:]...)
	b = binary.LittleEndian.AppendUint32(b, uint32(s.Mode))
	b = binary.LittleEndian.AppendUint64(b, uint64(s.Modified))
	b = append(b, s.ID...)
	return sha256.Sum256(b)
}

func (e *entry) restored(st stamp) bool {
	if e.Restoring != nil {
		return *e.Restoring == st
	}
	if !e.Done || len(e.Receipt) != sha256.Size {
		return false
	}
	h := st.fingerprint()
	return bytes.Equal(e.Receipt, h[:])
}

// finish replaces Expected with a smaller, fixed-size receipt and releases the
// preimage. Intermediate entries in a range have no published version to link.
func (e *entry) finish() {
	e.Done = true
	e.Data = nil
	e.Expected = stamp{}
	e.Previous = nil
	e.Receipt = nil
	if e.Restoring != nil {
		h := e.Restoring.fingerprint()
		e.Receipt = h[:]
		e.Restoring = nil
	}
}

// compactLegacy recovers space consumed by version 1 restore receipts before
// admitting a new transaction. Limit pressure is the only reason to rewrite an
// otherwise untouched checkpoint; keep its expiry date when replacing it.
func (s *Store) compactLegacy(inv *inventory) error {
	for _, turn := range inv.turns {
		j, old, err := s.load(turn)
		if err != nil {
			return err
		}
		if j.Version != 1 {
			continue
		}
		path := s.path(turn)
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		j.Version = 2
		b, err := json.Marshal(j)
		if err != nil {
			return err
		}
		if int64(len(b)) >= old {
			continue
		}
		if err := s.persist(path, b, info.ModTime()); err != nil {
			return fmt.Errorf("compact undo checkpoint: %w", err)
		}
		inv.size += int64(len(b)) - old
		if inv.size <= maxJournal-maxRestorePointerBytes {
			return nil
		}
	}
	return errors.New("session undo budget cannot accommodate a restore intent")
}
