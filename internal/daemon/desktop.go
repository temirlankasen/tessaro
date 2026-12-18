package daemon

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

// DesktopSession selects a manual mailbox, never a specific chat or process.
const DesktopSession = "claude-desktop"

// Only the owner enables this optional helper. Neither peer text, sender
// metadata nor URLs are available to the notification process.
func desktopNotification(ctx context.Context) error {
	if runtime.GOOS != "darwin" {
		return localipc.NewError("unsupported", "unsupported")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "terminal-notifier", "-title", "Tessaro", "-message", "New mail. Open your inbox to read it.")
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "USER=" + os.Getenv("USER")}
	cmd.WaitDelay = time.Second
	return cmd.Run()
}
