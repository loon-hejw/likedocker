#!/usr/bin/env python3
"""Exercise the same public session and Pipeline contract on each installed driver."""
import argparse
import json
import os
import re
import stat
import uuid
from pathlib import Path
import subprocess
import tempfile

def run(argv, expected=0, stdin=None):
    p = subprocess.run(argv, input=stdin, capture_output=True, text=True, timeout=360)
    if p.returncode != expected:
        raise AssertionError((argv, p.returncode, p.stdout, p.stderr))
    return p

def pipeline(binary, driver, directory, image, storage, remote=()):
    context = directory / "context"
    context.mkdir()
    (context / "input").write_text("source")
    config = directory / "pipeline.yaml"
    spec = {"context": "context", "stages": [
        {"name": "build", "env": {"LABEL": "built"}, "steps": ['test "$(cat input)" = source', 'echo "$LABEL" > artifact', 'echo first-log >&2']},
        {"name": "verify", "steps": ['test "$(cat artifact)" = built', 'echo second-log']}]}
    if image:
        spec["image"] = image
        spec["workdir"] = "/build"
        spec["stages"][1]["steps"].insert(0, 'test "$PWD" = /build')
    args = [binary, "pipeline", "run", "--driver", driver, *remote]
    if storage:
        args.extend(["--storage", storage])
    config.write_text(json.dumps(spec))
    output = run([*args, config])
    assert "second-log" in output.stdout and "first-log" in output.stderr, output
    if image:
        spec["workdir"] = "/build/work"
        config.write_text(json.dumps(spec))
        assert "top-level" in run([*args, config], 1).stderr
        spec["workdir"] = "/build"
    spec["stages"] = [{"name":"failure","steps":["echo failed-log >&2","exit 19"]}]
    config.write_text(json.dumps(spec))
    output = run([*args, config], 1)
    assert "exit 19" in output.stderr and "failed-log" in output.stderr, output
    if driver == "container" and image and not remote:
        if os.geteuid() == 0:
            spec["stages"] = [{"name": "artifacts", "steps": [
                "echo data > artifact && chmod 6640 artifact && ln artifact linked",
                "exit 19",
            ]}]
            config.write_text(json.dumps(spec))
            output = run([*args, "--keep-workspace", config], 1)
            assert "exit 19" in output.stderr, output
            kept = Path(re.search(r"\(workspace (.+)\)", output.stdout).group(1))
            artifact = kept / "artifact"
            assert artifact.read_text() == "data\n" and stat.S_IMODE(artifact.stat().st_mode) == 0o640
            assert artifact.samefile(kept / "linked")
        # The user-namespace driver must preserve the bounded shared-memory mount.
        spec["workdir"] = "/dev/shm"
        spec["stages"] = [{"name": "reserved", "steps": ["true"]}]
        config.write_text(json.dumps(spec))
        output = run([*args, "--network", "egress", config], 1)
        assert "workspace cannot be mounted under /dev" in output.stderr, output

def contract(binary, driver, image, storage):
    base = [binary, "sandbox", "--driver", driver]
    opts = (["--storage", storage] if storage else []) + (["--image", image] if image else [])
    if driver=="microvm":
        opts.extend(["--cpus","1","--memory","512","--disk","3"])
    def listing():
        return {i["id"] for i in json.loads(run([*base,"list"]).stdout)}
    key = run([*base,"create",*opts]).stdout.strip()
    with tempfile.TemporaryDirectory() as d:
        directory = Path(d)
        try:
            assert key in listing()
            state=json.loads(run([*base,"inspect",key]).stdout)
            assert state["state"]=="running" and state["driver"]==driver, state
            if driver == "microvm" and image:
                assert "args" not in state["spec"], state
            source=directory/"source"
            source.write_text("contract-data")
            run([*base,"put",key,source,"state"])
            run([*base,"stop",key])
            assert json.loads(run([*base,"inspect",key]).stdout)["state"]=="stopped"
            run([*base,"start",key])
            path = "state" if driver == "native" else "/workspace/state"
            assert run([*base,"exec",key,"--","cat",path]).stdout=="contract-data"
            if image=="alpine:latest":
                release=run([*base,"exec",key,"--","cat","/etc/alpine-release"]).stdout.strip()
                print(f"{driver} Alpine {release}",flush=True)
        finally:
            run([*base,"stop",key])
            run([*base,"rm",key])
        assert key not in listing()
        if driver == "microvm" and image == "alpine:latest":
            result = run([*base, "run", *opts], stdin="echo image-default\n")
            assert result.stdout == "image-default\n", result
        marker="CONTRACT_JOB="+uuid.uuid4().hex
        result=run([*base,"run",*opts,"--env",marker,"--","/bin/sh","-c",'test -n "$CONTRACT_JOB" || exit 2; echo out; echo err >&2; exit 23'],23)
        assert "out" in result.stdout and "err" in result.stderr, result
        check = "cat"
        if driver == "microvm" and image:
            check = "test -L /dev/stdin && test -L /dev/stdout && test -L /dev/stderr && test -w /dev/shm && cat"
        result = run([*base, "run", *opts, "--", "/bin/sh", "-c", check], stdin="contract-stdin")
        assert result.stdout == "contract-stdin", result
        remaining=json.loads(run([*base,"list"]).stdout)
        assert all(marker not in (v["spec"].get("env") or []) for v in remaining), "job was not reclaimed"
        pipeline(binary,driver,directory,image,storage)
    print(f"{driver} passed lifecycle, workspace, job exit and Pipeline contract",flush=True)

if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary",type=Path)
    p.add_argument("driver",choices=["container","native","microvm"])
    p.add_argument("--image",default="")
    p.add_argument("--storage",default="")
    args=p.parse_args()
    contract(args.binary.resolve(),args.driver,args.image,args.storage)
