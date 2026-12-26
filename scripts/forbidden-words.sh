#!/usr/bin/env bash
# Forbidden-words hygiene guard — scans the tree for two classes of content that must NEVER be committed:
#   1. generic CREDENTIAL SHAPES (private keys, PAT/token prefixes, AWS key ids) — the built-in base set
#      below; public patterns, always scanned even without the deployment list (catches pasted secrets).
#   2. deployment-specific IDENTIFIERS (customer names, internal hostnames, account ids, sibling repos)
#      — sensitive, so kept OUT of this repo. Loaded from, in order:
#        a. $FORBIDDEN_WORDS_PATTERN      — a ready alternation regex (CI, injected from a secret)
#        b. scripts/forbidden-words.local — gitignored; one regex fragment per line (#-comments + blanks ok)
#      Absent (e.g. a fork PR / fresh clone) → only the credential shapes are scanned.
# This is a lightweight guard, NOT a full secret scanner — betterleaks + TruffleHog (CI) + GitHub secret scanning (once
# public) are the comprehensive layer. See scripts/forbidden-words.local.example for the list format.
#
# Runs at two points: the pre-commit hook (staged files) and CI (`just forbidden-words`, in the hygiene leg and `just check`).
# Portable (bash 3.2 / macOS): no mapfile / associative arrays.
#
# Usage:
#   scripts/forbidden-words.sh            # scan the whole tree
#   scripts/forbidden-words.sh <files...> # scan only these paths
#   scripts/forbidden-words.sh --staged  # scan NUL-delimited raw index changes from pre-commit
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
# shellcheck source=scripts/lib/private-paths.sh
. scripts/lib/private-paths.sh
# shellcheck source=scripts/lib/forbidden-words-pattern.sh
. scripts/lib/forbidden-words-pattern.sh   # sets $PATTERN

list_candidates() {
  if [ "$#" -gt 0 ]; then printf '%s\0' "$@"; else git ls-files -z; fi
}

scan_staged_blob() {
  local rc=0
  local -a statuses=(0 0)
  git --no-replace-objects cat-file blob "$1" 2>/dev/null | (
    grep -IiE -e "$PATTERN" >/dev/null 2>&1 || rc=$?
    # grep can stop at binary data. Drain the pipe so Git can report a read failure.
    cat >/dev/null || exit 2
    exit "$rc"
  ) || statuses=("${PIPESTATUS[@]}")
  if [ "${statuses[0]}" -ne 0 ]; then
    echo "forbidden-words: cannot read staged blob for $2" >&2
    exit 2
  fi
  return "${statuses[1]}"
}

# Validate the pattern once. grep exits 2 on a malformed regex; without this check that status would be
# read as "no hit" and the whole sweep (credential shapes included) would pass clean. Never print the
# pattern: it is the private term list.
pre=0
printf '' | grep -E -e "$PATTERN" >/dev/null 2>&1 || pre=$?
if [ "$pre" -gt 1 ]; then
  echo "forbidden-words: invalid pattern (grep exit $pre)" >&2
  exit 2
fi

staged=0
if [ "$#" -eq 1 ] && [ "$1" = --staged ]; then
  staged=1
  exec 3<&0
else
  exec 3< <(list_candidates "$@")
fi

hits=""
scanned=0
while IFS= read -r -d '' record <&3; do
  if [ "$staged" -eq 1 ]; then
    # A raw -z record has a header and a path. The new object ID names the staged bytes.
    IFS=' ' read -r _ mode _ oid _ <<< "$record"
    IFS= read -r -d '' f <&3 || { echo 'forbidden-words: incomplete staged record' >&2; exit 2; }
    case "$mode" in 100644|100755|120000) ;; *) continue ;; esac  # skip gitlinks
  else
    f="$record"
    [ -f "$f" ] || continue
  fi
  is_private "$f" && continue          # never scan private-only paths (they legitimately hold infra)
  scanned=$((scanned + 1))
  rc=0
  if [ "$staged" -eq 1 ]; then
    scan_staged_blob "$oid" "$f" || rc=$?
  else
    path="$f"
    case "$path" in -*) path="./$path" ;; esac  # pass option-like names as file paths
    m=$(grep -nIiE -e "$PATTERN" -- "$path" 2>/dev/null) || rc=$?
  fi
  if [ "$rc" -eq 0 ]; then
    hits="${hits}--- ${f}
"
    if [ "$staged" -eq 0 ]; then
      hits="${hits}${m}
"
    fi
  elif [ "$rc" -ne 1 ]; then  # 1 = no match; anything else is a grep failure, never a pass
    echo "forbidden-words: grep failed (exit $rc) on $f" >&2
    exit 2
  fi
done

if [ -n "$hits" ]; then
  {
    echo "FAIL: forbidden term(s) found (these must not be committed to this repo):"
    printf '%s' "$hits"
    echo "Fix the term, or — if the file is genuinely dev-only — add its path to PRIVATE_PATHS in"
    echo "scripts/lib/private-paths.sh so it is excluded from the scan."
  } >&2
  exit 1
fi
if [ "$staged" -eq 0 ] || [ "$scanned" -gt 0 ]; then
  echo "forbidden-words: clean (${scanned} public-surface files scanned)"
fi
