#!/bin/sh
# A missing helper must preserve the owner's ordinary prompt.
run() {
  if [ ! -L "$1" ] && [ ! -L "$1/tessaro" ] && [ -f "$1/tessaro" ] && [ -x "$1/tessaro" ]; then
    exec "$1/tessaro" codex-hook
  fi
}
case "$PLUGIN_ROOT" in
  /*)
    run "$PLUGIN_ROOT/bin"
    # A plugin added from the repository bundles no executable. It may use only
    # the release helper the signed installer verified, never one from PATH.
    if [ ! -e "$PLUGIN_ROOT/bin" ] && [ ! -L "$PLUGIN_ROOT/bin" ]; then
      case "$HOME" in
        /*) run "$HOME/.local/share/tessaro/0.3.0-preview" ;;
      esac
    fi
    ;;
esac
printf '{}\n'
