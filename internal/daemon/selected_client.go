package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

// SelectedClient derives the socket and expected profile from the same
// snapshot, including when two configurations share a runtime directory.
func SelectedClient() (localipc.Client, error) {
	path, err := DefaultConfigPath()
	if err != nil {
		return localipc.Client{}, err
	}
	cfg, err := ReadConfig(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg.StateDir, err = DefaultStateDir()
		cfg.Relay = MailboxProfile
	}
	if err != nil {
		return localipc.Client{}, err
	}
	dir, err := clientRuntimeDir(cfg.StateDir)
	if err != nil {
		return localipc.Client{}, err
	}
	return localipc.Client{RuntimeDir: dir, ProfileID: ProfileID(cfg.StateDir, cfg.Relay)}, nil
}

// DefaultRuntimeDir is discovery only. IPC callers use SelectedClient.
func DefaultRuntimeDir() (string, error) {
	client, err := SelectedClient()
	return client.RuntimeDir, err
}

func clientRuntimeDir(state string) (string, error) {
	if os.Getenv("XDG_RUNTIME_DIR") == "" {
		if dir, found, err := pointedRuntimeDir(state); err != nil || found {
			return dir, err
		}
	}
	return runtimeForState(state)
}

// A daemon never follows a stale pointer. A compact directory suffix
// separates states even for two clients sharing an explicit runtime base.
func runtimeForState(state string) (string, error) {
	if !filepath.IsAbs(state) || filepath.Clean(state) != state {
		return "", unsafeRuntimePointer()
	}
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		suffix := strconv.Itoa(os.Geteuid()) + "-" + ProfileID(state, "")[:16]
		return canonicalDefault(filepath.Join(base, "tessaro", suffix))
	}
	if runtime.GOOS == "darwin" {
		return macRuntimeDir(state)
	}
	return "", localipc.NewError("runtime_unavailable", "offline")
}
