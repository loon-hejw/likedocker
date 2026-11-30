#!/usr/bin/env python3
"""Exercise two real MCP clients against an installed sandbox and storage profile."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, ExitStack
import json
import os
from pathlib import Path
import select
import subprocess
import tempfile
import time
import uuid


@contextmanager
def mcp(command, task):
    proc = subprocess.Popen([*command, "mcp", task], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
    seq = 0

    def rpc(method, params, notify=False):
        nonlocal seq
        seq += 1
        frame = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notify:
            frame["id"] = seq
        proc.stdin.write((json.dumps(frame) + "\n").encode())
        proc.stdin.flush()
        if notify:
            return
        if not select.select([proc.stdout], [], [], 180)[0]:
            raise TimeoutError(method)
        result = json.loads(proc.stdout.readline())
        assert result["id"] == seq and "result" in result, result
        return result["result"]

    def call(tool, arguments=None, rejected=False):
        out = rpc("tools/call", {"name": tool, "arguments": arguments or {}})
        assert bool(out.get("isError")) == rejected, (tool, out)
        return out.get("structuredContent", {})

    try:
        rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                           "clientInfo": {"name": "workspace-test", "version": "1"}})
        rpc("notifications/initialized", {}, True)
        assert {"workspace_save", "workspace_sync"} <= {t["name"] for t in rpc("tools/list", {})["tools"]}
        yield call
    finally:
        proc.stdin.close()
        proc.wait(timeout=15)


def run_test(command, profile, vm):
    admin = (["sudo", "-n"] if vm and os.getuid() != 0 else []) + command
    workspace = "qa-" + uuid.uuid4().hex
    tasks = []

    def cli(prefix, *args, check=True):
        return subprocess.run([*prefix, *args], capture_output=True, text=True, check=check, timeout=240)

    def create(owner="alice", tenant="engineering"):
        args = ["create", "--workspace", workspace, "--tenant", tenant, "--owner", owner, "--storage", profile]
        if vm:
            args += ["--memory", "448", "--cpus", "1", "--disk", "2"]
        p = cli(admin, *args, check=False)
        assert p.returncode == 0, (args, p.stderr)
        task = p.stdout.strip()
        tasks.append(task)
        return task

    def remove(task):
        cli(admin, "stop", task)
        cli(admin, "rm", task)
        tasks.remove(task)

    def write(call, path, text):
        call("write_file", {"path": path, "text": text})

    def content(call, path):
        return call("read_file", {"path": path})["text"]

    def execute(call, *args):
        result = call("exec", {"args": list(args)})
        assert result["exit_code"] == 0, result
        return result.get("stdout", "")

    try:
        a, b = create(), create()
        with ExitStack() as stack, tempfile.TemporaryDirectory() as tmp:
            left = stack.enter_context(mcp(command, a))
            right = stack.enter_context(mcp(command, b))
            with ThreadPoolExecutor(1) as pool:
                running = pool.submit(cli, command, "exec", a, "--", "sh", "-c",
                                      "echo writing > in-flight; sleep 2; echo complete > in-flight")
                for _ in range(100):
                    if cli(command, "exec", a, "--", "test", "-f", "in-flight", check=False).returncode == 0:
                        break
                    time.sleep(0.05)
                left("workspace_save")
                running.result()
            right("workspace_sync")
            assert content(right, "in-flight").strip() == "complete"
            execute(left, "python", "-c",
                    "from pathlib import Path as P; P('asset.bin').write_bytes(b'\\x00\\xff'*(5<<20)); "
                    "P('nested/node_modules').mkdir(parents=True); P('nested/node_modules/local').touch(); "
                    "P('.venv/private').touch()")
            input_file = Path(tmp) / "input.bin"
            input_file.write_bytes(b"\xff\x00project")
            cli(command, "put", a, input_file, "input.bin")
            write(right, "notes.md", "meeting")
            with ThreadPoolExecutor(2) as pool:
                results = list(pool.map(lambda c: c("workspace_save"), (left, right)))
            assert all(r["status"] == "saved" for r in results), results
            left("workspace_sync")
            right("workspace_sync")
            assert content(left, "notes.md") == "meeting"
            execute(right, "python", "-c",
                    "from pathlib import Path as P; assert P('asset.bin').read_bytes()==b'\\x00\\xff'*(5<<20); "
                    "assert not P('.venv/private').exists() and not P('nested/node_modules').exists()")
            execute(left, "sh", "-c", "test -f .venv/private && test -f nested/node_modules/local")
            cli(command, "get", b, "input.bin", Path(tmp) / "out")
            assert (Path(tmp) / "out").read_bytes() == input_file.read_bytes()

            for session in (left, right):
                write(session, "notes.md", "identical")
            assert left("workspace_save")["revision"] == right("workspace_save")["revision"]
            write(left, "notes.md", "published")
            rev = left("workspace_save")["revision"]
            write(right, "notes.md", "draft")
            write(right, "batch.txt", "private until resolved")
            for action in ("workspace_save", "workspace_sync"):
                report = right(action, rejected=True)
                assert report["conflicts"] == ["notes.md"] and report["revision"] == rev, report
            assert content(right, "notes.md") == "draft"
            c = create()
            with mcp(command, c) as fresh:
                assert content(fresh, "notes.md") == "published"
                execute(fresh, "sh", "-c", "test ! -e batch.txt")
            remove(c)
            write(left, "later", "advance")
            now = left("workspace_save")["revision"]
            args = {"revision": rev, "resolve": ["notes.md"]}
            assert right("workspace_sync", args, rejected=True)["status"] == "stale_revision"
            execute(right, "cp", "notes.md", "notes-copy.md")
            args["revision"] = now
            right("workspace_sync", args)
            assert content(right, "notes.md") == "published"
            assert content(right, "notes-copy.md") == "draft"
            right("workspace_save")
            left("workspace_sync")
            execute(left, "rm", "notes.md")
            deleted = left("workspace_save")["revision"]
            write(right, "notes.md", "keep my edit")
            assert right("workspace_save", rejected=True)["conflicts"] == ["notes.md"]
            cli(command, "workspace", "save", b, "--revision", deleted, "--resolve", "notes.md")
            cli(command, "workspace", "sync", a)
            assert content(left, "notes.md") == "keep my edit"
            if not vm and profile != "local":
                write(right, "unpublished", "resume my private draft")
        remove(a)
        remove(b)
        if not vm and profile != "local":
            cli(admin, "start", "--storage", profile, "--workspace", workspace, "--tenant", "engineering",
                "--owner", "alice", b)
            tasks.append(b)
            with mcp(command, b) as recovered:
                assert content(recovered, "unpublished") == "resume my private draft"
                recovered("workspace_sync")
                assert content(recovered, "unpublished") == "resume my private draft"
            remove(b)
        for owner, tenant, expect_file in (("bob", "engineering", False), ("alice", "other", False),
                                          ("alice", "engineering", True)):
            c = create(owner, tenant)
            with mcp(command, c) as fresh:
                op = "test -f" if expect_file else "test ! -e"
                execute(fresh, "sh", "-c", op + " notes.md")
                execute(fresh, "sh", "-c", "test ! -e unpublished")
            remove(c)
        print("PASS", profile, "two MCP sessions, concurrent merge, binary, private dependencies, conflicts, "
              "stale resolution, delete/edit, ownership, persistence", flush=True)
    finally:
        for task in list(tasks):
            remove(task)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", required=True)
    parser.add_argument("--vm", action="store_true", help="use sudo for Firecracker administration")
    parser.add_argument("command", nargs="+", help="CLI executable and optional backend")
    args = parser.parse_args()
    run_test(args.command, args.profile, args.vm)
