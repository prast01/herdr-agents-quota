#!/bin/bash
# Antigravity CLI statusLine entry: pass the stdin session payload to usagebar.
# When running inside an isolated HOME (e.g. nlauncher), derive the Herdr
# plugin config dir from HERDR_SOCKET_PATH so quota policy stays aligned with
# the Herdr server while snapshots still write to this profile's own HOME.
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [[ -z "${HERDR_PLUGIN_CONFIG_DIR:-}" && -n "${HERDR_SOCKET_PATH:-}" ]]; then
  _herdr_dir="$(dirname "$HERDR_SOCKET_PATH")"
  if [[ -d "$_herdr_dir/plugins/config/usagebar" ]]; then
    export HERDR_PLUGIN_CONFIG_DIR="$_herdr_dir/plugins/config/usagebar"
  fi
fi
exec "$SCRIPT_DIR/run-usagebar.sh" antigravity-statusline "$@"
