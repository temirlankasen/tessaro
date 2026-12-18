package daemon

import "testing"

func TestDesktopStartCannotAcquireAnotherProfile(t *testing.T) {
	for _, desktop := range []bool{true, false} {
		dir := stateDir(t)
		o := InitOptions{StateDir: dir, Desktop: desktop, SessionLabel: "other", FilePermissions: true}
		if desktop {
			o.SessionLabel = DesktopSession
		}
		_, err := Initialize(t.Context(), o)
		requireNoError(t, err)
		d, err := Open(t.Context(), Options{StateDir: dir, DesktopOnly: true, MailOnly: true})
		if d != nil {
			requireNoError(t, d.Close())
		}
		if (err == nil) != desktop {
			t.Fatal("desktop opening wrong profile", desktop, err)
		}
	}
}
