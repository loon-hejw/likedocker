# go-ci example

A complete CI pipeline for a Go app, run entirely by likedocker: **build → test →
container image build** as ordered stages sharing one workspace. The image stage
uses [kaniko](https://github.com/GoogleContainerTools/kaniko) to build an OCI
image with no Docker daemon.

This example exercises the M9 runtime/pipeline features:

- **image ENV/PATH** — the `build`/`test` stages call `go` directly (no full
  path); the image stage's `ls` works too, because likedocker now applies the
  image's configured `PATH`.
- **/dev nodes** — `go build` needs `/dev/null`; likedocker now creates the
  standard device nodes in every container.
- **DNS** — likedocker writes `/etc/resolv.conf` + `/etc/hosts`, so stages can
  resolve hostnames (needed for pushing to a real registry).
- **per-stage shell** — kaniko's image has no `/bin/sh`, so the `image` stage
  sets `shell: /busybox/sh` (busybox shipped in kaniko's `:debug` image).

## Files

| File | Purpose |
|------|---------|
| `app/` | the Go module (`main.go`, `main_test.go`, `go.mod`) — no external deps |
| `Dockerfile` | `FROM scratch` + the static binary; minimal final image |
| `pipeline.yaml` | the 4-stage pipeline |

## Run (build only, no registry needed)

```sh
# In the Lima VM, from the repo root. Pull the toolchain + kaniko images first
# (add HTTPS_PROXY=... before the command if your registry access needs a proxy):
sudo likedocker pull golang:alpine
sudo likedocker pull gcr.io/kaniko-project/executor:debug

sudo likedocker pipeline run examples/go-ci/pipeline.yaml
```

Expected: all four stages pass and the final stage writes
`/workspace/image.tar` (`--no-push`), ending with `pipeline <id>: success (4 stages)`.

## Push to a real registry

The committed pipeline builds with `--no-push` so it needs no credentials. To
actually push, change the `image` stage in `pipeline.yaml`:

1. **Add a credentials file** to the workspace and point kaniko at it. Add steps
   to the `scaffold` stage that write `.docker/config.json` (replace `USER`/`TOKEN`;
   for Docker Hub the registry key is `https://index.docker.io/v1/`, for others
   use the registry host, e.g. `registry.example.com`). Do **not** commit real
   credentials.

2. **Tell the image stage where the config is, and push** by setting `env:` and
   swapping `--no-push --tarPath=...` for `--destination`:

   ```yaml
     - name: image
       image: gcr.io/kaniko-project/executor:debug
       shell: /busybox/sh
       env:
         DOCKER_CONFIG: /workspace/.docker
       steps:
         - >-
           /kaniko/executor --context=/workspace --dockerfile=/workspace/Dockerfile
           --destination=<your-registry>/<your-project>/app:v1
           --skip-tls-verify
   ```

   - `--skip-tls-verify` is needed only for registries with a self-signed /
     internal CA cert; drop it for public registries with valid certs.
   - If registry access requires a proxy, run the pipeline with it set —
     likedocker forwards `HTTPS_PROXY`/`HTTP_PROXY`/`NO_PROXY` into every stage:

     ```sh
     sudo HTTPS_PROXY=http://<proxy-host>:<port> likedocker pipeline run examples/go-ci/pipeline.yaml
     ```

## Note: why the `scaffold` stage base64-decodes the source

likedocker's pipeline workspace starts empty and there is not yet a way to mount
host source into it, so the `scaffold` stage seeds the source by base64-decoding
it inline. The decoded files are byte-for-byte identical to `app/` and
`Dockerfile` in this directory (kept here as the readable source of truth). A
real `context:`/source-mount is a planned follow-up.
