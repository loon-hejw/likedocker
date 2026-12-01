# Runtime image for likedocker. The binary is built statically on the host
# (CGO_ENABLED=0) and copied in, so this image just needs a minimal base plus
# iptables — likedocker shells out to iptables for container/pipeline bridge
# NAT. util-linux provides nsenter (used by `likedocker exec`).
#
# Build:
#   CGO_ENABLED=0 GOOS=linux go build -o likedocker .
#   docker build -t likedocker:latest .
#
# Run a nested likedocker (needs --privileged so cgroup2 is mounted):
#   docker run --rm --privileged likedocker:latest run --image alpine:latest -- echo hi
FROM alpine:latest

RUN apk add --no-cache iptables util-linux

COPY likedocker /usr/local/bin/likedocker
COPY LICENSE /usr/share/licenses/likedocker/LICENSE

ENTRYPOINT ["/usr/local/bin/likedocker"]
