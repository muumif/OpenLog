#!/usr/bin/env bash
# Prints the release notes for a tag as Markdown: the commits since the
# previous release, grouped by their conventional-commit prefix (feat:,
# docs:, fix:, …), each linked to its commit on GitHub.
#
#   ./scripts/release-notes.sh v2.3.0 [owner/repo]
#
# The previous release is the nearest older tag without a suffix, so a
# release after v2.3.0-rc1 lists everything since v2.2.0. The repository
# defaults to $GITHUB_REPOSITORY, then to the origin remote. Needs the full
# history and tags (actions/checkout with fetch-depth: 0).
set -euo pipefail

tag="${1:?usage: release-notes.sh TAG [owner/repo]}"
repo="${2:-${GITHUB_REPOSITORY:-}}"
if [ -z "$repo" ]; then
  repo="$(git remote get-url origin | sed -E 's#^(https://github\.com/|git@github\.com:)##; s#\.git$##')"
fi

prev="$(git describe --tags --abbrev=0 --match 'v[0-9]*' --exclude '*-*' "$tag^" 2>/dev/null || true)"
range="$tag"
[ -n "$prev" ] && range="$prev..$tag"

# section TITLE TYPES… prints the commits whose type is one of TYPES
# ("*" for every type not claimed by an earlier section).
claimed=""
section() {
  local title="$1"; shift
  local types="$*" lines="" sha subject type
  while IFS=$'\t' read -r sha subject; do
    type="$(printf '%s' "$subject" | sed -nE 's/^([a-zA-Z]+)(\([^)]*\))?!?:.*/\1/p' | tr '[:upper:]' '[:lower:]')"
    if [ "$types" = "*" ]; then
      case " $claimed " in *" $type "*) [ -n "$type" ] && continue ;; esac
    else
      case " $types " in *" $type "*) ;; *) continue ;; esac
    fi
    lines+="- $subject ([${sha:0:7}](https://github.com/$repo/commit/$sha))"$'\n'
  done < <(git log --no-merges --reverse --format='%H%x09%s' "$range")
  claimed+=" $types"
  if [ -n "$lines" ]; then
    printf '## %s\n\n%s\n' "$title" "$lines"
  fi
}

section "Features" feat
section "Documentation" docs
section "Bugs" fix
section "Other changes" "*"

if [ -n "$prev" ]; then
  printf '**Full changelog:** https://github.com/%s/compare/%s...%s\n' "$repo" "$prev" "$tag"
fi
