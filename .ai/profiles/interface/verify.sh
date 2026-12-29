#!/usr/bin/env bash
# The interface's checks: types, component tests and the build of the page. A narrowed run keeps types
# and build whole, as neither can be narrowed, and runs the tests that reach the changed files.
set -u
# shellcheck source=../../scripts/lib/profile.sh
. "$(dirname "$0")/../../scripts/lib/profile.sh"

jp_begin interface

dir=adapters/delivery/laravel
install="npm --prefix $dir ci"
npm=(scripts/in-turn npm --prefix "$dir")
types="types (vue-tsc)"
tests="tests (vitest)"
build="build (vite)"
none="no changed file of the interface"
why="changed paths require the full set"

# related <path> — for jp_select: what `vitest related` is given for the path, ALL, or nothing when
# none of the checks reads it. A file of a kind it does not know is ALL, so that none is missed.
related() {
  local rel named
  case "$1" in
    "$dir"/*.go|"$dir"/resources/views/*|"$dir"/dist/*|"$dir"/node_modules/*) return 0 ;;
    "$dir"/*) rel=${1#"$dir"/} ;;
    *) return 0 ;;
  esac
  # What a deleted file reached can no longer be asked.
  [ -f "$1" ] || { echo ALL; return 0; }
  case "$rel" in
    resources/js/*.ts|resources/js/*.vue|resources/js/*.css|resources/css/*.css) ;;
    resources/js/*.json|resources/css/*.json)
      # vitest does not follow an import with ?raw, so the tests are found by the name.
      named=$(grep -rlF --include='*.test.ts' -- "${rel##*/}" "$dir/resources/js")
      [ -n "$named" ] || { echo ALL; return 0; }
      printf '%s\n' "$named" | sed "s#^$dir/##"
      ;;
    *) echo ALL; return 0 ;;
  esac
  printf '%s\n' "$rel"
}

# missing <label> — exit 0, after the check's line, when its tools are not here.
missing() {
  if [ ! -d "$dir/node_modules" ]; then
    jp_fail "$1" "no node_modules; run: $install"
  elif ! jp_have npm; then
    jp_skip "$1" "npm is not installed"
  else
    return 1
  fi
}

# whole <script> <label> — a check that runs over everything or not at all.
whole() {
  jp_covered "$1" "$2" && return
  if [ "${JIG_VERIFY_EXPLAIN:-}" = 1 ]; then
    if [ "$touched" = 1 ]; then
      jp_plan "$2" full "the whole project"
    else
      jp_plan "$2" skip "$none"
    fi
  elif [ "$touched" = 0 ]; then
    jp_skip "$2" "scope: $none"
  elif ! missing "$2"; then
    jp_run "$2" "" "${npm[@]}" run "$1"
  fi
}

# reached — run the tests of the selection.
reached() {
  local file log rc count=0 files=()
  while IFS= read -r file; do
    files+=("$file")
  done <<LIST
$JP_SELECTION
LIST
  while IFS= read -r file; do
    [ -z "$(related "$file")" ] || count=$((count + 1))
  done < "$JIG_VERIFY_FILES"

  log=$(mktemp) || { jp_fail "$tests" "no temporary file"; return; }
  # `exec`, not `run`: `vitest run related` would take "related" for the name of a test.
  # Without the flag vitest passes a run that found no test.
  jp_exec "${npm[@]}" exec -- vitest related --run --passWithNoTests=false --root "$dir" "${files[@]}" 2>&1 | tee "$log"
  rc=${PIPESTATUS[0]}
  if [ "$rc" = 0 ]; then
    jp_pass "$tests" "changed files: $count$JP_SELECTION_NOTE"
  elif [ "$rc" -ge 128 ]; then
    jp_incomplete "$tests" "killed by signal $((rc - 128))"
  elif grep -qE "No (affected )?test files found" "$log"; then
    jp_full_left_to_ci "$tests" "no test reaches the changed files" || jp_run "$tests" "" "${npm[@]}" run test
  else
    jp_fail "$tests" "changed files: $count$JP_SELECTION_NOTE"
  fi
  rm -f "$log"
}

select_tests() {
  jp_covered tests "$tests" && return
  if [ "${JIG_VERIFY_EXPLAIN:-}" = 1 ]; then
    jp_plan_select "$tests" "$JP_SELECTION" "vitest related"
  elif [ "$touched" = 0 ]; then
    jp_skip "$tests" "scope: $none"
  elif [ "$JP_SELECTION" = ALL ] && jp_full_left_to_ci "$tests" "$why"; then
    :
  elif ! missing "$tests"; then
    if ! jp_scoped || [ "$JP_SELECTION" = ALL ]; then
      jp_run "$tests" "" "${npm[@]}" run test
    else
      reached
    fi
  fi
}

# Every file that a check reads selects something, so an empty selection is an untouched interface.
touched=1
if jp_scoped; then
  jp_select related
  [ -n "$JP_SELECTION" ] || touched=0
fi

whole types "$types"
select_tests
whole build "$build"

[ "${JIG_VERIFY_EXPLAIN:-}" != 1 ] || exit 0

jp_end
