package rpc

import (
	"context"
	"testing"
	"time"
)

func TestOneHostGrantBoundsLifetime(t *testing.T) {
	g := &shellGrant{root: "primary", command: "make test", expires: time.Now().Add(time.Minute), verify: func() error { return nil }}
	ctx := context.WithValue(t.Context(), shellKey{}, turnShell{owner: "owner", once: g})
	for _, timeout := range []int{-1, 61, 600} {
		if got, _ := HostScope(ctx, g.root, g.command, timeout, true); got != "" {
			t.Fatalf("host grant accepted timeout %d", timeout)
		}
	}
	if got, once := HostScope(ctx, g.root, g.command, 60, true); got != "owner" || !once {
		t.Fatal("valid grant refused")
	}
	if got, _ := HostScope(ctx, g.root, g.command, 0, true); got != "" {
		t.Fatal("grant reused")
	}
}
