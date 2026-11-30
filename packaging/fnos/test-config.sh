#!/bin/sh
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/velin-fnos-config.XXXXXX")"
trap 'rm -rf -- "$TEST_ROOT"' EXIT HUP INT TERM

export TRIM_APPDEST="$TEST_ROOT/app"
export TRIM_PKGVAR="$TEST_ROOT/var"
mkdir -p "$TRIM_APPDEST" "$TRIM_PKGVAR"

# shellcheck source=cmd/common
. "$SCRIPT_DIR/cmd/common"

fail() {
  printf 'fnOS config test failed: %s\n' "$1" >&2
  exit 1
}

[ "$(normalized_embed_origins '')" = '*' ] || fail "empty origin did not default to *"
[ "$(normalized_embed_origins 'https://nas.example.com')" = 'https://nas.example.com' ] || fail "explicit origin changed"

wizard_admin_user=admin
wizard_admin_password=test-password-123
wizard_embed_origins=
VELIN_EMBED_ORIGINS=
write_config

load_config
[ "$VELIN_EMBED_ORIGINS" = '*' ] || fail "legacy empty config was not upgraded to *"

wizard_embed_origins='https://nas.example.com'
write_config
load_config
[ "$VELIN_EMBED_ORIGINS" = 'https://nas.example.com' ] || fail "explicit wizard origin was not preserved"

unset wizard_embed_origins
write_config
load_config
[ "$VELIN_EMBED_ORIGINS" = 'https://nas.example.com' ] || fail "upgrade changed an explicit saved origin"

printf 'fnOS config tests passed.\n'
