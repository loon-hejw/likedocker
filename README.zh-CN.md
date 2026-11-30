# likedocker

[English](README.md) · **中文**

一个用 Go 从零实现的容器运行时 —— Linux 命名空间、overlayfs 根文件系统、
cgroup v2 资源限制、桥接网络、卷、OCI 镜像拉取、一个小型 CI 流水线引擎,以及
嵌套运行。按十二个里程碑(M1–M12)逐步构建,目的是讲清楚"容器到底是怎么跑起来
的",运行时**不依赖 Docker 或 containerd**。

> 定位是教学,但能干真活:它能拉取并运行真实的 OCI 镜像(Alpine、golang、
> kaniko 等),用流水线构建容器镜像,甚至能跑在 **Docker 里面**。

大模型工具使用独立的 `likedocker-sandbox` 命令。Linux ARM64 和 AMD64 离线包同时提供免 KVM 的原生进程沙箱和使用远程系统盘的 Firecracker 微虚拟机。Apple Silicon Mac 也提供原生离线包。原生任务自带 Python 虚拟环境和 Node.js，支持文件系统或 S3 工作区快照。同一用户的多个会话还可以按项目保存和同步文件，发生写入冲突时保留各自的草稿。[沙箱运行、存储与 MCP 接入](sandbox/README.md)

企业部署可使用统一 HTTPS 和 MCP 入口，在多个 Linux/KVM 节点上运行按租户隔离的会话和短作业。[多节点沙箱部署](sandbox/README.md#cluster)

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

- 在 macOS 和 Linux 上原生构建、运行通用测试需要 **Go 1.22+**。
- 运行容器需要支持 **cgroup v2** 的 **Linux** 主机，以及管理命名空间、挂载和 iptables 的 **root** 权限。

状态数据在 `/var/lib/likedocker`(images / layers / containers / volumes /
pipelines)。

## 构建

```sh
mkdir -p bin/native
go build -o bin/native/likedocker .
./bin/native/likedocker --help
go test ./...
```

从 Mac 为 ARM64 Linux 主机构建静态二进制可执行以下命令。目标为 x86-64 时使用 `GOARCH=amd64` 和对应的输出目录。

```sh
mkdir -p bin/linux-arm64
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/linux-arm64/likedocker .
```

以下示例在保存容器状态的 Linux 主机上执行 `./likedocker`。可在该主机运行 `go build -o likedocker .`，也可以把对应架构的 Linux 产物复制过去。Mac 可以通过 SSH 连接该主机，也可以使用本地 Lima Linux 虚拟机。原生编译、通用测试、命令帮助和 Shell 补全都可直接在 Mac 上运行。

## 快速开始

```sh
sudo ./likedocker pull alpine:latest
sudo ./likedocker run --image alpine:latest -- echo hello
sudo ./likedocker run -d --name web --memory 128m --image nginx:latest -p 8080:80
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
| `image prune` | 删除无任何镜像引用的层 |
| `login` / `logout` | 管理仓库凭据 |
| `volume create/ls/rm` | 管理命名卷 |
| `pipeline run` | 运行 YAML 定义的 CI 流水线 |
| `pipeline ls` / `inspect` / `logs` | 列出/查看 run、读取 stage 日志 |

常用 `run` flag:`--image`、`--memory`、`--cpu`、`--name`、`-d/--detach`、
`--network bridge|none`、`-p host:container`、`-v name:/path` 或
`-v /host:/path`、`--privileged`、`--hostname`。

## CI 流水线

流水线是 YAML:有序的 stage,每个跑在容器里,共享一个 `workspace`。宿主源码通过
`context:` 复制进去;某个 stage 失败即终止;每个 stage 的输出实时打印**并**落盘保存。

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
- kaniko 构建非 `scratch` 基础镜像时要从仓库拉 base,需要时转发代理:
  `sudo HTTPS_PROXY=... ./likedocker pipeline run ...`。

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

likedocker 容器以 root + 全 capability 运行,所以一个 likedocker 容器可以承载另一个。
对镜像态容器唯一缺的是可写的 cgroup2:`run --privileged` 在容器内把 `cgroup2` 挂到
`/sys/fs/cgroup`,内层 likedocker 就能建 cgroup(于是内层 `--memory`/`--cpu` 生效)。

它也能跑在标准容器引擎里。把 likedocker 打成镜像,在 Docker 里跑流水线:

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
cmd/                 cobra 命令(run、pull、pipeline …)
internal/runtime/    re-exec 自举、命名空间、pivot_root、/dev、cgroup 挂载
internal/image/      内容寻址存储、tar 导入、overlayfs
internal/registry/   OCI 拉取(go-containerregistry)
internal/auth/       仓库凭据
internal/cgroups/    cgroup v2 管理
internal/network/    bridge / veth / NAT
internal/volume/     命名卷与 bind 卷
internal/state/      容器持久化 + 状态对账
internal/pipeline/   YAML 解析 + 执行器 + run 记录
examples/            go / python / node / java CI 示例
docs/superpowers/    各里程碑的 spec 与 plan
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

likedocker 是学习项目,**不是生产级运行时**:

- 没有 user namespace、seccomp、capability 收紧 —— 容器以真 root + 全 capability 运行。
- 嵌套 cgroup 暂无 cgroup namespace 隔离。
- `pull` 没有 `--skip-tls-verify`;tar 解包用的是词法(非 `openat2`)的目录穿越防护。
- 基于 PID 的生命周期(无 daemon);假设 cgroup v2 与 Linux 宿主。

## 许可

暂无 LICENSE 文件 —— 在添加之前请视为"保留所有权利"。如果你想复用,欢迎提
issue/PR 加一个(例如 MIT)。
