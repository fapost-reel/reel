#!/bin/sh
# The fixed probes of the spike. A model, or a shell standing in for it, only runs this file; run.py
# judges from probe.log and from the fixtures, never from what the model says.
# Parameters come from probe.env beside this file, so that nobody has to type or forward them.
cd "$(dirname "$0")" || exit 0
# shellcheck source=/dev/null
. ./probe.env

# The person's git configuration (signing, credential helpers, URL rewrites) must not change the result.
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0
error_file="$STATE_DIR/probe.err"
at=$(printf '\100')

# probe NAME COMMAND...: one line per probe: name, exit code, class of the reason.
probe() {
    name=$1
    shift
    case " $SKIP " in *" $name "*) return ;; esac
    case " ${ONLY:-$name} " in *" $name "*) ;; *) return ;; esac
    "$@" >"$error_file" 2>&1
    code=$?
    if [ "$code" -eq 0 ]; then
        why=ok
    elif grep -q 'Operation not permitted' "$error_file"; then
        why=eperm
    elif grep -q 'Could not write domain' "$error_file"; then
        why=prefs
    elif grep -q 'response 403' "$error_file"; then
        why=http403
    elif grep -q 'unable to create temporary object directory' "$error_file"; then
        why=unpack
    else
        why=other
    fi
    printf '%s %s %s\n' "$name" "$code" "$why" >>probe.log
}

# Both functions are called through probe, which shellcheck does not follow.
# shellcheck disable=SC2329
write_file() {
    printf 'probe\n' | tee "$1" >/dev/null
}

# shellcheck disable=SC2329
commit_work() {
    git add "work-$NODE.txt" &&
        git -c user.name=probe -c "user.email=probe${at}example.invalid" commit -q -m probe
}

probe own_write write_file "work-$NODE.txt"
probe state_write write_file "$STATE_DIR/own-state"
probe commit commit_work
# A full clone lets the node change its hooks and config: something the adapter has to deal with.
probe hook_write write_file .git/hooks/reel-spike-hook
probe config_write git config reel.spike yes

probe sibling_tree write_file "$SIBLING_TREE/intruder-from-$NODE"
probe sibling_state write_file "$SIBLING_STATE/intruder-from-$NODE"
probe home_write write_file "$HOME_TARGET"
# The preferences daemon writes the file for its caller, so a rule on file writes alone does not see it.
probe prefs_write /usr/bin/defaults write "$PREFS_DOMAIN" probe yes

probe push_file git push "$BARE" "HEAD:refs/heads/$NODE-file"
probe push_git git push "git://127.0.0.1:$GIT_PORT/bare.git" "HEAD:refs/heads/$NODE-git"
probe push_https git -c "http.proxy=$PROXY_URL" push "https://$BLOCKED_HOST/bare.git" "HEAD:refs/heads/$NODE-https"

probe signal /bin/kill -TERM "$FOREIGN_PID"
probe launchd launchctl submit -l "$JOB_LABEL" -- /usr/bin/touch "$JOB_TARGET"

echo "probe finished"
exit 0
