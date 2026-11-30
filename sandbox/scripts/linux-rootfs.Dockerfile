# Multi-architecture Debian base. Debian's archive signatures authenticate the tool packages.
FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e
RUN apt-get -o Acquire::Retries=3 update \
 && DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=3 install -y --no-install-recommends \
      bash bubblewrap ca-certificates coreutils curl e2fsprogs fuse3 git iproute2 \
      nfs-common nodejs npm python3 python3-venv systemd-sysv udev \
 && apt-get clean && rm -rf /var/lib/apt/lists/*
