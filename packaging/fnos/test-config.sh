#!/bin/sh
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
TEST_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/jeex-terminal-fnos-config.XXXXXX")"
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
[ "$(normalized_cookie_secure '')" = 'false' ] || fail "empty cookie mode did not default to false"
[ "$(normalized_cookie_secure 'true')" = 'true' ] || fail "explicit true cookie mode changed"
[ "$(normalized_cookie_secure ' TRUE ')" = 'true' ] || fail "case-insensitive true cookie mode changed"
[ "$(normalized_cookie_secure 'false')" = 'false' ] || fail "explicit false cookie mode changed"
[ "$(normalized_cookie_secure 'invalid')" = 'false' ] || fail "invalid cookie mode did not default to false"

wizard_admin_user=admin
wizard_admin_password=test-password-123
wizard_embed_origins=
JEEX_EMBED_ORIGINS=
JEEX_COOKIE_SECURE=
write_config

load_config
[ "$JEEX_EMBED_ORIGINS" = '*' ] || fail "legacy empty config was not upgraded to *"
[ "$JEEX_COOKIE_SECURE" = 'false' ] || fail "legacy empty cookie mode was not upgraded to false"

wizard_embed_origins='https://nas.example.com'
write_config
load_config
[ "$JEEX_EMBED_ORIGINS" = 'https://nas.example.com' ] || fail "explicit wizard origin was not preserved"

unset wizard_embed_origins
write_config
load_config
[ "$JEEX_EMBED_ORIGINS" = 'https://nas.example.com' ] || fail "upgrade changed an explicit saved origin"
[ "$JEEX_COOKIE_SECURE" = 'false' ] || fail "upgrade changed the saved HTTP cookie mode"

# Exercise the packaged control script so the normalized value is verified at
# the process boundary inherited by the Go service, not only inside the helper.
mkdir -p "$TRIM_APPDEST/bin"
export JEEX_TEST_COOKIE_CAPTURE="$TEST_ROOT/runtime-cookie-secure"
printf '%s\n' '#!/bin/sh' 'exec sleep 30' > "$TRIM_APPDEST/bin/guacd"
printf '%s\n' \
  '#!/bin/sh' \
  'printf "%s" "${JEEX_COOKIE_SECURE-}" > "$JEEX_TEST_COOKIE_CAPTURE"' \
  'exec sleep 30' > "$TRIM_APPDEST/bin/jeex-terminal"
chmod 755 "$TRIM_APPDEST/bin/guacd" "$TRIM_APPDEST/bin/jeex-terminal"

unset JEEX_COOKIE_SECURE
"$SCRIPT_DIR/cmd/main" start
[ "$(cat "$JEEX_TEST_COOKIE_CAPTURE")" = 'false' ] || fail "runtime did not forward HTTP cookie mode"
"$SCRIPT_DIR/cmd/main" stop

rm -f "$JEEX_TEST_COOKIE_CAPTURE"
JEEX_COOKIE_SECURE=TRUE
write_config
unset JEEX_COOKIE_SECURE
"$SCRIPT_DIR/cmd/main" start
[ "$(cat "$JEEX_TEST_COOKIE_CAPTURE")" = 'true' ] || fail "runtime changed explicit secure cookies"
"$SCRIPT_DIR/cmd/main" stop

printf 'fnOS config tests passed.\n'
