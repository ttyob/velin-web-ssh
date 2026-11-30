# Executed on the SSH host by sh; requires Git and POSIX utilities, not Python.
set -eu
export LC_ALL=C GIT_OPTIONAL_LOCKS=0 GIT_TERMINAL_PROMPT=0 CDPATH=
if ! cd -- "$1" 2> /dev/null; then
  printf 'Repository directory does not exist or is not accessible: %s\n' "$1" >&2
  exit 2
fi
if ! root=$(git rev-parse --show-toplevel 2>&1); then
  printf 'Not a Git repository: %s\n%s\n' "$1" "$root" >&2
  exit 2
fi
if [ -z "$root" ] || ! cd -- "$root" 2> /dev/null; then
  printf 'Git repository root is not accessible: %s\n' "$root" >&2
  exit 2
fi
cd -- "$(git rev-parse --show-toplevel)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' 0
trap 'exit 130' 1 2 15
has_head=0
if git rev-parse --verify -q HEAD >/dev/null; then has_head=1; fi
git -c core.quotePath=true status --porcelain=v1 --untracked-files=all --no-renames > "$tmp/status"
if [ ! -s "$tmp/status" ]; then
  printf 'No pending changes.\n' >&2
  exit 1
fi
if git ls-files --unmerged | grep -q .; then
  printf 'Resolve merge conflicts before generating a commit message.\n' >&2
  exit 1
fi
printf 'BRANCH: ' > "$tmp/context"
git symbolic-ref --short -q HEAD >> "$tmp/context" || printf 'HEAD\n' >> "$tmp/context"
printf '\nALL PENDING CHANGES (index + worktree + untracked; status paths are Git-quoted):\n' >> "$tmp/context"
head -c 6144 "$tmp/status" >> "$tmp/context"
if [ "$(wc -c < "$tmp/status")" -gt 6144 ]; then
  printf '\n[STATUS TRUNCATED: additional paths omitted by the overview budget]\n' >> "$tmp/context"
fi
printf '\nFINAL WORKTREE PATCHES (2 context lines; up to 4 KiB per file):\n' >> "$tmp/context"
if [ "$has_head" = 1 ]; then
  git diff --no-ext-diff --no-textconv --no-renames --name-only -z HEAD -- > "$tmp/paths"
else
  git ls-files --cached -z > "$tmp/paths"
fi
git ls-files --others --exclude-standard -z >> "$tmp/paths"

cat > "$tmp/worker" <<'WORKER'
set -eu
tmp=$1
has_head=$2
shift 2
for file do
  # xargs stops immediately on 255, without starting more Git processes.
  if [ "$(wc -c < "$tmp/context")" -ge 26624 ]; then
    printf '\n[DETAILS OMITTED: total budget reached; use status overview for remaining changes]\n' >> "$tmp/context"
    exit 255
  fi
  printf '\n--- Path (literal, up to 1 KiB): ' >> "$tmp/context"
  printf '%s' "$file" | head -c 1024 >> "$tmp/context"
  printf ' ---\n' >> "$tmp/context"
  : > "$tmp/error"
  case "/$file" in
    */package-lock.json|*/pnpm-lock.yaml|*/yarn.lock|*/bun.lock|*/bun.lockb|*/Cargo.lock|*/composer.lock|*/Gemfile.lock|*/go.sum|*/poetry.lock|*/uv.lock|*/Pipfile.lock|*/vendor/*|*/node_modules/*|*/dist/*|*/build/*|*/.next/*|*/coverage/*|*/generated/*|*.min.js|*.min.css|*.map)
      printf '[DETAILS OMITTED: dependency lockfile or generated output; path/status only]\n' >> "$tmp/context"
      continue ;;
  esac
  # find -size uses metadata. wc -c can read the entire file on some hosts.
  if [ ! -L "./$file" ] && [ -f "./$file" ] && [ -n "$(find "./$file" -prune -type f -size +1048576c -print)" ]; then
    printf '[DETAILS OMITTED: file is above 1 MiB preview limit; path/status only]\n' >> "$tmp/context"
    continue
  fi
  # New/untracked files are bounded before diffing; never follow symlinks.
  if [ "$has_head" = 1 ] && { git --literal-pathspecs ls-files --error-unmatch -- "$file" >/dev/null 2>&1 || { [ ! -e "./$file" ] && [ ! -L "./$file" ]; }; }; then
    # HEAD -> final worktree includes both staged and unstaged edits, without
    # writing an index or invoking textconv/external diff helpers.
    git --literal-pathspecs diff --no-ext-diff --no-textconv --no-renames --no-color --stat=80 --patch --unified=2 HEAD -- "$file" 2> "$tmp/error" | head -c 4097 > "$tmp/patch"
  elif [ -L "./$file" ]; then
    printf '[SYMLINK target] ' > "$tmp/patch"
    readlink "./$file" | head -c 4096 >> "$tmp/patch"
  elif [ -f "./$file" ]; then
    if [ -n "$(find "./$file" -prune -type f -size +65536c -print)" ]; then
      printf '[DETAILS OMITTED: new/recreated file is above 64 KiB preview limit]\n' >> "$tmp/context"
      continue
    fi
    # A staged deletion can be recreated as an untracked file. Compare it to
    # its HEAD version, rather than describing it as a whole new file.
    base=/dev/null
    if [ "$has_head" = 1 ] && git cat-file -e "HEAD:$file" 2>/dev/null; then
      if [ "$(git cat-file -s "HEAD:$file")" -gt 65536 ]; then
        printf '[DETAILS OMITTED: recreated file has a base above 64 KiB preview limit]\n' >> "$tmp/context"
        continue
      fi
      git cat-file blob "HEAD:$file" > "$tmp/base"
      base=$tmp/base
    fi
    git diff --no-index --no-ext-diff --no-textconv --no-color --stat=80 --patch --unified=2 -- "$base" "./$file" 2> "$tmp/error" | head -c 4097 > "$tmp/patch"
  else
    printf '[No final regular file; removed before initial commit or special file]\n' >> "$tmp/context"
    continue
  fi
  # Git may report EPIPE when head has already collected the complete preview.
  if [ -s "$tmp/error" ] && [ "$(wc -c < "$tmp/patch")" -le 4096 ]; then
    printf '[DETAILS UNAVAILABLE: Git could not read this patch]\n' >> "$tmp/context"
    continue
  fi
  head -c 4096 "$tmp/patch" >> "$tmp/context"
  if [ "$(wc -c < "$tmp/patch")" -gt 4096 ]; then
    printf '\n[PATCH TRUNCATED: per-file 4 KiB limit]\n' >> "$tmp/context"
  fi
done
WORKER
if [ -s "$tmp/paths" ]; then
  result=0
  xargs -0 sh "$tmp/worker" "$tmp" "$has_head" < "$tmp/paths" 2> "$tmp/worker-error" || result=$?
else
  result=0
  : > "$tmp/worker-error"
fi
if [ "$result" != 0 ] && [ "$result" != 124 ]; then
  printf 'Failed to collect Git changes (exit %s):\n' "$result" >&2
  head -c 2048 "$tmp/worker-error" >&2
  printf '\n' >&2
  exit 1
fi
head -c 32768 "$tmp/context"
