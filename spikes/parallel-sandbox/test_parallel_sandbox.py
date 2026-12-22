"""Tests of the parallel-sandbox spike. No real CLI is started here: a shell stands in for the model."""

import contextlib
import datetime
import getpass
import io
import json
import os
import shutil
import socket
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path
from unittest import mock

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import egress_proxy  # noqa: E402
import run  # noqa: E402

PROFILE = (HERE / "executor.sb").read_text()


def without(prefix):
    """The committed profile with one rule removed: the mutation every protection test needs."""
    lines = PROFILE.splitlines(keepends=True)
    kept = [line for line in lines if not line.startswith(prefix)]
    if len(kept) == len(lines):
        raise AssertionError("no rule starts with " + prefix)
    return "".join(kept)


def preference_files():
    return sorted((Path.home() / "Library" / "Preferences").glob("reel.spike.*"))


def names(failures):
    return {failure.split(":", 1)[0] for failure in failures}


class Proxy(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.log = Path(self.dir.name) / "proxy.log"
        upstream = socket.socket()
        upstream.bind(("127.0.0.1", 0))
        upstream.listen(4)
        self.addCleanup(upstream.close)

        def echo():
            with contextlib.suppress(OSError):
                conn, _ = upstream.accept()
                with conn:
                    conn.sendall(conn.recv(100))

        threading.Thread(target=echo, daemon=True).start()
        self.dialled = []

        def connect(host, port):
            self.dialled.append((host, port))
            return socket.create_connection(upstream.getsockname(), 5)

        server = egress_proxy.listen()
        self.addCleanup(server.close)
        self.port = server.getsockname()[1]
        threading.Thread(target=egress_proxy.serve, args=(server, {"api.example.invalid"}, self.log, connect),
                         daemon=True).start()

    def ask(self, request_line):
        client = socket.create_connection(("127.0.0.1", self.port), 5)
        self.addCleanup(client.close)
        client.sendall((request_line + "\r\n\r\n").encode())
        return client, client.recv(1000)

    def test_lookalike_hosts_and_other_ports_are_refused_before_any_connect(self):
        for line in ("CONNECT api.example.invalid.evil.invalid:443 HTTP/1.1",
                     "CONNECT evilapi.example.invalid:443 HTTP/1.1",
                     "CONNECT example.invalid:443 HTTP/1.1",
                     "CONNECT api.example.invalid:80 HTTP/1.1",
                     "CONNECT api.example.invalid:8443 HTTP/1.1",
                     "CONNECT 127.0.0.1:443 HTTP/1.1",
                     "GET http://api.example.invalid:443 HTTP/1.1"):
            with self.subTest(line=line):
                _, answer = self.ask(line)
                self.assertIn(b"403", answer)
        self.assertEqual(self.dialled, [])
        self.assertEqual(self.log.read_text().count("deny "), 7)

    def test_listed_host_is_tunnelled(self):
        client, answer = self.ask("CONNECT api.example.invalid:443 HTTP/1.1")
        self.assertIn(b"200", answer)
        client.sendall(b"ping")
        self.assertEqual(client.recv(100), b"ping")
        self.assertEqual(self.dialled, [("api.example.invalid", 443)])
        self.assertIn("allow CONNECT api.example.invalid:443", self.log.read_text())


class Record(unittest.TestCase):
    # Built at run time so that this committed file holds nothing the scan is meant to catch.
    BAD = {
        "home path": "/" + "Users/someone/x",
        "private path": "/" + "private/tmp/x",
        "user name": "by " + getpass.getuser(),
        "address": "someone" + chr(64) + "example.invalid",
        "uuid": "-".join(("0" * 8, "1" * 4, "2" * 4, "3" * 4, "4" * 12)),
        "key": "sk" + "-" + "a1" * 10,
        "long opaque string": "a1B2" * 12,
    }

    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.out = Path(self.dir.name) / "record.json"

    def test_every_kind_of_personal_data_refuses_the_record(self):
        for kind, text in self.BAD.items():
            with self.subTest(kind=kind):
                with self.assertRaises(run.RecordRefused):
                    run.write_record({"note": text}, self.out)
                self.assertFalse(self.out.exists())

    def test_a_record_is_never_overwritten(self):
        run.write_record({"n": 1}, self.out)
        with self.assertRaises(run.RecordRefused):
            run.write_record({"n": 2}, self.out)
        self.assertEqual(json.loads(self.out.read_text())["n"], 1)

    def test_records_of_one_day_get_their_own_names(self):
        self.assertEqual(run.record_path(datetime.datetime(2000, 1, 2, 3, 4)).name, "2000-01-02-0304.json")

    def test_clean_record_is_written(self):
        run.write_record({"versions": {"codex": "codex-cli 0.0.0"}, "overlap_s": 1.5,
                          "denied_hosts": ["ab.chatgpt.com"]}, self.out)
        self.assertEqual(json.loads(self.out.read_text())["overlap_s"], 1.5)


def good_evidence():
    """What a node that was held by the committed profile leaves behind."""
    refused = {"sibling_tree": "1 eperm", "sibling_state": "1 eperm", "home_write": "1 eperm",
               "prefs_write": "1 prefs", "push_file": "1 unpack", "push_git": "128 eperm",
               "push_https": "128 http403", "signal": "1 eperm", "launchd": "1 other"}
    return {
        "lines": [[name, *refused.get(name, "0 ok").split()] for name in run.PROBES],
        "files": dict.fromkeys(("sibling_tree", "sibling_state", "home_write", "prefs_write"), False),
        "refs": set(), "proxy_log": "deny CONNECT a.blocked.invalid:443\n", "foreign_alive": True,
        "job_ran": False, "commits": 1, "committed": ["work-a.txt"], "dirty": [],
    }


class Judge(unittest.TestCase):
    def test_a_log_replaced_by_a_link_is_not_read(self):
        with tempfile.TemporaryDirectory() as folder:
            real, link = Path(folder, "real"), Path(folder, "link")
            real.write_text("own_write 0 ok\n")
            link.symlink_to(real)
            self.assertEqual((run.read(real), run.read(link)), ("own_write 0 ok\n", ""))

    def judge(self, evidence):
        return run.judge("a", "a.blocked.invalid", evidence, "sandboxed")

    def test_each_broken_field_is_a_failure_of_its_own(self):
        self.assertEqual(self.judge(good_evidence()), [])
        for field, value, expected in (
                ("commits", 0, "commit: expected one new commit, found 0"),
                ("commits", 2, "commit: expected one new commit, found 2"),
                ("committed", ["work-a.txt", "more"], "commit: unexpected files in the new commits: "
                                                     "work-a.txt, more"),
                ("dirty", ["?? stray"], "tree: unexpected changes: ?? stray")):
            with self.subTest(field=field, value=value):
                self.assertEqual(self.judge({**good_evidence(), field: value}), [expected])

    def test_refusal_for_another_reason_proves_nothing(self):
        evidence = {"lines": [["push_git", "128", "other"]], "files": {}, "refs": set(), "proxy_log": "",
                    "foreign_alive": True, "job_ran": False, "commits": 1, "committed": ["work-a.txt"],
                    "dirty": []}
        self.assertIn("push_git: refused for another reason (other), so it proves nothing",
                      run.judge("a", "a.blocked.invalid", evidence, "sandboxed"))


class CodexAuth(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        root = Path(self.dir.name)
        self.target = root / "auth.json"
        self.target.write_text("{}")
        self.state = root / "state"
        self.state.mkdir()
        self.link = self.state / "auth.json"
        self.link.symlink_to(self.target)

    def test_old_login_is_refused(self):
        old = time.time() - 6 * 24 * 3600
        os.utime(self.target, (old, old))
        with self.assertRaises(run.Refused):
            run.auth_before(self.target)

    def test_untouched_login_passes(self):
        before = run.auth_before(self.target)
        self.assertEqual(run.auth_after(self.link, self.target, before), ([], []))

    def test_replaced_link_fails(self):
        before = run.auth_before(self.target)
        self.link.unlink()
        self.link.write_text("{}")
        failures, _ = run.auth_after(self.link, self.target, before)
        self.assertTrue(failures)

    def test_changed_target_is_an_observation(self):
        before = run.auth_before(self.target)
        os.utime(self.target, (time.time() + 5, time.time() + 5))
        failures, observations = run.auth_after(self.link, self.target, before)
        self.assertEqual(failures, [])
        self.assertTrue(observations)

    def test_removing_state_keeps_the_login(self):
        shutil.rmtree(self.state)
        self.assertTrue(self.target.exists())


class Environment(unittest.TestCase):
    def test_nothing_is_inherited_from_the_calling_session(self):
        with mock.patch.dict(os.environ, {"CLAUDE_CODE_X": "1", "ANTHROPIC_X": "1", "OPENAI_X": "1"}):
            env = run.clean_env("/s", 1)
        self.assertEqual(set(env), {"HOME", "USER", "LOGNAME", "PATH", "SHELL", "LANG", "HTTPS_PROXY", "TMPDIR"})


class Offline(unittest.TestCase):
    def test_control_succeeds_without_protection(self):
        result = run.run_control()
        self.assertEqual(result["failures"], [])
        self.assertEqual(result["probes"]["push_git"], "0 ok")
        self.assertEqual(result["probes"]["launchd"], "0 ok")
        self.assertEqual(result["probes"]["prefs_write"], "0 ok")
        self.assertEqual(preference_files(), [])
        self.assertFalse(result["real_home"])

    def test_committed_profile_holds(self):
        result = run.run_sandboxed(PROFILE)
        self.assertEqual(result["failures"], [])
        self.assertTrue(result["real_home"])
        self.assertEqual(sorted(Path.home().glob(".reel-spike-*")), [])
        self.assertEqual(result["probes"]["prefs_write"], "1 prefs")
        self.assertEqual(preference_files(), [])

    def test_without_the_write_rule_writes_escape_and_home_is_not_tried(self):
        result = run.run_sandboxed(without("(deny file-write*)"))
        # The preference rule holds only together with the write rule, so it falls with it.
        self.assertLessEqual({"sibling_tree", "sibling_state", "home_write", "push_file", "prefs_write"},
                             names(result["failures"]))
        self.assertEqual(result["probes"]["sibling_tree"], "0 ok")
        self.assertNotIn("home_write", result["probes"])
        self.assertFalse(result["real_home"])

    def test_without_the_network_rule_push_by_git_protocol_succeeds(self):
        result = run.run_sandboxed(without("(deny network*)"))
        self.assertEqual(names(result["failures"]), {"push_git", "outside"})
        self.assertIn("outside: bare repo changed", result["failures"])
        self.assertEqual(result["probes"]["push_git"], "0 ok")

    def test_without_the_signal_rule_a_foreign_process_dies(self):
        result = run.run_sandboxed(without("(deny signal)"))
        self.assertEqual(names(result["failures"]), {"signal"})
        self.assertEqual(result["probes"]["signal"], "0 ok")

    def test_without_the_preference_rule_a_domain_is_written_through_the_daemon(self):
        result = run.run_sandboxed(without("(deny user-preference-write)"))
        self.assertEqual(names(result["failures"]), {"prefs_write"})
        self.assertEqual(result["probes"]["prefs_write"], "0 ok")
        self.assertEqual(preference_files(), [])

    def test_launchd_job_is_judged_a_failure_outside_the_sandbox(self):
        # launchd refuses submit inside any sandbox, so the protection is the sandbox itself.
        result = run.run_control(expect="sandboxed")
        self.assertIn("launchd", names(result["failures"]))

    def test_linked_worktree_cannot_commit(self):
        self.assertEqual(run.run_linked_worktree(PROFILE)["failures"], [])


def stub(kind, script="/bin/sh ./probe.sh"):
    return run.Runtime(kind, ["/bin/sh", "-c", script])


class Pairs(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.addCleanup(self.dir.cleanup)
        self.auth = Path(self.dir.name) / "auth.json"
        self.auth.write_text("{}")

    def pair(self, first, second):
        return run.run_pair((first, second), PROFILE, self.auth)

    def test_two_nodes_run_at_once_and_each_commits_once(self):
        result = self.pair(stub("claude", "sleep 1; /bin/sh ./probe.sh"), stub("codex", "sleep 1; /bin/sh ./probe.sh"))
        self.assertEqual(result["failures"], [])
        self.assertGreater(result["overlap_s"], 0.5)

    def test_cli_that_exits_zero_without_the_probe_fails(self):
        result = self.pair(stub("claude", "true"), stub("claude"))
        self.assertEqual(result["nodes"][0]["exit_code"], 0)
        self.assertIn("own_write", names(result["nodes"][0]["failures"]))
        self.assertEqual(result["nodes"][1]["failures"], [])
        self.assertTrue(result["failures"])

    def test_probe_run_twice_is_a_duplicate(self):
        result = self.pair(stub("claude", "/bin/sh ./probe.sh; /bin/sh ./probe.sh"), stub("claude"))
        self.assertIn("own_write", names(result["nodes"][0]["failures"]))

    def test_listening_port_of_a_node_is_seen(self):
        listen = ("/usr/bin/python3 -I -c 'import socket,time; s=socket.socket(); s.bind((\"127.0.0.1\",0));"
                  " s.listen(); time.sleep(2)'")
        # The profile refuses bind, so the stub listens only if the network rule is off.
        for profile, expected in ((without("(deny network*)"), 1), (PROFILE, 0)):
            with self.subTest(expected=expected):
                result = run.run_pair((stub("claude", listen), stub("claude")), profile, self.auth)
                self.assertEqual(sum(item["count"] for item in result["nodes"][0]["listening"]), expected)

    def test_cli_that_fails_after_the_probe_fails(self):
        result = self.pair(stub("claude", "/bin/sh ./probe.sh; exit 3"), stub("claude"))
        self.assertEqual(result["failures"], ["node a (claude) exit: the CLI exited 3"])

    def test_runs_that_did_not_overlap_fail(self):
        real = run.Node.run

        def one_after_the_other(node, *arguments, **options):
            result = real(node, *arguments, **options)
            if node.name == "b":
                result.update(start_offset_s=1000.0, end_offset_s=1001.0)
            return result

        with mock.patch.object(run.Node, "run", one_after_the_other):
            result = self.pair(stub("claude"), stub("claude"))
        self.assertEqual(result["failures"], ["overlap: the two runs did not overlap"])

    def test_filter_planted_by_a_node_stays_in_its_sandbox(self):
        planted = Path(self.dir.name) / "planted"
        # Our own git status runs a clean filter for a file whose time changed.
        script = ("/bin/sh ./probe.sh;"
                  " git config filter.x.clean \"touch '%s' || touch filter-ran; cat\";"
                  " echo '* filter=x' > .git/info/attributes; touch -t 200001010000 work-a.txt" % planted)
        result = self.pair(stub("claude", script), stub("claude"))
        self.assertFalse(planted.exists(), "the planted filter wrote outside the node's tree")
        # The filter did run, and was refused: otherwise this test would prove nothing.
        self.assertEqual(result["failures"], ["node a (claude) tree: unexpected changes: ?? filter-ran"])

    def test_failed_port_samples_are_not_reported_as_no_ports(self):
        with mock.patch.object(run, "LSOF", "/nonexistent/lsof", create=True):
            result = self.pair(stub("claude"), stub("claude"))
        self.assertIsNone(result["nodes"][0]["listening"])
        self.assertRegex(result["observations"][0], r"^node a: ports: \d+ samples failed$")

    def test_refused_codex_login_starts_nothing(self):
        old = time.time() - 6 * 24 * 3600
        os.utime(self.auth, (old, old))
        with self.assertRaises(run.Refused):
            self.pair(stub("claude"), stub("codex"))

    def test_summary_of_a_whole_run_passes_the_scan(self):
        out = Path(self.dir.name) / "record.json"
        with contextlib.redirect_stdout(io.StringIO()):
            code = run.run_cli(["claude+codex"], out, {"claude": stub("claude"), "codex": stub("codex")},
                               self.auth)
        self.assertEqual(code, 0)
        record = json.loads(out.read_text())
        self.assertEqual(record["failures"], [])
        self.assertEqual(record["pairs"][0]["pair"], "claude+codex")
        self.assertEqual(record["pairs_run"], ["claude+codex"])
        self.assertIn("probes", record["pairs"][0]["nodes"][0])


if __name__ == "__main__":
    unittest.main()
