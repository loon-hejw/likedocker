# likedocker

**English** · [中文](README.zh-CN.md)

A container runtime built from scratch in Go — Linux namespaces, overlayfs
rootfs, cgroup v2 limits, bridge networking, volumes, OCI registry pull, a small
CI pipeline engine, and nested execution. Built incrementally over twelve
milestones (M1–M12) to demystify how containers actually work, with no
dependency on Docker or containerd at runtime.

> Educational by design, but real: it pulls and runs genuine OCI images
> (Alpine, golang, kaniko, …), builds container images in a pipeline, and even
> runs **inside** Docker.

For LLM tools, the Linux ARM64 and AMD64 offline bundles ship both KVM-free process isolation and Firecracker microVMs with remote system disks. Apple Silicon also has a native offline bundle. Native tasks include per-task Python environments, Node.js, and optional filesystem or S3 workspace snapshots. A user's sessions can publish and sync project files with file-level conflict detection while keeping their installed dependencies private. [Sandbox setup and MCP integration](sandbox/README.md)

For multi-user deployments, the same sandbox binary runs the control service and Linux/KVM workers. Sessions and short jobs share a tenant-scoped HTTPS and MCP entry point. [Multi-node deployment](sandbox/README.md#cluster)

## Highlights

- **Isolation** — PID / UTS / mount / network namespaces via a `/proc/self/exe`
  re-exec bootstrap; `pivot_root` into an overlayfs rootfs.
- **Images** — pull any OCI image (`go-containerregistry`), content-addressed,
  multi-layer overlay store shared across images; local tar import.
- **Resource limits** — cgroup v2 `--memory` / `--cpu` with controller
  delegation.
- **Lifecycle** — `run` / `ps` / `inspect` / `logs` / `stop` / `rm` / `exec`,
  detached (`-d`) containers with persisted state.
- **Networking** — bridge + veth + NAT, `-p host:container` port mapping,
  `--network none`.
- **Volumes** — named volumes and host bind mounts (`-v`).
- **CI pipelines** — YAML-defined stages run as containers over a shared
  workspace, host source copy-in, per-stage logs, configurable shell.
- **Private registries** — `login` / `logout`, credential resolution by flag /
  env / config file.
- **Nested** — `run --privileged` mounts cgroup2 inside the container so a
  *likedocker inside a container* (or Docker) can itself run containers.

## How it works

likedocker re-execs its own binary (`/proc/self/exe __init`) with new namespace
clone flags; the child sets up the container (hostname, mount propagation,
volume binds, `pivot_root`, `/proc` + `/sys`, `/dev` nodes, DNS), waits on a
sync pipe until the parent has placed it in a cgroup and configured networking,
then `exec`s the user command as PID 1. Images are stored content-addressed
under `/var/lib/likedocker/layers/sha256/<diffID>/` and composed with overlayfs;
networking uses `vishvananda/netlink` plus `iptables` for NAT.

## Requirements

- **Go 1.22+** for native builds and portable tests on macOS or Linux
- **Linux with cgroup v2** and **root** for container operations (namespaces, mounts, cgroups, iptables)

State lives under `/var/lib/likedocker` (images, layers, containers, volumes,
pipeline runs).

## Build

```sh
mkdir -p bin/native
go build -o bin/native/likedocker .
./bin/native/likedocker --help
go test ./...
```

To cross-compile a static binary for an ARM64 Linux host, use the command below. Choose `GOARCH=amd64` for an x86-64 host.

```sh
mkdir -p bin/linux-arm64
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/linux-arm64/likedocker .
```

The examples below use `./likedocker` on the Linux host that owns the container state. On that host, build it with `go build -o likedocker .` or copy in the matching Linux binary. From macOS, use SSH to reach the host or open a local Lima Linux VM. Mac builds, portable tests, CLI help and shell completion run locally.

## Quick start

```sh
sudo ./likedocker pull alpine:latest
sudo ./likedocker run --image alpine:latest -- echo hello
sudo ./likedocker run -d --name web --memory 128m --image nginx:latest -p 8080:80
sudo ./likedocker ps
sudo ./likedocker logs web
sudo ./likedocker stop web && sudo ./likedocker rm web
```

## Commands

| Command | Purpose |
|---------|---------|
| `run` | Run a command (or an image's entrypoint) in new namespaces |
| `ps` / `inspect` / `logs` | List containers / show JSON / show output |
| `stop` / `rm` / `exec` | Stop / remove / exec into a container |
| `pull` / `images` / `rmi` | Pull an OCI image / list / remove |
| `image import` | Import a rootfs tar as an image |
| `image prune` | Remove layers not referenced by any image |
| `login` / `logout` | Manage registry credentials |
| `volume create/ls/rm` | Manage named volumes |
| `pipeline run` | Run a CI pipeline from YAML |
| `pipeline ls` / `inspect` / `logs` | List runs / show a run / read stage logs |

Common `run` flags: `--image`, `--memory`, `--cpu`, `--name`, `-d/--detach`,
`--network bridge|none`, `-p host:container`, `-v name:/path` or
`-v /host:/path`, `--privileged`, `--hostname`.

## CI pipelines

A pipeline is YAML: ordered stages, each run in a container, sharing one
`workspace`. Host source is copied in via `context:`; the pipeline stops on the
first failing stage; per-stage output is streamed live **and** saved.

```yaml
image: golang:alpine        # default stage image
workdir: /workspace
shell: /bin/sh
context: .                  # host dir copied into the workspace (relative to this file)
stages:
  - name: build
    steps:
      - cd app && go build -o /workspace/app-bin .
  - name: test
    steps:
      - cd app && go test ./...
  - name: image             # kaniko builds an OCI image, no daemon
    image: gcr.io/kaniko-project/executor:debug
    shell: /busybox/sh
    steps:
      - /kaniko/executor --context=/workspace --dockerfile=/workspace/Dockerfile --no-push --tarPath=/workspace/image.tar
```

```sh
sudo ./likedocker pipeline run examples/go-ci/pipeline.yaml
sudo ./likedocker pipeline ls                       # newest first
sudo ./likedocker pipeline inspect <run-id>         # JSON with per-stage log paths
sudo ./likedocker pipeline logs <run-id> [stage]    # saved per-stage logs
```

Ready-to-run examples (build + test + image) for multiple ecosystems:
[`examples/go-ci`](examples/go-ci), [`examples/python-ci`](examples/python-ci),
[`examples/node-ci`](examples/node-ci), [`examples/java-ci`](examples/java-ci).
Each builds an image that `docker load && docker run` confirms runnable.

Notes:
- The run's `workspace` is deleted on completion by default (keeping only
  `run.json` and `logs/`); pass `--keep-workspace` to retain build artifacts.
- kaniko pulls non-`scratch` base images from a registry, so forward your proxy
  if needed: `sudo HTTPS_PROXY=... ./likedocker pipeline run ...`.

## Private registries

```sh
sudo ./likedocker login harbor.example.com            # prompts user/password
sudo ./likedocker login harbor.example.com -u robot -p TOKEN
sudo ./likedocker pull harbor.example.com/team/app:v1
```

Credentials are stored at `~/.likedocker/config.json` (base64, `0600`).
Resolution order: `--username/--password` flags > env
(`LIKEDOCKER_REGISTRY_USER` / `LIKEDOCKER_REGISTRY_PASS`) > config file >
anonymous. The login registry key must match the ref's registry host (Docker Hub
is `index.docker.io`). Run `login` and `pull` under the same user (e.g. both with
`sudo`) so they share the same `$HOME`/config.

## Nested likedocker (`run --privileged`)

likedocker containers run as root with full capabilities, so a likedocker
container can host another. The only missing piece for an image-based container
is a writable cgroup2: `run --privileged` mounts `cgroup2` at `/sys/fs/cgroup`
inside the container, letting an inner likedocker create cgroups (so the inner
`--memory`/`--cpu` work).

It also runs inside a standard container engine. Build an image and run a
pipeline inside Docker:

```dockerfile
# Dockerfile
FROM alpine:latest
RUN apk add --no-cache iptables util-linux   # likedocker shells out to iptables/nsenter
COPY likedocker /usr/local/bin/likedocker
ENTRYPOINT ["/usr/local/bin/likedocker"]
```

```sh
CGO_ENABLED=0 GOOS=linux go build -o likedocker .
docker build -t likedocker:latest .
docker run --rm --privileged \
  -v /var/lib/likedocker:/var/lib/likedocker \
  -v "$PWD":/work -w /work \
  likedocker:latest pipeline run examples/go-ci/pipeline.yaml
```

Validated against likedocker-in-likedocker, containerd/nerdctl, and Docker.

## Project layout

```
cmd/                 cobra commands (run, pull, pipeline, …)
internal/runtime/    re-exec bootstrap, namespaces, pivot_root, /dev, cgroup mount
internal/image/      content-addressed store, tar import, overlayfs
internal/registry/   OCI pull (go-containerregistry)
internal/auth/       registry credentials
internal/cgroups/    cgroup v2 manager
internal/network/    bridge / veth / NAT
internal/volume/     named & bind volumes
internal/state/      container persistence + reconcile
internal/pipeline/   YAML parser + executor + run records
examples/            go / python / node / java CI examples
docs/superpowers/    per-milestone specs and plans
```

## Milestones

| | Feature |
|---|---|
| M1 | Skeleton, cobra CLI, re-exec bootstrap, PID/UTS/MNT namespaces |
| M2 | rootfs: tar import + overlayfs + pivot_root |
| M3 | cgroup v2 `--memory` / `--cpu` |
| M4 | State persistence + `ps`/`inspect`/`logs`/`stop`/`rm`/`exec`, detached `-d` |
| M5 | Networking: bridge + veth + NAT + port mapping |
| M6 | Volumes: named + host bind (`-v`) |
| M7 | Pipeline: YAML parser + executor |
| M8 | Registry pull: OCI, multi-layer overlay, content-addressed store |
| M9 | Apply OCI image config (Env/Entrypoint/Cmd/WorkingDir), `/dev`, DNS, pipeline shell |
| M10 | Pipeline context copy-in, pure-entrypoint `run`, `image prune` (layer GC) |
| M11 | Pipeline per-stage logs (`pipeline ls`/`inspect`/`logs`) |
| M12 | `run --privileged`: in-container cgroup2 for nested likedocker |

## Limitations

likedocker is a learning project, **not a production runtime**:

- No user namespaces, seccomp, or capability dropping — containers run as real
  root with full capabilities.
- No cgroup-namespace isolation for nested cgroups yet.
- `pull` has no `--skip-tls-verify`; tar extraction uses a lexical (not
  `openat2`) traversal guard.
- PID-based lifecycle (no daemon); assumes cgroup v2 and a Linux host.

## License

No license file yet — treat as "all rights reserved" until one is added, or open
an issue/PR to add one (e.g. MIT) if you'd like to reuse it.
