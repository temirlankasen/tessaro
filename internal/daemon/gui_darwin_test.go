package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

func TestGUIRuntimeDoesNotDependOnTMPDIR(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	raw, err := shortRecoveryRuntime()
	requireNoError(t, err)
	t.Cleanup(func() { requireNoError(t, os.RemoveAll(raw)) })
	home, err := filepath.EvalSymlinks(raw)
	requireNoError(t, err)
	t.Setenv("HOME", home)
	for _, k := range []string{"TMPDIR", "XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, "")
	}
	dir, err := DefaultRuntimeDir()
	requireNoError(t, err)
	if !strings.HasPrefix(dir, home+"/") || len(filepath.Join(dir, localipc.SocketName)) >= 104 {
		t.Fatal("unsafe GUI runtime")
	}
	t.Setenv("TMPDIR", filepath.Join(home, "other"))
	got, err := configuredRuntimeForTest()
	if err != nil || got != dir {
		t.Fatal("daemon and GUI disagree", err)
	}
	server, err := localipc.Listen(dir)
	requireNoError(t, err)
	requireNoError(t, server.Close())
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("unsafe permissions", err)
	}
}

func TestGUIRuntimeFitsLongHome(t *testing.T) {
	t.Setenv("TMPDIR", "")
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", filepath.Join("/private/tmp", strings.Repeat("longhome", 22)))
	dir, err := configuredRuntimeForTest()
	if err != nil || !filepath.IsAbs(dir) || len(filepath.Join(dir, localipc.SocketName)) >= 104 || strings.HasPrefix(dir, "/private/tmp/") {
		t.Fatal("socket path too long or shared", err)
	}
}
