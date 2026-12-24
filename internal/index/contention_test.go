package index

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenContentionIsBoundedAndRecovers(t *testing.T) {
	t.Parallel()
	s, path := openTestStore(t, Options{})
	conn, err := s.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	locked := true
	defer func() {
		if locked {
			if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
				t.Error(err)
			}
		}
	}()
	start := time.Now()
	other, err := Open(path, Options{OperationTimeout: 30 * time.Millisecond})
	elapsed := time.Since(start)
	if other != nil {
		_ = other.Close()
		t.Fatal("opened locked catalog")
	}
	if !errors.Is(err, ErrBusy) || !errors.Is(err, context.DeadlineExceeded) || elapsed > 400*time.Millisecond {
		t.Fatalf("open took %v: %v", elapsed, err)
	}
	if _, err := conn.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	locked = false
	other, err = Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := other.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	locked = true
	if err := other.Enqueue(t.Context(), "r_test", []byte("work.go")); !errors.Is(err, ErrBusy) {
		t.Fatalf("write under lock: %v", err)
	}
	if _, err := conn.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	locked = false
	if err := other.Enqueue(t.Context(), "r_test", []byte("work.go")); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCancellationAndPermanentFailure(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := filepath.Join(t.TempDir(), "cancel", "index.db")
	if _, err := OpenContext(ctx, path, Options{}); !errors.Is(err, context.Canceled) || errors.Is(err, ErrBusy) {
		t.Fatalf("cancellation: %v", err)
	}
	// A deadline before the first attempt has no observed lock to retry.
	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()
	if _, err := OpenContext(expired, path, Options{}); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrBusy) {
		t.Fatalf("deadline before open: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("canceled open touched disk: %v", err)
	}
	broken := filepath.Join(t.TempDir(), "broken.db")
	if err := os.WriteFile(broken, []byte(strings.Repeat("not sqlite", 512)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(broken, Options{}); !errors.Is(err, ErrInitialization) || errors.Is(err, ErrBusy) {
		t.Fatalf("bad database: %v", err)
	}
}

func TestSharedCatalogRejectsConflictingAllowances(t *testing.T) {
	t.Parallel()
	s, path := openTestStore(t, Options{MaxBytes: 1 << 20, MaxPins: 4})
	for _, opts := range []Options{{MaxBytes: 2 << 20, MaxPins: 4}, {MaxBytes: 512 << 10, MaxPins: 4}, {MaxBytes: 1 << 20, MaxPins: 5}} {
		other, err := Open(path, opts)
		if other != nil {
			_ = other.Close()
			t.Fatal("conflicting owner admitted")
		}
		if !errors.Is(err, ErrConfigConflict) {
			t.Fatalf("allowances: %v", err)
		}
	}
	file, syms := testSource("keep.go", "Keep")
	putTestSource(t, s, file, syms)
	if got, err := s.Status(t.Context(), file.RootID); err != nil || got.Indexed != 1 {
		t.Fatalf("original owner disrupted: %+v %v", got, err)
	}
}

func TestCatalogProcessPeer(t *testing.T) {
	// This entry point runs in a dedicated child process.
	path := os.Getenv("HINT_INDEX_TEST_PATH")
	if path == "" {
		t.Skip("subprocess helper")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	gate := os.Getenv("HINT_INDEX_TEST_GATE")
	for {
		if _, err := os.Stat(gate); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	// A peer may exhaust one bounded open attempt while the other initializes
	// or writes. Retry transient contention within the overall peer deadline.
	var s *Store
	err := retryPeerBusy(ctx, func() error {
		var err error
		s, err = OpenContext(ctx, path, Options{})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	for i := range 20 {
		file, symbols := testSource(fmt.Sprintf("%s-%02d.go", os.Getenv("HINT_INDEX_TEST_PEER"), i), "Keep")
		if err := retryPeerBusy(ctx, func() error {
			_, err := s.PutSource(ctx, file, symbols)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPeerOpenRetriesAfterAttemptDeadline exercises a real SQLite lock rather
// than relying on process scheduling to exhaust the first open attempt.
func TestPeerOpenRetriesAfterAttemptDeadline(t *testing.T) {
	// The SQLite peer uses a short real attempt deadline.
	owner, path := openTestStore(t, Options{})
	conn, err := owner.db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	locked := false
	t.Cleanup(func() {
		if locked {
			if _, err := conn.ExecContext(context.Background(), "ROLLBACK"); err != nil {
				t.Error(err)
			}
		}
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	if _, err := conn.ExecContext(t.Context(), "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	locked = true

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	calls := 0
	err = retryPeerBusy(ctx, func() error {
		calls++
		// Only the locked attempt needs a short deadline. Let the unlocked
		// retry use the normal open budget within the same parent deadline.
		var options Options
		if calls == 1 {
			options.OperationTimeout = 50 * time.Millisecond
		}
		peer, err := OpenContext(ctx, path, options)
		if peer != nil {
			t.Cleanup(func() {
				if err := peer.Close(); err != nil {
					t.Error(err)
				}
			})
		}
		if calls == 1 {
			if !errors.Is(err, ErrBusy) || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("locked open = %v; want busy and attempt deadline", err)
			}
			if _, unlockErr := conn.ExecContext(ctx, "ROLLBACK"); unlockErr != nil {
				t.Fatal(unlockErr)
			}
			locked = false
		}
		return err
	})
	if err != nil || calls != 2 {
		t.Fatalf("open after lock release = %v, calls = %d; want success after two attempts", err, calls)
	}
}

func retryPeerBusy(ctx context.Context, operation func() error) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := operation()
		if !errors.Is(err, ErrBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(2 * time.Millisecond):
		}
	}
}

func TestPeerBusyRetry(t *testing.T) {
	// The SQLite peer uses short real attempt deadlines.
	for _, tt := range []struct {
		name string
		err  error
	}{
		{"busy", ErrBusy},
		{"attempt deadline", errors.Join(ErrBusy, context.DeadlineExceeded)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			err := retryPeerBusy(t.Context(), func() error {
				calls++
				if calls == 1 {
					return tt.err
				}
				return nil
			})
			if err != nil || calls != 2 {
				t.Fatalf("retry = %v, calls = %d; want success after two attempts", err, calls)
			}
		})
	}
	for _, want := range []error{ErrInitialization, ErrConfigConflict, context.DeadlineExceeded} {
		calls := 0
		err := retryPeerBusy(t.Context(), func() error { calls++; return want })
		if !errors.Is(err, want) || calls != 1 {
			t.Fatalf("permanent error = %v, calls = %d; want %v without retry", err, calls, want)
		}
	}
	t.Run("peer deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		err := retryPeerBusy(ctx, func() error { return ErrBusy })
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("unbounded contention = %v", err)
		}
	})
}

func TestIndependentProcessesInitializeMigrateAndWrite(t *testing.T) {
	t.Parallel()
	for _, migrate := range []bool{false, true} {
		t.Run(fmt.Sprint(migrate), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "catalog.db")
			if migrate {
				s, err := Open(path, Options{})
				if err != nil {
					t.Fatal(err)
				}
				_, err = s.db.ExecContext(t.Context(), "DROP TABLE catalog_limits; DROP INDEX frontier_ready; ALTER TABLE frontier DROP COLUMN not_before; PRAGMA user_version=2;")
				if closeErr := s.Close(); err != nil || closeErr != nil {
					t.Fatalf("fixture: %v %v", err, closeErr)
				}
			}
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
			defer cancel()
			gate := filepath.Join(t.TempDir(), "start")
			var commands []*exec.Cmd
			var outputs []*bytes.Buffer
			for i := range 2 {
				command := exec.CommandContext(ctx, executable, "-test.run=^TestCatalogProcessPeer$", "-test.v")
				command.Env = append(os.Environ(), "HINT_INDEX_TEST_PATH="+path, "HINT_INDEX_TEST_GATE="+gate, fmt.Sprintf("HINT_INDEX_TEST_PEER=%d", i))
				output := new(bytes.Buffer)
				command.Stdout, command.Stderr = output, output
				if err := command.Start(); err != nil {
					t.Fatal(err)
				}
				commands = append(commands, command)
				outputs = append(outputs, output)
			}
			if err := os.WriteFile(gate, nil, 0600); err != nil {
				t.Fatal(err)
			}
			for i, command := range commands {
				if err := command.Wait(); err != nil {
					t.Errorf("peer %d: %v\n%s", i, err, outputs[i])
				}
			}
			if t.Failed() {
				return
			}
			s, err := Open(path, Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			}()
			status, err := s.Status(t.Context(), "r_test")
			if err != nil || status.Indexed != 40 || status.Generation != 40 {
				t.Fatalf("lost concurrent writes: %+v %v", status, err)
			}
		})
	}
}
