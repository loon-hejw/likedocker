#!/usr/bin/env python3
"""Maintainer build of an individual macOS runtime component from verified sources."""
from pathlib import Path
import hashlib
import os
import platform
import shutil
import subprocess
import sys

BASE = Path(__file__).resolve().parents[1]
WORK = BASE / "bin/macos-build"
RECORDS = [line.split() for line in (BASE / "scripts/macos-sources.lock").read_text().splitlines()]
JOBS = os.environ.get("JOBS", "6")


def checked_input(record):
    _, _, checksum, url = record
    path = WORK / "downloads" / url.rsplit("/", 1)[1]
    if hashlib.sha256(path.read_bytes()).hexdigest() != checksum:
        raise ValueError(f"checksum mismatch: {path}")
    return path


def build(name):
    record = next(r for r in RECORDS if r[0] == name)
    archive = checked_input(record)
    source = WORK / "src" / archive.name.split(".tar.")[0].removesuffix(".tgz")
    stage = WORK / "stage" / name
    source.parent.mkdir(parents=True, exist_ok=True)
    stage.mkdir(parents=True, exist_ok=True)
    if not source.exists():
        subprocess.run(["/usr/bin/tar", "-xf", archive, "-C", source.parent], check=True)
    env = {**os.environ, "PATH": "/usr/bin:/bin:/usr/sbin:/sbin", "CC": "clang", "CXX": "clang++",
           "LC_ALL": "C", "PKG_CONFIG": "/usr/bin/false"}
    ssl = WORK / "stage/openssl"
    curl = WORK / "stage/curl"
    with (WORK / (name + ".log")).open("a") as log:
        def run(*args):
            print("+", *args, file=log, flush=True)
            subprocess.run(args, cwd=source, env=env, stdout=log, stderr=subprocess.STDOUT, check=True)

        configure = ["./configure", "--prefix=/"]
        make = ["make", "-j" + JOBS]
        install = ["make", "install", "DESTDIR=" + str(stage)]
        if name == "openssl":
            run("./Configure", "darwin64-arm64-cc", "--prefix=/", "--openssldir=/etc/ssl",
                "--libdir=lib", "no-shared", "no-tests", "no-module")
            run(*make, "build_libs")
            run("make", "install_dev", "DESTDIR=" + str(stage))
        elif name == "node":
            run(sys.executable, "configure.py", "--prefix=/", "--with-intl=small-icu", "--without-corepack")
            run(*make)
            run(*install)
        elif name == "bash":
            for patch in (r for r in RECORDS if r[0] == "bash-patch"):
                marker = source / (".applied-" + patch[1])
                if not marker.exists():
                    run("patch", "-p0", "-i", checked_input(patch))
                    marker.touch()
            run(*configure, "--disable-nls", "--without-bash-malloc")
            run(*make)
            run(*install)
        elif name == "coreutils":
            run(*configure, "--disable-nls", "--disable-acl", "--without-gmp")
            run(*make)
            run(*install)
        elif name == "python":
            run(*configure, "--without-static-libpython", "--with-openssl=" + str(ssl),
                "--with-ensurepip=upgrade")
            run(*make)
            run(*install)
        elif name == "curl":
            run(*configure, "--disable-shared", "--enable-static", "--with-openssl=" + str(ssl),
                "--without-libpsl", "--without-libidn2", "--without-brotli", "--without-zstd",
                "--without-nghttp2", "--without-libssh2", "--disable-ldap", "--with-ca-bundle=/etc/ssl/cert.pem")
            run(*make)
            run(*install)
        elif name == "git":
            options = ["prefix=/", "SHELL_PATH=sh", "NO_RUST=YesPlease", "NO_TCLTK=YesPlease", "NO_GETTEXT=YesPlease", "NO_PERL=YesPlease",
                       "NO_PYTHON=YesPlease", "RUNTIME_PREFIX=YesPlease", "CURLDIR=" + str(curl),
                       "OPENSSLDIR=" + str(ssl), "CURL_CFLAGS=-I" + str(curl / "include"),
                       "CURL_LDFLAGS=" + str(curl / "lib/libcurl.a") + " -L" + str(ssl / "lib")
                       + " -lssl -lcrypto -lz -framework SystemConfiguration -framework CoreServices -framework CoreFoundation -framework Security"]
            run(*make, *options, "all")
            run(*install, *options)
    print("built", name, flush=True)


if __name__ == "__main__":
    if platform.system() != "Darwin" or platform.machine() != "arm64":
        sys.exit("build this release on an Apple Silicon Mac")
    build(sys.argv[1])
