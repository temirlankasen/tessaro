package daemon

import (
	"context"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

func configuredRuntimeForTest() (string, error) {
	state, err := ConfiguredStateDir()
	if err != nil {
		return "", err
	}
	return runtimeForState(state)
}

// Direct fixture calls already select a daemon by address. Supply its profile
// just as a real client does, preserving explicitly mismatched IDs for tests.
// Socket fixtures and the profile guard tests exercise Dispatch directly.
func (d *Daemon) dispatchTest(ctx context.Context, r localipc.Request) (any, error) {
	if r.ProfileID == "" {
		r.ProfileID = d.profileID
	}
	return d.Dispatch(ctx, r)
}
