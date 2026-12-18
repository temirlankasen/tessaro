package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSharedCodexStartAndVerify(t *testing.T) {
	for _, mode := range []string{"ready", "new", "refused", "no_socket", "unsafe"} {
		t.Run(mode, func(t *testing.T) {
			var starts, probes int
			invoke := func(_ context.Context, host string, args []string, out io.Writer) error {
				starts++
				if host != "codex" || strings.Join(args, " ") != "app-server daemon start" || out != io.Discard {
					t.Fatal("unexpected host command")
				}
				if mode == "refused" {
					return errors.New("private output")
				}
				return nil
			}
			probe := func(context.Context) (bool, error) {
				probes++
				if mode == "unsafe" {
					return false, errors.New("unsafe endpoint")
				}
				return mode == "ready" || mode == "new" && starts > 0, nil
			}
			err := ensureSharedCodex(t.Context(), invoke, probe)
			ok := mode == "ready" || mode == "new"
			if (err == nil) != ok || err != nil && strings.Contains(err.Error(), "private output") {
				t.Fatal(err)
			}
			want := 1
			if mode == "ready" || mode == "unsafe" {
				want = 0
			}
			if starts != want || probes < 1 || mode == "new" && probes != 2 {
				t.Fatal(starts, probes)
			}
		})
	}
}
