package remote

import (
	"os"
	"path/filepath"
	"testing"
)

// The scripts run for real in many tests, but nobody at this PC should be told that it
// restarts soon.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "hearthguard-test")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "notify-send"), []byte("#!/bin/sh\n"), 0o755)
	}
	if err != nil {
		panic(err)
	}
	os.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
