# The functions of the interface's verify.sh: the profile's own copy of what it uses of Jig 1.7.0's
# library (lib/profile.sh), bodies unchanged, so that the profile works without Jig. It must keep to the
# protocol by which `jig verify` and Reel call a profile: the JIG_VERIFY_* variables, one line per check,
# `<profile>: <check>: pass|fail|skip|incomplete (<note>)`, and the exit status 0 (pass), 1 (fail),
# 2 (no check ran) or 3 (a check did not finish).
# bash 3.2, Linux and macOS.
# shellcheck shell=bash

JP_PROFILE=""
JP_STATUS=0
JP_RAN=0
JP_SCOPED=0
JP_INCOMPLETE=0
JP_SELECTION=""
JP_SELECTION_NOTE=""

# jp_begin <profile> — start a run of the profile: name it and read the scope.
jp_begin() {
  JP_PROFILE="$1"
  JP_STATUS=0
  JP_RAN=0
  JP_SCOPED=0
  JP_INCOMPLETE=0
  if [ "${JIG_VERIFY_SCOPE:-}" = changed ] && [ -n "${JIG_VERIFY_FILES:-}" ] \
     && [ -f "${JIG_VERIFY_FILES:-}" ]; then
    JP_SCOPED=1
  fi
  return 0
}

# jp_scoped — whether this run is narrowed to the changed files.
jp_scoped() { [ "$JP_SCOPED" = 1 ]; }

# jp_plan <check> <state> <reason> — one line of the plan, printed under JIG_VERIFY_EXPLAIN.
jp_plan() {
  local check="$1" state="$2" reason="$3"
  if [ "$JP_SCOPED" = 1 ] && [ ! -s "$JIG_VERIFY_FILES" ]; then
    state=skip
    reason="scope: changed, no changed files"
  fi
  case "$state" in
    full|filtered|skip|conditional) ;;
    *) return 1 ;;
  esac
  reason=${reason//$'\n'/, }
  printf 'PLAN %s: %s: %s (%s)\n' "$JP_PROFILE" "$check" "$state" "$reason"
}

# jp_plan_selection <check> <selection> <label> [reason] — the plan of a check that narrows to a selection.
jp_plan_selection() {
  local check="$1" selection="$2" label="$3" reason="${4:-}" listed
  if ! jp_scoped; then
    jp_plan "$check" full "full scope"
  elif [ -z "$selection" ]; then
    jp_plan "$check" skip "no changed file maps to this check"
  elif [ "$selection" = ALL ]; then
    jp_plan "$check" full "${reason:-changed paths require the full set}"
  else
    listed=$(printf '%s\n' "$selection" | paste -sd, -)
    jp_plan "$check" filtered "$label: $listed"
  fi
}

# _jp_dropped_by_v <var> <role> — put into <var> the layer that dropped the check, or nothing.
_jp_dropped_by_v() {
  local __jd_r __jd_f __jd_v
  printf -v "$1" '%s' ""
  [ -n "${JIG_VERIFY_CHECKS:-}" ] && [ -f "$JIG_VERIFY_CHECKS" ] || return 0
  while IFS=$'\t' read -r __jd_r __jd_f __jd_v || [ -n "$__jd_r" ]; do
    if [ "$__jd_r" = "$2" ] && [ "$__jd_f" = drop ]; then
      printf -v "$1" '%s' "$__jd_v"
      return 0
    fi
  done < "$JIG_VERIFY_CHECKS"
  return 0
}

# jp_covered <check> <label> — whether another profile covers this check or a layer dropped it; if so,
# print the line that says it.
jp_covered() {
  local check="$1" label="$2" word by="" reason IFS=$' \t\n' dropper=""
  set -f
  for word in ${JIG_VERIFY_COVERED:-}; do
    case "$word" in
      "$check="?*) by=${word#*=}; break ;;
    esac
  done
  set +f
  if [ -n "$by" ]; then
    reason="scope: covered by $by, $JP_PROFILE:$check"
  else
    _jp_dropped_by_v dropper "$check"
    [ -n "$dropper" ] || return 1
    reason="scope: dropped by $dropper, $JP_PROFILE:$check"
  fi
  if [ "${JIG_VERIFY_EXPLAIN:-}" = 1 ]; then
    jp_plan "$label" skip "$reason"
  else
    jp_skip "$label" "$reason"
  fi
  return 0
}

# jp_has_line <line> <text> — whether <line> is a whole line of <text>. Not `grep -q` in a pipe: under
# pipefail a reader that quits early can turn a match into a failure.
jp_has_line() {
  case $'\n'"$2"$'\n' in
    *$'\n'"$1"$'\n'*) return 0 ;;
  esac
  return 1
}

# _jp_decide_raw <builtin-fn> — what the changed files select, as the project's map or <builtin-fn> says.
# A function of its own: bash 3.2 misreads a `case` inside `$( )`.
_jp_decide_raw() {
  # A decision's filters are space-separated whatever IFS the caller left.
  local fn="$1" f decision tok IFS=$' \t\n'
  if [ -n "${JIG_VERIFY_MAPPED:-}" ] && [ -f "${JIG_VERIFY_MAPPED:-}" ]; then
    while IFS="$(printf '\t')" read -r f decision; do
      [ -n "$f" ] || continue
      case "$decision" in
        '?') "$fn" "$f" ;;
        -) ;;
        *)
          # A decision comes from a hand-edited file: a token must never
          # expand against the project's files.
          set -f
          for tok in $decision; do printf '%s\n' "$tok"; done
          set +f
          ;;
      esac
    done < "$JIG_VERIFY_MAPPED"
  else
    while IFS= read -r f; do
      [ -n "$f" ] || continue
      "$fn" "$f"
    done < "$JIG_VERIFY_FILES"
  fi
  return 0
}

# jp_ci_runs_full — whether the full set of a narrowed run is left to CI (verify.full_run: ci).
jp_ci_runs_full() {
  jp_scoped && [ "${JIG_VERIFY_FULL_RUN:-}" = ci ]
}

# jp_select <builtin-fn> — put the selection into JP_SELECTION, and into JP_SELECTION_NOTE what the
# check's line must say about it. Call it as a command, never inside `$( )`: it sets globals.
# shellcheck disable=SC2034  # read by the profile that sourced this
jp_select() {
  local raw rest
  JP_SELECTION=""
  JP_SELECTION_NOTE=""
  jp_scoped || return 0
  raw=$(_jp_decide_raw "$1")
  if ! jp_has_line ALL "$raw"; then
    JP_SELECTION=$(printf '%s\n' "$raw" | sed '/^$/d' | LC_ALL=C sort -u)
    return 0
  fi
  JP_SELECTION=ALL
  jp_ci_runs_full || return 0
  rest=$(printf '%s\n' "$raw" | sed -e '/^ALL$/d' -e '/^$/d' | LC_ALL=C sort -u)
  if [ -n "$rest" ]; then
    JP_SELECTION="$rest"
    JP_SELECTION_NOTE=", full set left to CI"
  fi
  return 0
}

# jp_full_left_to_ci <check> <why> — where a narrowed run would start the full set: leave it to CI and
# say so, or return 1 for the caller to run it.
jp_full_left_to_ci() {
  jp_ci_runs_full || return 1
  printf '%s: %s: skip (scope: %s, full set left to CI)\n' "$JP_PROFILE" "$1" "$2"
  return 0
}

# jp_plan_full <check> <reason> — the plan of a check whose narrowed run needs the full set.
jp_plan_full() {
  if jp_ci_runs_full; then
    jp_plan "$1" skip "scope: $2, full set left to CI"
  else
    jp_plan "$1" full "$2"
  fi
}

# jp_plan_select <check> <selection> <label> [reason] — the plan of a selection that jp_select made.
jp_plan_select() {
  local check="$1" selection="$2" label="$3" reason="${4:-}" listed
  if jp_scoped && [ "$selection" = ALL ]; then
    jp_plan_full "$check" "${reason:-changed paths require the full set}"
  elif jp_scoped && [ -n "$selection" ] && [ -n "$JP_SELECTION_NOTE" ]; then
    listed=$(printf '%s\n' "$selection" | paste -sd, -)
    jp_plan "$check" filtered "$label: $listed$JP_SELECTION_NOTE"
  else
    jp_plan_selection "$@"
  fi
}

# jp_exec <cmd...> — run a command where the project runs: behind the prefix JIG_RUN_EXEC, if there is one.
jp_exec() {
  local -a pre
  if [ -z "${JIG_RUN_EXEC:-}" ]; then
    "$@"
    return
  fi
  read -r -a pre <<EOF
$JIG_RUN_EXEC
EOF
  if [ -n "${JIG_VERIFY_RUN_TOKEN:-}" ]; then
    "${pre[@]}" env "JIG_VERIFY_RUN=$JIG_VERIFY_RUN_TOKEN" "$@" </dev/null
  else
    "${pre[@]}" "$@" </dev/null
  fi
}

# jp_have <cmd> — whether <cmd> can be run there.
jp_have() {
  if [ -z "${JIG_RUN_EXEC:-}" ]; then
    command -v "$1" >/dev/null 2>&1
    return
  fi
  # shellcheck disable=SC2016  # $1 is the inner shell's argument, by design
  jp_exec sh -c 'command -v "$1" >/dev/null 2>&1' sh "$1" >/dev/null 2>&1
}

# jp_run <check> <note> <cmd...> — run a check and print its line. A check killed by a signal gave no
# verdict, so it is incomplete, not failed.
jp_run() {
  local check="$1" note="$2" suffix="" rc=0
  shift 2
  [ -z "$note" ] || suffix=" ($note)"
  JP_RAN=1
  jp_exec "$@" || rc=$?
  if [ "$rc" -eq 0 ]; then
    printf '%s: %s: pass%s\n' "$JP_PROFILE" "$check" "$suffix"
  elif [ "$rc" -ge 128 ]; then
    jp_incomplete "$check" "killed by signal $((rc - 128))${note:+, $note}"
  else
    printf '%s: %s: fail%s\n' "$JP_PROFILE" "$check" "$suffix"
    JP_STATUS=1
  fi
}

# jp_pass / jp_fail <check> <note> — record a verdict that the profile reached itself.
jp_pass() {
  JP_RAN=1
  printf '%s: %s: pass%s\n' "$JP_PROFILE" "$1" "${2:+ ($2)}"
}
jp_fail() {
  JP_RAN=1
  JP_STATUS=1
  printf '%s: %s: fail%s\n' "$JP_PROFILE" "$1" "${2:+ ($2)}"
}

# jp_incomplete <check> <reason> — a check that started and did not finish.
jp_incomplete() {
  JP_RAN=1
  JP_INCOMPLETE=1
  printf '%s: %s: incomplete%s\n' "$JP_PROFILE" "$1" "${2:+ ($2)}"
}

# jp_skip <check> <reason> — a check that did not run, and why.
jp_skip() {
  printf '%s: %s: skip (%s)\n' "$JP_PROFILE" "$1" "$2"
}

# jp_end — exit. A check that did not finish comes first: the failures beside it cannot be trusted.
jp_end() {
  if [ "$JP_INCOMPLETE" = 1 ]; then
    exit 3
  fi
  if [ "$JP_RAN" = 0 ]; then
    exit 2
  fi
  exit "$JP_STATUS"
}
