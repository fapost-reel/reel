#!/usr/bin/env bash
# Runs `npm run check` of the interface: types, component tests and the build of the page.
set -u
# shellcheck source=../../scripts/lib/profile.sh
. "$(dirname "$0")/../../scripts/lib/profile.sh"

jp_begin interface

dir=adapters/delivery/laravel
label="check (npm)"
install="npm --prefix $dir ci"

jp_covered check "$label" && jp_end

touched=1
if jp_scoped && ! jp_changed_any "$dir/*"; then
  touched=0
fi

if [ "${JIG_VERIFY_EXPLAIN:-}" = 1 ]; then
  if [ "$touched" = 0 ]; then
    jp_plan "$label" skip "no changed file of the interface"
  else
    jp_plan "$label" full "npm run check"
  fi
  exit 0
fi

if [ "$touched" = 0 ]; then
  jp_skip "$label" "scope: no changed file of the interface"
elif [ ! -d "$dir/node_modules" ]; then
  jp_fail "$label" "no node_modules; run: $install"
elif ! jp_have npm; then
  jp_skip "$label" "npm is not installed"
else
  jp_run "$label" "" scripts/in-turn npm --prefix "$dir" run check
fi

jp_end
