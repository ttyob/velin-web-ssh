#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
mobile_dir="$(cd "$script_dir/.." && pwd)"
repo_root="$(cd "$mobile_dir/.." && pwd)"
android_home="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/android-sdk}}"
ndk_home="${ANDROID_NDK_HOME:-$android_home/ndk/27.0.12077973}"
tool_dir="${TSNET_TOOL_DIR:-$repo_root/.tmp/tsnetbridge-tools}"
go_bin="${GO_BIN:-go}"
mobile_version="v0.0.0-20261210021432-8278c22f72ca"
target="${TSNET_GOMOBILE_TARGET:-android}"
output="${1:-$mobile_dir/app/build/generated/tsnetbridge/tsnetbridge.aar}"
tailnet_tags="${TSNET_BUILD_TAGS:-ts_omit_systray,ts_omit_kube,ts_omit_aws,ts_omit_bird,ts_omit_qrcodes,ts_omit_desktop_sessions,ts_omit_dbus,ts_omit_networkmanager,ts_omit_resolved,ts_omit_sdnotify,ts_omit_tpm,ts_omit_logtail,ts_omit_synology,ts_omit_syspolicy,ts_omit_iptables,ts_omit_tap,ts_omit_linuxdnsfight,ts_omit_captiveportal,ts_omit_completion,ts_omit_completion_scripts,ts_omit_oauthkey,ts_omit_syslog,ts_omit_clientupdate,ts_omit_portlist,ts_omit_capture,ts_omit_debugportmapper,ts_omit_wakeonlan,ts_omit_serviceclientprefs,ts_omit_androidbin,ts_omit_androiddns,ts_omit_connreject}"

if [[ ! -x "$ndk_home/ndk-build" ]]; then
  echo "Android NDK not found: $ndk_home" >&2
  exit 2
fi

mkdir -p "$tool_dir" "$(dirname "$output")"
export GOBIN="$tool_dir"
export PATH="$tool_dir:$android_home/platform-tools:$PATH"
export ANDROID_HOME="$android_home"
export ANDROID_NDK_HOME="$ndk_home"

if [[ ! -x "$tool_dir/gomobile" ]]; then
  "$go_bin" install "golang.org/x/mobile/cmd/gomobile@$mobile_version"
fi
if [[ ! -x "$tool_dir/gobind" ]]; then
  "$go_bin" install "golang.org/x/mobile/cmd/gobind@$mobile_version"
fi
"$tool_dir/gomobile" init

cd "$script_dir"
"$tool_dir/gomobile" bind \
  -target="$target" \
  -androidapi 26 \
  -tags="$tailnet_tags" \
  -trimpath \
  -ldflags="-s -w -buildid= -linkmode=external -extldflags=-Wl,-z,max-page-size=16384" \
  -o "$output" \
  .

printf '%s\n' "$output"
