package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/temirlankasen/tessaro/internal/daemon"
	"github.com/temirlankasen/tessaro/internal/localipc"
)

func TestStoppedProfileCannotReadAcknowledgeOrStopNeighbor(t *testing.T) {
	for _, mode := range []string{"short", "long", "shared", "foreign-pointer"} {
		t.Run(mode, func(t *testing.T) {
			if runtime.GOOS != "darwin" && mode != "shared" {
				t.Skip("platform defaults")
			}
			raw, err := shortReviewHookRuntime()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if cleanupErr := os.RemoveAll(raw); cleanupErr != nil {
					t.Error(cleanupErr)
				}
			})
			base, err := filepath.EvalSymlinks(raw)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{"TMPDIR", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "CODEX_THREAD_ID", "CLAUDE_CODE_MESSAGING_SOCKET", "CLAUDE_CODE_MESSAGING_TOKEN"} {
				t.Setenv(k, "")
			}
			t.Setenv("HOME", base)
			if mode == "shared" {
				t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "run"))
			}
			state := func(label string) string {
				if mode == "long" {
					label += strings.Repeat("x", 120)
				}
				return filepath.Join(base, label)
			}
			choose := func(label string) {
				t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "cfg-"+label))
			}
			for _, label := range []string{"A", "B"} {
				choose(label)
				config, e := daemon.DefaultConfigPath()
				if e != nil {
					t.Fatal(e)
				}
				if _, e = daemon.Initialize(t.Context(), daemon.InitOptions{StateDir: state(label), ConfigPath: config, SessionLabel: daemon.DesktopSession, Desktop: true, FilePermissions: true}); e != nil {
					t.Fatal(e)
				}
			}
			choose("A")
			dir, err := daemon.DefaultRuntimeDir()
			if err != nil {
				t.Fatal(err)
			}
			srv, err := localipc.Listen(dir)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan error, 1)
			var reads, acks, stops atomic.Int32
			go func() {
				done <- srv.Serve(ctx, func(_ context.Context, r localipc.Request) (any, error) {
					if r.ProfileID != daemon.ProfileID(state("A"), daemon.MailboxProfile) {
						return nil, localipc.NewError("conflict", "rejected")
					}
					switch r.Method {
					case "inbox":
						reads.Add(1)
						return daemon.InboxPage{Messages: []daemon.InboxMessage{{MessageID: strings.Repeat("a", 32), BodyUTF8: "PROFILE_A_MARKER", Routing: "inbox_no_wake", State: "pending", Stage: "receiver_stored"}}}, nil
					case "inbox.delivered":
						acks.Add(1)
					case "stop":
						stops.Add(1)
					}
					return map[string]bool{"ok": true}, nil
				})
			}()
			t.Cleanup(func() {
				cancel()
				if e := <-done; e != nil {
					t.Error(e)
				}
				if e := srv.Close(); e != nil {
					t.Error(e)
				}
			})
			choose("B")
			if mode == "foreign-pointer" {
				if err = os.WriteFile(filepath.Join(state("B"), "runtime.path"), []byte(dir+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			bDir, err := daemon.DefaultRuntimeDir()
			if err != nil {
				t.Fatal(err)
			}
			if mode != "foreign-pointer" && bDir == dir {
				t.Error("two profiles share the same default socket")
			}
			var out, diag bytes.Buffer
			for _, args := range [][]string{{"inbox", "--session", daemon.DesktopSession}, {"daemon", "stop"}} {
				out.Reset()
				if runInput(args, strings.NewReader(""), &out, &diag) == 0 || strings.Contains(out.String(), "PROFILE_A_MARKER") {
					t.Error("B reached A", args[0])
				}
				want := "runtime_unavailable"
				if mode == "foreign-pointer" {
					want = "conflict"
				}
				if !strings.Contains(out.String(), want) {
					t.Errorf("%s: expected %s, got %s", args[0], want, out.String())
				}
			}
			if reads.Load() != 0 || acks.Load() != 0 || stops.Load() != 0 {
				t.Fatalf("B caused reads=%d ACKs=%d stops=%d", reads.Load(), acks.Load(), stops.Load())
			}
			choose("A")
			out.Reset()
			if runInput([]string{"inbox", "--session", daemon.DesktopSession}, strings.NewReader(""), &out, &diag) != 0 || !strings.Contains(out.String(), "PROFILE_A_MARKER") || reads.Load() != 1 || acks.Load() != 1 {
				t.Fatal("A must still read and acknowledge its own mail")
			}
		})
	}
}

func TestOrcaMCPPinsProfileEvenWhenSocketAndBotMatch(t *testing.T) {
	ptr := mcpRuntimeState(t)
	state := filepath.Dir(ptr)
	cfg, err := daemon.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = daemon.WriteConfig(cfg, state, daemon.MailboxProfile, ""); err != nil {
		t.Fatal(err)
	}
	runtimeDir, calls := mcpRuntimeDaemon(t)
	mcpRuntimePointer(t, ptr, runtimeDir)
	c := &mcpRuntimeCaller{}
	_, closeLease, err := c.OpenCapability(t.Context(), "orca-same")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cleanupErr := closeLease(); cleanupErr != nil {
			t.Error(cleanupErr)
		}
	}()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cfg, err = daemon.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(state), "other")
	if err = os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err = daemon.WriteConfig(cfg, other, daemon.MailboxProfile, ""); err != nil {
		t.Fatal(err)
	}
	mcpRuntimePointer(t, filepath.Join(other, "runtime.path"), runtimeDir)
	if _, err = c.Call(t.Context(), localipc.Request{Method: "peers", Session: "orca-same"}); err == nil {
		t.Fatal("old capability followed profile switch")
	}
	rows := calls()
	if len(rows) != 1 || rows[0].ProfileID != daemon.ProfileID(state, daemon.MailboxProfile) {
		t.Fatal("missing profile on hello")
	}
}

func TestDesktopChildGetsParentProfile(t *testing.T) {
	f := newConnectFake(t).withProfile()
	f.up = false
	c := f.connector()
	if err := c.startSelectedDaemon(t.Context(), true, daemon.ProfileID(f.config.StateDir, f.config.Relay)); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.spawnArgv, daemon.ProfileID(f.config.StateDir, f.config.Relay)) {
		t.Fatal("profile not carried to subprocess")
	}
}

func TestChildRejectsSwitchedDesktopBeforeListen(t *testing.T) {
	raw, err := shortReviewHookRuntime()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cleanupErr := os.RemoveAll(raw); cleanupErr != nil {
			t.Error(cleanupErr)
		}
	})
	base, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(base, "runtime"))
	path, err := daemon.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = daemon.Initialize(t.Context(), daemon.InitOptions{Desktop: true, StateDir: filepath.Join(base, "B"), ConfigPath: path, FilePermissions: true, SessionLabel: daemon.DesktopSession}); err != nil {
		t.Fatal(err)
	}
	expected := daemon.ProfileID(filepath.Join(base, "A"), daemon.MailboxProfile)
	cmd, err := parseCommand([]string{"daemon", "start", "--desktop", "--expect-profile", expected})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, diag bytes.Buffer
	if runDaemon(ctx, cmd, &out, &diag) == 0 || !strings.Contains(out.String(), "conflict") {
		t.Fatal("switched profile not refused", out.String())
	}
	if _, err = os.Lstat(filepath.Join(base, "runtime")); !os.IsNotExist(err) {
		t.Fatal("opened runtime for wrong child profile")
	}
}
