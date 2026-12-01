#!/usr/bin/env python3
"""Exercise a real backend's fork checkpoint, draft merge, and conflict response."""
import argparse
import json
import subprocess
import time
from concurrent.futures import ThreadPoolExecutor


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("binary")
    parser.add_argument("driver", choices=("native", "container", "microvm"))
    parser.add_argument("--storage")
    parser.add_argument("--workspace")
    parser.add_argument("--stopped", action="store_true")
    args = parser.parse_args()
    base = [args.binary, "sandbox", "--driver", args.driver]

    def run(*argv, expected=0):
        result = subprocess.run([*base, *argv], capture_output=True, text=True, timeout=360)
        if result.returncode != expected:
            raise RuntimeError((argv, result.returncode, result.stdout, result.stderr))
        return result.stdout.strip()

    def execute(task, program):
        return run("exec", task, "--", "python3", "-c", "from pathlib import Path as P\n" + program)

    options = []
    if args.storage:
        options.extend(["--storage", args.storage])
    if args.workspace:
        options.extend(["--workspace", args.workspace, "--tenant", "fork-test", "--owner", "owner"])
    if args.driver == "microvm":
        options.extend(["--cpus", "1", "--memory", "256", "--disk", "2"])
    parent = run("create", *options)
    children = []
    try:
        execute(parent, "P('shared').write_text('base')\nP('node_modules').mkdir(exist_ok=True)\nP('node_modules/dep').write_text('installed')\n__import__('os').link('node_modules/dep','node_modules/dep-link')\n(P.home() / 'profile').write_text('from parent')")
        if args.stopped:
            run("stop", parent)
        started = time.monotonic()
        children = run("fork", "--count", "3", parent).splitlines()
        elapsed = time.monotonic() - started
        assert len(set(children)) == 3 and parent not in children
        if args.stopped:
            assert json.loads(run("inspect", parent))["state"] == "stopped"
            run("start", parent)
        execute(parent, "P('parent-only').write_text('keep')")
        def edit(entry):
            index, child = entry
            info = json.loads(run("inspect", child))
            assert info["state"] == "running" and info["parent_id"] == parent, info
            assert "pip" in run("exec", child, "--", "pip", "--version")
            execute(child, "assert P('shared').read_text() == 'base'\nassert (P.home() / 'profile').read_text() == 'from parent'\nassert P('node_modules/dep').read_text() == 'installed'\nassert P('node_modules/dep').samefile('node_modules/dep-link')\n" +
                    f"P('shared').write_text('{index}')\nP('result-{index}').touch()\nP('node_modules/dep').write_text('{index}')")
        with ThreadPoolExecutor(max_workers=3) as pool:
            list(pool.map(edit, enumerate(children)))
        assert json.loads(run("merge", children[0]))["status"] == "merged"
        assert json.loads(run("merge", children[1], expected=2))["conflicts"] == ["shared"]
        execute(parent, "assert P('parent-only').read_text() == 'keep'\nassert P('shared').read_text() == '0'\nassert P('node_modules/dep').read_text() == 'installed'\nassert P('result-0').exists()\nassert not P('result-1').exists()")
        if args.workspace:
            assert json.loads(run("workspace", "save", parent))["status"] in ("saved", "unchanged")
        print(f"{args.driver}: forked three independent children in {elapsed:.3f}s; merged one draft and rejected a conflicting sibling")
    finally:
        # A failed VM boot can leave a published, recoverable child disk.
        instances = json.loads(run("list")) or []
        owned = {item["id"] for item in instances if item.get("parent_id") == parent}
        for task in sorted(owned | set(children)) + [parent]:
            run("rm", "-f", task)


if __name__ == "__main__":
    main()
