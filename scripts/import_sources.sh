#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
state="$root/.source-import-state"
mkdir -p "$root/sources"

is_safe_archive() {
  local archive="$1" entry
  while IFS= read -r entry; do
    case "$entry" in
      /*|../*|*/../*|*/..) return 1 ;;
    esac
  done < <(zipinfo -1 "$archive")
  return 0
}

extract_archive() {
  local archive="$1" destination="$2" top
  mkdir -p "$destination"
  if ! is_safe_archive "$archive"; then
    echo "Unsafe path detected in $archive" >&2
    return 1
  fi

  mapfile -t tops < <(zipinfo -1 "$archive" | awk -F/ 'NF {print $1}' | sort -u)
  if [[ ${#tops[@]} -eq 1 && "${tops[0]}" != "." ]]; then
    unzip -q "$archive" -d "$destination"
  else
    top="$(basename "$archive" .zip)"
    mkdir -p "$destination/$top"
    unzip -q "$archive" -d "$destination/$top"
  fi
}

import_once() {
  [[ -f "$state" ]] && return 0
  mapfile -t archives < <(find "$root" -maxdepth 1 -type f -iname '*.zip' -print | sort)
  [[ ${#archives[@]} -eq 2 ]] || return 0

  extract_archive "${archives[0]}" "$root/sources/source-a"
  extract_archive "${archives[1]}" "$root/sources/source-b"
  printf '%s\n' "${archives[0]}" "${archives[1]}" > "$state"
  echo "READY_IMPORTED ${archives[0]} ${archives[1]}"
}

while true; do
  import_once
  sleep 2
done
