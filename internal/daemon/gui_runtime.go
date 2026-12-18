package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/temirlankasen/tessaro/internal/localipc"
)

// GUI hosts need the same socket as a login shell, even without TMPDIR.
// Leave the leaf unresolved: Listen and Client both check owner and 0700.
func macRuntimeDir(base string) (string, error) {
	dir := filepath.Join(base, "run")
	if len(filepath.Join(dir, localipc.SocketName)) < 104 {
		return dir, nil
	}
	// Very long home paths do not fit Darwin sockaddr_un. The OS provides
	// a private per-user directory independently of process environment.
	path, err := exec.Command("/usr/bin/getconf", "DARWIN_USER_TEMP_DIR").Output()
	parent := strings.TrimSpace(string(path))
	if err != nil || !filepath.IsAbs(parent) || filepath.Clean(parent) == "/tmp" || filepath.Clean(parent) == "/private/tmp" {
		return "", unsafeRuntimePointer()
	}
	sum := sha256.Sum256([]byte(base))
	dir, err = canonicalDefault(filepath.Join(parent, "tessaro-"+hex.EncodeToString(sum[:8])))
	if err != nil || len(filepath.Join(dir, localipc.SocketName)) >= 104 {
		return "", unsafeRuntimePointer()
	}
	return dir, nil
}
