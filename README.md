# likedocker

A from-scratch container runtime in Go: Linux namespaces, overlayfs rootfs,
cgroup v2 limits, bridge networking, volumes, OCI registry pull, and a small CI
pipeline engine. Built milestone-by-milestone (M1–M10).

## Requirements

- Linux with cgroup v2 (`/sys/fs/cgroup/cgroup.controllers` present).
- Root privileges (namespaces, mounts, cgroups, iptables).
- Go 1.22+ to build.

State lives under `/var/lib/likedocker` (images, layers, containers, volumes,
pipeline runs).

## Build

```sh
go build -o likedocker .
```

Most operations need root, e.g. `sudo ./likedocker run ...`.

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

Run flags of note: `--image`, `--memory`, `--cpu`, `--name`, `-d/--detach`,
`--network bridge|none`, `-p host:container`, `-v name:/path` or `-v /host:/path`,
`--privileged` (see below).

## Quick start

```sh
sudo ./likedocker pull alpine:latest
sudo ./likedocker run --image alpine:latest -- echo hello
sudo ./likedocker ps -a
```

---

## M10 features

### 1. Pipeline source context (copy-in)

A pipeline's stages share a `workspace` directory. With `context:`, host source
is copied into that workspace before any stage runs, so stages can build real
code instead of an empty directory.

```yaml
# pipeline.yaml
image: golang:alpine
workdir: /workspace
context: .        # host dir copied into the workspace (relative to THIS yaml file)
stages:
  - name: build
    steps:
      - cd app && go build -o /workspace/app-bin .
```

```sh
# context: in the yaml is relative to the yaml file's directory
sudo ./likedocker pipeline run examples/go-ci/pipeline.yaml

# --context overrides the yaml value; relative paths also resolve
# against the yaml file's directory (not the shell's cwd)
sudo ./likedocker pipeline run examples/go-ci/pipeline.yaml --context /path/to/src
```

Semantics:

- **Copy-in, not bind:** stage changes do **not** write back to the host source.
- Build artifacts stay in the run's workspace at
  `/var/lib/likedocker/pipelines/<run-id>/workspace/`.
- The whole context directory is copied recursively (no ignore filter), so point
  it at a clean source tree.

A complete example (Go build + test + kaniko image build) lives in
[`examples/go-ci/`](examples/go-ci/).

### 2. Run an image's entrypoint with no command

`run` no longer requires a command. With `--image`, an empty command falls back
to the image's `ENTRYPOINT` + `CMD`.

```sh
# Runs the image's entrypoint/cmd
sudo ./likedocker run --image nginx:latest

# Still works: explicit command overrides the image default
sudo ./likedocker run --image alpine:latest -- echo hi
```

Errors are explicit:

- No command **and** no `--image`:
  `no command given and no --image to take an entrypoint from`
- Image has no entrypoint and no cmd:
  `no command to run: image "<ref>" has no entrypoint or cmd; specify a command`

### 3. Reclaim unreferenced layers (`image prune`)

Image layers are content-addressed and shared across images under
`/var/lib/likedocker/layers/sha256/`. `rmi` removes an image record but leaves
its layers on disk (they may be shared). `image prune` deletes layers that no
image references anymore.

```sh
sudo ./likedocker rmi some/old-image:tag
sudo ./likedocker image prune
# Removed 3 layer(s), reclaimed 145.2 MB
```

`prune` only deletes orphans — layers still referenced by any image are kept.

---

## M12: nested likedocker (`run --privileged`)

likedocker containers already run as root with full capabilities, so a likedocker
container can host another likedocker. The one missing piece for an image-based
container is a writable `cgroup2`: `run --privileged` mounts `cgroup2` at
`/sys/fs/cgroup` inside the container, letting an inner likedocker create cgroups
(so the inner `--memory`/`--cpu` work).

```sh
# inner run uses --memory, which needs cgroup2 mounted by --privileged on the outer
sudo ./likedocker run --image likedocker:dev --privileged -- \
  likedocker run --memory 32m -- echo hello-from-nested
```

Notes:

- Without `--privileged`, the inner cgroup creation fails (`/sys/fs/cgroup` has no
  cgroup2). Networking, overlay, and non-cgroup runs nest without the flag.
- The inner `likedocker` binary baked into the image must match the image's libc —
  build it statically (`CGO_ENABLED=0 go build`) to run in a musl rootfs like Alpine.
- **Security:** `--privileged` mounts a fresh `cgroup2` view of the host's unified
  hierarchy read-write (no cgroup namespace), so the container can manipulate host
  cgroups. Default is off.
- The inner's cgroups are siblings in the shared host cgroup tree (no cgroup
  namespace isolation yet).
- `--privileged` targets image-based containers. With a host-rootfs container on a
  cgroup-v2 host the cgroup2 mount is already inherited (the flag is a no-op there).
