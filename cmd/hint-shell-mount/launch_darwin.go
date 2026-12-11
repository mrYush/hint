//go:build hint_mount

package main

// macOS launches the supervisor directly from its private Python installation.
func launch([]string) int { return 2 }
