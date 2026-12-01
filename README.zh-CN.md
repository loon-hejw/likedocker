# likedocker

[English](README.md) · **中文**

一个用 Go 从零实现的容器运行时 —— Linux 命名空间、overlayfs 根文件系统、
cgroup v2 资源限制、桥接网络、卷、OCI 镜像拉取、一个小型 CI 流水线引擎,以及
嵌套运行。按十二个里程碑(M1–M12)逐步构建,目的是讲清楚"容器到底是怎么跑起来
的",运行时**不依赖 Docker 或 containerd**。

> 定位是教学,但能干真活:它能拉取并运行真实的 OCI 镜像(Alpine、golang、
> kaniko 等),用流水线构建容器镜像,甚至能跑在 **Docker 里面**。

大模型工具、脚本和 MCP 配置统一使用 `likedocker sandbox` 管理沙箱。Linux ARM64 和 AMD64 离线包同时提供免 KVM 的原生进程沙箱和使用远程系统盘的 Firecracker 微虚拟机。Apple Silicon Mac 也提供原生离线包。原生任务自带 Python 虚拟环境和 Node.js，支持文件系统或 S3 工作区快照。同一用户的多个会话还可以按项目保存和同步文件，发生写入冲突时保留各自的草稿。[沙箱运行、存储与 MCP 接入](sandbox/README.md)

用 `--policy policy.yaml` 给沙箱和 Pipeline 限制出口域名、绑定宿主凭据并设置命令和资源上限。[策略字段与凭据配置](sandbox/POLICY.md)

通过 `likedocker sandbox --driver container|microvm|native` 选择后端。Linux 的容器和 Firecracker 均可运行 OCI 镜像，macOS 使用 Seatbelt 离线包。Pipeline 支持本机执行和 HTTPS 远程调度，两者均保留阶段间工作区、实时日志和退出码。

```sh
likedocker sandbox run --driver container --image alpine:latest -- cat /etc/alpine-release
likedocker pipeline run --driver native pipeline.yaml
likedocker pipeline run --driver container --server https://ci.example:8443 --ca ca.pem pipeline.yaml
```

远程执行从 `LIKEDOCKER_TOKEN` 读取凭证。Worker 上报可用驱动、镜像来源和存储 profile，无 KVM 的 Linux 节点也能承接容器任务。[Worker 配置与远程 Pipeline](sandbox/README.md#cluster)

## 特性一览

- **隔离** —— 通过 `/proc/self/exe` 自举 re-exec 实现 PID / UTS / mount / network
  命名空间;`pivot_root` 切到 overlayfs 根文件系统。
- **镜像** —— 拉取任意 OCI 镜像(`go-containerregistry`),内容寻址、多层 overlay
  存储跨镜像共享;支持本地 tar 导入。
- **资源限制** —— cgroup v2 `--memory` / `--cpu`,带 controller 委派。
- **生命周期** —— `run` / `ps` / `inspect` / `logs` / `stop` / `rm` / `exec`,
  支持后台容器(`-d`)与状态持久化。
- **网络** —— bridge + veth + NAT,`-p host:container` 端口映射,`--network none`。
- **卷** —— 命名卷与宿主 bind 挂载(`-v`)。
- **CI 流水线** —— YAML 定义的 stage 各自跑在容器里、共享一个 workspace,宿主源码
  copy-in,每个 stage 日志落盘,shell 可配置。
- **私有仓库** —— `login` / `logout`,凭据按 flag / 环境变量 / 配置文件优先级解析。
- **嵌套** —— `run --privileged` 在容器内挂载 cgroup2,使"容器(或 Docker)里的
  likedocker"自己也能跑容器。

## 工作原理

likedocker 用新的命名空间 clone flags 重新执行自己的二进制(`/proc/self/exe __init`);
子进程完成容器搭建(主机名、挂载传播、卷 bind、`pivot_root`、`/proc` + `/sys`、
`/dev` 节点、DNS),阻塞在一个同步管道上,直到父进程把它放进 cgroup 并配好网络,然后
以 PID 1 `exec` 用户命令。镜像内容寻址存放在
`/var/lib/likedocker/layers/sha256/<diffID>/` 并用 overlayfs 组合;网络用
`vishvananda/netlink` 加 `iptables` 做 NAT。

## 环境要求

- 在 macOS 和 Linux 上原生构建、运行通用测试需要 **Go 1.25+**。
- 运行常驻容器需要支持 **cgroup v2** 的 **Linux** 主机，以及管理命名空间、挂载和 iptables 的 **root** 权限。

Linux 将镜像、容器、卷和 Pipeline 记录存放在 `/var/lib/likedocker`。macOS 镜像命令使用 `~/Library/Application Support/likedocker`。两端的 Registry 凭据均位于 `~/.likedocker/config.json`。

## 构建

```sh
make build-native
./bin/native/likedocker --help
go test ./...
```

从 Mac 为 ARM64 Linux 主机构建静态二进制可执行以下命令。目标为 x86-64 时使用 `GOARCH=amd64` 和对应的输出目录。

```sh
make build-linux GOARCH=arm64
```

以下示例在保存容器状态的 Linux 主机上执行 `./likedocker`。可在该主机运行 `go build -o likedocker .`，也可以把对应架构的 Linux 产物复制过去。Mac 可以通过 SSH 连接该主机，也可以使用本地 Lima Linux 虚拟机。原生编译、通用测试、命令帮助和 Shell 补全都可直接在 Mac 上运行。

## 快速开始

```sh
sudo ./likedocker pull alpine:latest
sudo ./likedocker run --image alpine:latest -- echo hello
sudo ./likedocker pull python:3-alpine
sudo ./likedocker run -d --name web --memory 128m --image python:3-alpine -p 8080:8080 -- python -m http.server 8080 --directory /tmp
sudo ./likedocker ps
sudo ./likedocker logs web
sudo ./likedocker stop web && sudo ./likedocker rm web
```

## 命令

| 命令 | 用途 |
|---------|---------|
| `run` | 在新命名空间里运行命令(或镜像的 entrypoint) |
| `ps` / `inspect` / `logs` | 列出容器 / 看 JSON / 看输出 |
| `stop` / `rm` / `exec` | 停止 / 删除 / 进入容器 |
| `pull` / `images` / `rmi` | 拉取 OCI 镜像 / 列表 / 删除 |
| `image import` | 把 rootfs tar 导入为镜像 |
| `image prune` | 回收未使用的 OCI 层、rootfs 目录和 ext4 缓存 |
| `login` / `logout` | 管理仓库凭据 |
| `volume create/ls/rm` | 管理命名卷 |
| `sandbox` | 创建、启停和检查会话，运行短作业，通过 MCP 访问工作区 |
| `server` / `worker` | 启动集群控制面或提供本机可用的隔离驱动 |
| `pipeline run` | 运行 YAML 定义的 CI 流水线 |
| `pipeline ls` / `inspect` / `logs` | 列出/查看 run、读取 stage 日志 |

沙箱会话、短作业和 Pipeline 默认使用 `none`。需要公网 HTTP(S) 时显式传入 `--network egress`。常驻容器默认使用 `bridge`，可发布端口。

常用 `run` flag:`--image`、`--memory`、`--cpu`、`--name`、`-d/--detach`、
`--network bridge|none|egress`、`-p host:container`、`-v name:/path` 或
`-v /host:/path`、`--privileged`、`--hostname`。

拉取和运行镜像支持带端口的仓库地址、标签和 SHA-256 摘要。`rmi` 接受相同的引用格式。再次拉取时会复用已缓存的镜像层。

## CI 流水线

流水线按 YAML 中的顺序执行阶段。所选驱动运行命令，`context:` 指定的源码进入共享工作区。每个阶段的日志实时输出并保存，第一个失败的阶段会终止本次运行。

```yaml
image: golang:alpine        # stage 默认镜像
workdir: /workspace
shell: /bin/sh
context: .                  # 复制进 workspace 的宿主目录(相对本文件)
stages:
  - name: build
    steps:
      - cd app && go build -o /workspace/app-bin .
  - name: test
    steps:
      - cd app && go test ./...
  - name: image             # 用 kaniko 构建 OCI 镜像,无需 daemon
    image: gcr.io/kaniko-project/executor:debug
    shell: /busybox/sh
    steps:
      - /kaniko/executor --context=/workspace --dockerfile=/workspace/Dockerfile --no-push --tarPath=/workspace/image.tar
```

```sh
sudo ./likedocker pipeline run examples/go-ci/pipeline.yaml
sudo ./likedocker pipeline ls                       # 新到旧
sudo ./likedocker pipeline inspect <run-id>         # JSON,含每 stage 日志路径
sudo ./likedocker pipeline logs <run-id> [stage]    # 落盘的 stage 日志
```

开箱即用的多语言示例(build + test + image):
[`examples/go-ci`](examples/go-ci)、[`examples/python-ci`](examples/python-ci)、
[`examples/node-ci`](examples/node-ci)、[`examples/java-ci`](examples/java-ci)。
每个都会构建出可被 `docker load && docker run` 验证可运行的镜像。

说明:
- run 的 `workspace` 默认在结束后删除(只保留 `run.json` 和 `logs/`);加
  `--keep-workspace` 可保留构建产物。

需要下载依赖的阶段使用 `--network egress`。宿主代理变量只在调用方生效。

## 私有仓库

```sh
sudo ./likedocker login harbor.example.com            # 交互式输入用户名/密码
sudo ./likedocker login harbor.example.com -u robot -p TOKEN
sudo ./likedocker pull harbor.example.com/team/app:v1
```

凭据存在 `~/.likedocker/config.json`(base64,`0600`)。解析优先级:
`--username/--password` flag > 环境变量(`LIKEDOCKER_REGISTRY_USER` /
`LIKEDOCKER_REGISTRY_PASS`)> 配置文件 > 匿名。login 的 registry key 必须和 ref 里
的仓库主机一致(Docker Hub 是 `index.docker.io`)。`login` 和 `pull` 要用同一个用户
跑(比如都加 `sudo`),否则 `$HOME`/配置文件对不上。

## 嵌套 likedocker(`run --privileged`)

新建常驻容器的业务进程使用独立的用户和 IPC 命名空间。容器内 UID 0 映射到宿主 UID 65534，默认启用 seccomp 白名单、能力清零、`no_new_privs` 和每容器 512 个线程或进程的上限。`likedocker exec` 沿用同一身份和 cgroup。新建命名卷的属主匹配业务进程，宿主绑定目录遵循原有文件权限。

本地可信操作可以显式使用 `run --privileged` 访问宿主根文件系统或运行嵌套 likedocker。嵌套容器可以通过 `/sys/fs/cgroup` 分配 CPU 和内存配额。下面的示例在 Docker 内构建并运行 Pipeline。

```dockerfile
# Dockerfile
FROM alpine:latest
RUN apk add --no-cache iptables util-linux   # likedocker 会调用 iptables/nsenter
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

已在 likedocker 套 likedocker、containerd/nerdctl、以及 Docker 三种引擎里验证通过。

## 项目结构

```
cmd/                 likedocker、likedocker-guest、likedocker-proxy 入口
internal/cli/        Cobra 命令及平台检查
internal/driver/     驱动契约和 container、microvm、native 后端
internal/sandbox/session/   会话生命周期与快照恢复
internal/runtime/    Linux 常驻容器的命名空间和挂载
internal/core/       持久化、文件树、进程和并发工具
internal/image/      OCI 分层、rootfs 缓存和 ext4 物化
internal/pipeline/   阶段执行、日志和运行记录
internal/cluster/    调度、Worker 和远程 Pipeline
internal/rpc/        工具调用和阶段传输
internal/tools/      MCP 服务
internal/workspace/  工作区合并
internal/snapshot/   目录和 S3 存储
sandbox/             发行脚本和端到端验证
tests/               依赖门禁与跨驱动契约测试
```

## 里程碑

| | 内容 |
|---|---|
| M1 | 骨架、cobra CLI、re-exec 自举、PID/UTS/MNT 命名空间 |
| M2 | rootfs:tar 导入 + overlayfs + pivot_root |
| M3 | cgroup v2 `--memory` / `--cpu` |
| M4 | 状态持久化 + `ps`/`inspect`/`logs`/`stop`/`rm`/`exec`、后台 `-d` |
| M5 | 网络:bridge + veth + NAT + 端口映射 |
| M6 | 卷:命名卷 + 宿主 bind(`-v`) |
| M7 | 流水线:YAML 解析 + 执行器 |
| M8 | 镜像拉取:OCI、多层 overlay、内容寻址存储 |
| M9 | 应用 OCI 镜像 config(Env/Entrypoint/Cmd/WorkingDir)、`/dev`、DNS、流水线 shell |
| M10 | 流水线 context copy-in、纯 entrypoint `run`、`image prune`(层 GC) |
| M11 | 流水线 per-stage 日志(`pipeline ls`/`inspect`/`logs`) |
| M12 | `run --privileged`:容器内 cgroup2,支持嵌套 likedocker |

## 局限

Linux 常驻容器依赖宿主 root、cgroup v2 和内核挂载能力。`--privileged` 可用于嵌套运行，适用于可信工作负载。Linux 容器沙箱通过用户命名空间、seccomp 和能力清零限制用户进程，使用资源配额需要 cgroup 委派。Firecracker 要求 KVM。macOS Seatbelt 与宿主共享内核，使用离线运行包，只接受工作区内的工作目录。

## 许可

暂无 LICENSE 文件 —— 在添加之前请视为"保留所有权利"。如果你想复用,欢迎提
issue/PR 加一个(例如 MIT)。
