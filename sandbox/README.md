# likedocker-sandbox

`likedocker-sandbox` 为模型提供 `exec`、`read_file` 和 `write_file`。绑定共享工作区的任务还提供 `workspace_save` 和 `workspace_sync`。Linux 离线包同时提供 Firecracker 微虚拟机和免 KVM 的原生进程沙箱。Apple Silicon Mac 可使用原生离线包。各后端使用相同的终端和 MCP 工具，任务 ID 各自管理。

企业内网可以用同一二进制启动控制服务和多个 Linux/KVM Worker，按租户和用户分配会话与短作业。[部署、API 与容量试点](#cluster)

## Linux 离线发行包

在目标 Linux 主机选择与 CPU 匹配的 `likedocker-sandbox-linux-arm64.tar.gz` 或 `likedocker-sandbox-linux-amd64.tar.gz`，把归档和同名 `.sha256` 文件放在同一目录。下面以 ARM64 为例。发行包自带管理 CLI、客机服务、Firecracker、jailer、内核、ext4 模板、JuiceFS、磁盘工具、Bubblewrap 和 Debian 用户态工具。运行时可离线使用，目标机器免装 Go、Docker、Lima、Python 或 Node.js。

```sh
sha256sum -c likedocker-sandbox-linux-arm64.tar.gz.sha256
tar -xzf likedocker-sandbox-linux-arm64.tar.gz
cd likedocker-sandbox-linux-arm64
./likedocker-sandbox native doctor
id=$(./likedocker-sandbox native create)
./likedocker-sandbox native exec "$id" -- ls -A
./likedocker-sandbox native exec "$id" -- python -c 'import sys; print(sys.prefix)'
```

### 在多个 AI 会话之间保存项目文件

创建任务时用 `--workspace` 指定长期保留的项目。下面在 Linux 原生后端打开同一用户的两个会话。macOS 使用相同命令并省略 `native`。Firecracker 使用 `sudo likedocker-sandbox create --storage nfs` 加上相同的工作区参数，工具命令使用 `likedocker-sandbox`。

```sh
a=$(./likedocker-sandbox native create --workspace sales --tenant acme --owner alice)
b=$(./likedocker-sandbox native create --workspace sales --tenant acme --owner alice)
./likedocker-sandbox native exec "$a" -- sh -c 'echo draft > report.txt'
./likedocker-sandbox native workspace save "$a"
./likedocker-sandbox native workspace sync "$b"
./likedocker-sandbox native exec "$b" -- cat report.txt
```

- 新会话读取最新发布的版本。已有会话只在主动同步或保存时更新。Shell、Python、MCP 和 `put` 产生的项目文件参加同一次合并，包括二进制文件。每级目录中的 `.venv`、`node_modules`、`.git` 和 `__pycache__` 归各自会话。系统盘、home 和临时目录也各自独立。
- 保存和同步返回 JSON。不同文件自动合并，相同内容只保存一次。同一路径的不同修改或删除与修改相撞时，整批草稿留在本地。响应包含 `status: conflict`、冲突路径和最新 `revision`，CLI 退出码为 2。可以先复制草稿，再用 `workspace sync "$b" --revision REV --resolve report.txt` 采用共享版本。用 `workspace save "$b" --revision REV --resolve report.txt` 提交明确选择的本地版本。多条路径可重复传 `--resolve`。这期间有新提交时返回 `stale_revision`，重新同步查看冲突。MCP 的两个工具接收可选的 `revision` 和 `resolve` 路径数组，冲突也返回结构化结果。
- 本地模式默认使用 `local` 租户和宿主操作账号的 UID。企业应用应在鉴权后由可信管理进程提供 `--tenant` 和 `--owner`，并在允许连接任务前核对调用方归属。MCP 绑定到已创建的任务。各会话使用相同的存储配置、租户、用户和项目名才能共享文件。
- 原生后端用 `--storage PROFILE` 选择目录或 S3，默认使用发行目录下的本地存储。远程目录须支持跨客户端的 POSIX 文件锁及原子替换。直接使用 S3 时，服务须支持 `If-Match` 和 `If-None-Match` 条件写入。Firecracker 默认将项目版本保存在已经验证的 NFS 或 JuiceFS 挂载中。也可以在相应磁盘 profile 下配置 `workspace_storage`，其字段与原生目录或 S3 profile 相同。
- `workspace save` 发布项目文件。`stop` 和原生的 `sync ID` 保存该任务自己的运行环境与草稿。其他会话只能取得已发布的版本。原生任务从远程备份在新机器上恢复时，用 `start --storage PROFILE --workspace NAME --tenant TENANT --owner USER ID` 重新指定相同归属。删除任务后，发布过的工作区仍可用于创建新会话。

### 普通用户运行原生进程沙箱

`native` 使用 Linux 用户、挂载、PID、网络、IPC 和 UTS 命名空间，与宿主共享内核。运行用户需要发行目录的写权限，内核和主机策略须允许该用户创建用户命名空间。策略不可用时，`doctor` 和 `create` 会返回错误。任务内的 `/usr` 和系统配置来自离线包并只读，`/workspace`、`/home/sandbox` 和 `/tmp` 分属各任务。工具以任务内 UID 1000、零 capabilities 运行，默认命令搜索从 `/workspace/.venv/bin` 开始。[Bubblewrap 项目](https://github.com/containers/bubblewrap)

默认关闭外部网络。`native create --network public` 为任务提供经过地址检查的 HTTP(S) 代理。外部连接由管理进程发起，存储凭据留在宿主侧。命令超时或退出时，一起回收其 PID 命名空间内的子进程。该模式适用于进程级隔离，需要独立内核和 VM 资源配额时使用 Firecracker。

MCP 客户端将 `command` 设为解压目录中 CLI 的绝对路径，并传入 `["native", "mcp", "TASK_ID"]`。终端使用 `native exec ID -- COMMAND`。原生后端复用下文的目录或 S3 工作区快照配置，命令分别是 `native create --storage PROFILE`、`native sync ID`、`native stop ID` 和 `native start --storage PROFILE ID`。快照含 `.venv` 和项目内安装的工具。Linux 原生后端在不同安装目录中均使用相同的任务内路径。

### 在 KVM 节点离线安装 Firecracker

在有 `/dev/kvm` 和 cgroup v2 的 Linux 节点，以管理员身份从解压目录运行：

```sh
sudo bash ./scripts/install-runtime.sh --bundle .
sudo likedocker-sandbox firecracker doctor
```

安装脚本使用宿主的 Bash 和标准用户管理命令，注册 VMM 账号，安装包里的程序、内核和已经包含 Python 虚拟环境的 ext4 模板。版本化资源和配置样例在 `/opt/likedocker-sandbox/releases/`，已有的 `/etc/likedocker-sandbox/config.json` 会保留。按下文配置 NFSv4 或 S3/JuiceFS 的远程系统盘。NFS 方式可从解压目录调用随包的 `scripts/mount-storage.sh nfs`。S3/JuiceFS 方式需要现有的桶、元数据服务和宿主 FUSE 支持。

```sh
id=$(sudo likedocker-sandbox create --storage nfs)
likedocker-sandbox exec "$id" -- ls -A
likedocker-sandbox exec "$id" -- python -c 'import sys; print(sys.prefix)'
sudo likedocker-sandbox stop "$id"
```

原有 Linux 命令默认继续选择 Firecracker。`firecracker` 前缀也可显式选择它。缺少 KVM 时，管理命令会返回设备错误。原生任务和微虚拟机分别管理，切换后端需要显式选择。

### 维护者构建 Linux 发行包

从 `sandbox/` 运行 `make linux-release GOARCH=arm64` 或 `make linux-release GOARCH=amd64`。构建机需要 Go 1.25+、Python 3、Bash 和可以执行目标架构镜像的 Docker。构建时从锁定摘要的 Debian 基础镜像和签名软件源取得工具，按 `scripts/linux-assets.lock` 校验 Firecracker、内核和 JuiceFS。最终组装容器关闭网络。发行包内的 `runtime/sources.lock` 记录实际软件版本和客机程序摘要，归档与 SHA-256 文件输出到 `bin/`。

## 在 Apple Silicon Mac 运行

将发行包解压到当前用户可写的位置。CLI、Bash、GNU 文件工具、Python、pip、Node.js、npm、Git 和 curl 均随包提供。普通用户可以直接离线创建任务，免装 Lima、Docker、Linux 和 Homebrew。以下命令从发行包及校验文件所在目录执行。

```sh
shasum -a 256 -c likedocker-sandbox-darwin-arm64.tar.gz.sha256
tar -xzf likedocker-sandbox-darwin-arm64.tar.gz
cd likedocker-sandbox-darwin-arm64
./likedocker-sandbox doctor
id=$(./likedocker-sandbox create)
./likedocker-sandbox exec "$id" -- ls -A
./likedocker-sandbox exec "$id" -- python -c 'import sys; print(sys.prefix)'
./likedocker-sandbox exec "$id" -- bash -c 'printf "hello\n" > greeting.txt'
./likedocker-sandbox get "$id" greeting.txt ./result.txt
```

`doctor` 成功时退出码为 0。`ls -A` 会显示任务自己的 `.venv`，导入本地 wheel 可用 `put` 和 `exec "$id" -- pip install --no-index 文件名.whl`。终端直接运行命令使用 `exec`。MCP 客户端通过标准输入输出启动同一发行包中的程序，配置中的路径和 ID 换为实际值。

```json
{
  "mcpServers": {
    "task": {
      "command": "/absolute/path/likedocker-sandbox-darwin-arm64/likedocker-sandbox",
      "args": ["mcp", "TASK_ID"]
    }
  }
}
```

每次执行都应用 macOS Seatbelt 策略。工具按任务的 `.venv/bin`、发行包的 `runtime/bin` 顺序查找。系统加载器、系统库、证书以及脚本使用的 `/usr/bin/env` 和 POSIX shell 由 macOS 提供。每个任务只可写自己的 `workspace`、`home` 和 `tmp`，宿主环境变量、存储凭据与其他任务目录不授予工具。默认断网。`create --network public` 显式允许经代理访问公网 HTTP 80 和 HTTPS 443，代理拦截回环、内网、宿主地址及配置的存储端点。单次命令默认限时 120 秒，每个输出流上限 64 KiB。

此后端与宿主共享内核，适用于本地模型工具。CPU、内存和磁盘的 VM 级配额仅由下文的 Linux 后端提供。macOS 已将 `sandbox-exec` 标为弃用，升级系统后可运行 `doctor` 检查实际策略。采用相同 macOS 沙箱机制的实现可参阅 [Anthropic Sandbox Runtime](https://github.com/anthropics/sandbox-runtime#how-it-works)。

### Mac 工作区存储

默认任务持久化到发行目录里的 `data/tasks/<id>/`。需要远程存储时，在 CLI 旁放置 `config.json`。文件系统方式填写宿主已挂载、可写的目录，S3 方式填写已创建的桶和区域。AWS S3 可以省略 `endpoint`。管理进程从环境读取 `AWS_ACCESS_KEY_ID`、`AWS_SECRET_ACCESS_KEY` 和可选的 `AWS_SESSION_TOKEN`。

```json
{
  "storage": {
    "nas": {"directory": "/Volumes/sandbox-share/workspaces"},
    "s3": {"endpoint": "https://s3.example.org", "bucket": "sandbox", "region": "us-east-1", "prefix": "workspaces"}
  }
}
```

```sh
id=$(./likedocker-sandbox create --storage nas)   # 也可以选择 s3
./likedocker-sandbox exec "$id" -- bash -c 'echo saved > result'
./likedocker-sandbox sync "$id"                 # 上传快照，任务继续运行
./likedocker-sandbox stop "$id"                 # 上传成功后进入 stopped
./likedocker-sandbox start "$id"                # 拉取快照并校验后替换本地工作区
./likedocker-sandbox exec "$id" -- cat result
```

Mac 以压缩快照保存整个 `workspace`，含隐藏文件、`.venv` 和项目内的 `node_modules`。`home` 和 `tmp` 保留在本机。上传失败会保留本地数据，`list` 中停机任务显示 `sync-pending`。修复存储访问后执行 `sync ID` 即可完成停机。下载或校验失败会保留原工作区。

对已停止的远程存储任务，`rm ID` 只清理本地副本。用 `start --storage nas ID` 或 `start --storage s3 ID` 可按原 ID 恢复，恢复出的任务默认断网。迁移前先在原机成功停机，一份远程快照同一时间交给一台主机写入。目标机使用相同的 ARM64 运行包和绝对安装路径，Python 虚拟环境和包入口会记录解释器路径。首次创建任务前可自由选择发行目录的位置。

### 从源码构建 Mac 发行包

维护者在 Apple Silicon Mac 上准备 Xcode Command Line Tools 和 Go 1.25+，从 `sandbox/` 执行以下命令。首次构建需要联网获取校验过的上游源码、GNU 补丁和 Go 模块。源码版本、下载地址及 SHA-256 记录在 `scripts/macos-sources.lock`。编译日志在 `bin/macos-build/`，发行包包含上游许可文件。

```sh
make macos-release
make macos-e2e
```

归档及其 SHA-256 写入 `bin/`。端到端测试会解压归档，清空宿主工具搜索路径，离线安装本地 Python/npm 包，检查 MCP、任务权限、命令超时，并通过目录和测试专用的本地 S3 端点验证上传、重试和恢复。运行发行包只需要解压后的目录和系统自带的 macOS 组件。

## Linux/KVM 微虚拟机

仓库原有容器运行时使用 Linux namespaces 和 cgroups。沙箱的 Linux 后端采用 Firecracker，每个任务引导自己的 Linux 内核并使用远程 ext4 系统盘。正常停机后，同架构的另一台 Linux/KVM 主机可以按原 ID 冷启动，继续使用工作区、主目录与已安装的依赖。[Firecracker 官方架构与使用项目](https://firecracker-microvm.github.io/)

### 编译管理 CLI 与客机程序

在 macOS 或 Linux 上，从 `sandbox/` 目录用 Go 1.25+ 编译本机管理 CLI 并运行通用测试。Mac 上查看帮助和运行这些测试只需 Go。

```sh
mkdir -p bin/native
go build -o bin/native/likedocker-sandbox ./cmd/likedocker-sandbox
./bin/native/likedocker-sandbox --help
go test ./...
```

`make build GOARCH=arm64` 生成部署到 Linux 的 `bin/likedocker-sandbox` 和客机程序 `bin/likedocker-guest`。x86-64 节点使用 `GOARCH=amd64`。

### 构建并安装 Linux 计算节点

需要 Linux/KVM、cgroup v2、Go 1.25+ 和 root 管理权限。以下命令从 `sandbox/` 目录执行。管理员在每台计算节点安装运行时，构建机和客机使用相同 CPU 架构。标准模板包含 Bash、Git、curl、Node、npm 和已创建的 Python 虚拟环境。模型可直接调用 `/workspace/.venv/bin/python` 和 `/workspace/.venv/bin/pip`。

```bash
make build workload
sudo apt-get update
sudo apt-get install -y debootstrap debian-archive-keyring e2fsprogs nfs-common fuse3 curl
sudo ./scripts/install-runtime.sh
sudo install -m 0755 bin/likedocker-sandbox /usr/local/bin/
sudo install -m 0755 bin/lksb-workload /usr/local/bin/
sudo ./scripts/build-template.sh bin/likedocker-guest /opt/likedocker-sandbox/development.ext4
sudo likedocker-sandbox doctor
```

安装脚本校验 Firecracker、配套 jailer、内核和 JuiceFS 的 SHA-256，并保留专用 VMM 账号 UID/GID 51001。模板脚本从 Debian 签名软件源创建一个新的只读基础镜像。将同一内核、模板版本和配置分发到参与迁移的节点。任务运行时由 jailer 以专用账号执行 VMM，并使用 Firecracker 默认 seccomp。每一次 `create` 和 `start` 都在客机的执行服务就绪后才返回成功。[Firecracker jailer](https://github.com/firecracker-microvm/firecracker/blob/main/docs/jailer.md)

### 准备 Linux 远程系统盘存储

在受信任的计算节点上挂载存储。将 [配置示例](examples/config.json) 安装到 `/etc/likedocker-sandbox/config.json`，填入实际挂载点和服务主机名。跨节点使用相同的 profile 名称。每个已配置 profile 的 `protected_hosts` 填写其存储及管理端点，包括 S3 与 PostgreSQL 的主机名。代理需要能够解析这些名称。额外的专网或 VPN 地址段可写入 `deny_cidrs`。

**NFSv4。** 为沙箱分配一个只允许受信计算节点访问的同步可写导出，使用服务端文件锁。开启 root squash 时，给映射用户创建任务目录的权限，并通过 `anongid=51001` 或继承组权限配置磁盘所属组。任务目录为 `0700`，单块磁盘为 `0660`。

```bash
sudo ./scripts/mount-storage.sh nfs nfs.example.org:/sandbox /mnt/lksb-nfs
```

**S3 兼容对象存储。** 在受信任的管理端准备独立的桶和 JuiceFS 元数据库。桶保存块数据，PostgreSQL 保存文件及锁的元数据，恢复需要两者。下面的 `format` 仅在首次创建指定卷时执行。通过环境提供已限定到该桶的 `ACCESS_KEY` 和 `SECRET_KEY`，以及专用数据库角色的 `META_PASSWORD`。`META_URL` 填写带用户名、空密码槽和实际 TLS 设置的 PostgreSQL URL。[JuiceFS 架构](https://juicefs.com/docs/community/architecture/)

```bash
# 在本地开发环境先注册 likedocker-sandbox，然后执行
local-pg guard likedocker-sandbox
eval "$(local-pg env likedocker-sandbox --target host --format shell)"
export META_PASSWORD="$LOCAL_PG_PASSWORD"
export META_URL="postgres://${LOCAL_PG_USER}:@${LOCAL_PG_HOST}:${LOCAL_PG_PORT}/${LOCAL_PG_DATABASE}?sslmode=disable"

# BUCKET_URL 的示例为 https://s3.example.org/likedocker-sandbox
sudo --preserve-env=META_PASSWORD,ACCESS_KEY,SECRET_KEY juicefs format --no-update \
  --storage s3 --bucket "$BUCKET_URL" "$META_URL" likedocker-sandbox
sudo --preserve-env=META_URL,META_PASSWORD ./scripts/mount-storage.sh s3 /mnt/lksb-s3
```

本地 PostgreSQL 项目在 `~/.local/share/local-pg/projects.json` 登记，使用独立数据库、角色和密码。Mac 上的共享 PostgreSQL 在宿主 `127.0.0.1:55433` 监听；在可信 Lima 节点使用回环 SSH 反向转发将其映射至节点内相同地址，元数据凭据只传给这些节点的 JuiceFS 客户端。生产环境使用部署方提供的元数据库、授权和 TLS 设置。

每个任务在所选挂载点下拥有 `<id>/root.ext4`、`task.json` 和 `writer.lock`。启动时按 Linux mount ID 验证并固定真实挂载。S3 模式还检查 JuiceFS 实际的后端类型和客户端异步写回开关。客机刷盘通过 Firecracker `Writeback` 传递到后端。运行中需要持久化新文件时，应用可使用文件和父目录的 `fsync`，或对该文件系统执行 `sync`。[Firecracker 块缓存](https://github.com/firecracker-microvm/firecracker/blob/main/docs/block.md)

### 创建、使用和迁移 Linux 任务

```bash
id=$(sudo likedocker-sandbox create --storage nfs)
# 或选择 --storage s3。默认 2 vCPU、2048 MiB 内存、8 GiB 完整根盘
likedocker-sandbox put "$id" ./input.py input.py
likedocker-sandbox exec "$id" -- ls -A
likedocker-sandbox mcp "$id"       # 由客户端作为 stdio 子进程启动
likedocker-sandbox get "$id" result.txt ./result.txt
sudo likedocker-sandbox list
sudo likedocker-sandbox stop "$id"
# 在另一台已配置相同存储 profile 和内核的计算节点执行
sudo likedocker-sandbox start "$id"
```

用日常用户通过 `sudo` 创建或启动任务。MCP 和文件传输套接字归该用户所有；管理员的停机套接字仅 root 可访问。MCP 连接关闭后任务仍可继续使用。`rm <id>` 会删除已经停机任务的远程系统盘。

工具进程以 UID 1000 运行，初始目录是 `/workspace`。`exec` 接受 `args` 参数数组，Shell 语法通过 `["/bin/bash","-c","..."]` 运行；输出包含退出码、stdout、stderr、超时和截断标志。默认超时 120 秒，上限 600 秒，每个输出流最多 64 KiB。命令及其子进程归入独立 cgroup。`read_file` 和 `write_file` 处理工作区内的 UTF-8 文件，`put/get` 支持二进制，单文件上限 8 MiB。`get` 只能创建新的宿主目标文件。

本地 Linux MCP 配置如下，将 `TASK_ID` 替换为具体任务。客户端应将这组受限工具授予模型，客户端额外注册的宿主 Shell 和文件工具由其自身权限设置控制。

```json
{
  "mcpServers": {
    "task": {
      "command": "/usr/local/bin/likedocker-sandbox",
      "args": ["mcp", "TASK_ID"]
    }
  }
}
```

在终端手动调试时，运行 `likedocker-sandbox mcp "$id"`，粘贴下面一行，按回车。

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"terminal-check","version":"1"}}}
```

收到含有 `serverInfo` 的响应后，在同一个连接中发送下面两行。`exec` 在客机的 `/workspace` 中执行 `ls -A`，可从响应的 `structuredContent.stdout` 查看目录内容。

```jsonl
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"exec","arguments":{"args":["ls","-A"]}}}
```

从 Mac 连接远程 Linux/KVM 主机时，MCP 客户端可以直接启动 SSH 子进程。使用在计算节点创建或启动该任务的账号，`-T` 保留 MCP 所需的标准输入输出。此方式无需在 Mac 安装 Lima。

```json
{
  "mcpServers": {
    "task": {
      "command": "ssh",
      "args": ["-T", "user@linux-host", "/usr/local/bin/likedocker-sandbox", "mcp", "TASK_ID"]
    }
  }
}
```

任务拥有独立内核、磁盘和回环网络。`vsock` 承载工具 RPC 和公网出口，宿主文件、模型 API 密钥、管理套接字和存储凭据留在管理侧。支持代理的工具通过回环代理访问公网 HTTP 80 和 HTTPS 443。宿主代理检查解析结果、固定实际拨号 IP，并拦截宿主接口、私网、元数据地址和配置的服务端点。已导入任务的内容可通过获准的公网连接上传。[Firecracker vsock](https://github.com/firecracker-microvm/firecracker/blob/main/docs/vsock.md)

迁移前在原主机完成 `stop`。成功响应表示客机已确认刷盘、VMM 已退出、宿主已同步系统盘并释放远程独占锁。`running`、`starting` 或 `faulted` 记录带有原主机身份。发生失联或存储故障时，从 `list` 的 `host` 和 `failure` 开始排查；须先确认原 VMM 已停止写入并核查远程盘，再由管理员处理遗留占用。

### 在 Mac 上联调 Linux/KVM 后端（可选）

M3 或更新 Apple Silicon 与 macOS 15+ 支持这里使用的 Lima 嵌套虚拟化。计算节点使用 plain 模式和空宿主挂载列表。在 Mac 上编译 Linux 二进制，通过 `limactl copy` 传递构建产物。以下示例从 `sandbox/` 执行。[Lima 虚拟化配置](https://github.com/lima-vm/lima/blob/master/templates/default.yaml)

```bash
limactl start -y --name=likedocker-sandbox-a lima.yaml
make build workload GOARCH=arm64
limactl copy -r bin scripts likedocker-sandbox-a:/tmp/
limactl shell --workdir=/tmp likedocker-sandbox-a
```

在 Linux 节点按上文安装依赖，以 `/tmp/scripts` 和 `/tmp/bin` 为输入构建模板并配置存储。Mac 客户端使用 `limactl` 作为 MCP 的 `command`，`args` 为 `["shell","--workdir=/","likedocker-sandbox-a","--","/usr/local/bin/likedocker-sandbox","mcp","TASK_ID"]`。

本机联调环境使用 `likedocker-sandbox-a`、`likedocker-sandbox-b` 两个计算节点和 `likedocker-sandbox-store` 独立 NFS 服务端。A 的回环 S3 服务使用 SeaweedFS，JuiceFS 元数据连接 Mac 上的共享 PostgreSQL。三个节点的存储通信通过回环 SSH 转发。关闭开发环境前，对运行的任务执行 `stop`。重启 Mac 后，在仓库运行以下命令可重建已有开发环境的转发和挂载，再用 `start` 恢复已停机的任务。

```bash
bash sandbox/examples/reconnect-lima-lab.sh
```

在 Linux 节点使用 `go test ./...` 运行本模块测试。在配置了相同远程后端的两台测试节点安装 `lksb-workload` 后，可在 Mac 上运行 `./tests/e2e.sh likedocker-sandbox-a likedocker-sandbox-b`。验收使用真实 MCP 客户端安装固定版 Python/npm 依赖、检查权限和命令超时、拒绝第二个磁盘写入者。第二台节点在任务运行时只读校验刚刷盘的文件内容，并在迁移后再次验证工作区、主目录和依赖。成功后清理本轮创建的测试任务。

<a id="cluster"></a>

## Linux/KVM 多节点服务

同一个 `likedocker-sandbox` 二进制提供 `server` 和 `worker`。业务系统只需要访问 Server 的 HTTPS 地址。Server 在 PostgreSQL 中记录授权归属、资源预留、沙箱所在节点和作业结果。每台 Worker 管理本机的 Firecracker supervisor。Worker 上报心跳，Server 在管理网内直接调用对应 Worker。跨机接续使用共享系统盘，节点间可以禁用直连。

### 部署两个节点

1. 在两台 Linux 节点按本页的离线安装步骤配置 KVM、cgroup v2 和相同的远程存储。相同的存储配置名须指向同一卷。在参与接续的节点安装相同架构、内核摘要和模板版本。需要项目文件同步时使用包含当前 `likedocker-guest` 的模板。
2. 为控制服务提供一个可建表的 PostgreSQL 数据库或专用 schema。连接串通过 `LIKEDOCKER_DATABASE_URL` 提供，可用 `search_path` 选定已创建的 schema。Server 启动时创建 `lksb_` 前缀的表，同一数据库 schema 同时运行一个 Server。JuiceFS 的卷元数据由其自己的配置管理。
3. 准备集群 CA 和服务证书。Server 证书的 DNS SAN 包含 `likedocker-server` 及业务客户端使用的域名。每台 Worker 使用各自的密钥，证书 DNS SAN 为配置中的节点 ID。两类证书都需要 TLS 服务端和客户端用途。放行客户端到 Server、Server 与 Worker 双向管理流量，以及计算节点到存储的连接。
4. 为试点用户生成随机 Bearer 凭证，把摘要写入 Server 配置。客户端保管原始凭证。可使用下列命令生成一组，仅把第二条命令输出的 SHA-256 十六进制值写入配置键。

```sh
export SANDBOX_TOKEN="$(openssl rand -hex 32)"
printf '%s' "$SANDBOX_TOKEN" | openssl dgst -sha256
```

Server 配置示例。将摘要占位符替换为 64 位小写十六进制值。普通业务凭证可按需授予 `read`、`execute`、`manage`。集群运维凭证可额外授予 `nodes` 以查询节点与容量。

```json
{
  "listen": ":8443",
  "tls": {"ca": "/etc/lksb/ca.pem", "cert": "/etc/lksb/server.pem", "key": "/etc/lksb/server.key"},
  "workers": {"node-a": "https://10.10.0.21:9443", "node-b": "https://10.10.0.22:9443"},
  "credentials": {
    "替换为凭证摘要": {"tenant": "engineering", "owner": "alice", "permissions": ["read", "execute", "manage"]}
  },
  "limits": {"per_user": 4, "per_tenant": 16, "queue": 128, "idle_seconds": 1800}
}
```

企业身份网关也可以通过 `identity_proxies` 数组登记其专用客户端证书 DNS 名称。网关验证企业用户后，覆盖并发送 `X-Likedocker-Tenant`、`X-Likedocker-Owner` 和以空格分隔的 `X-Likedocker-Permissions`。Server 仅对通过集群 CA 验证且匹配已登记网关身份的连接采信这些声明。普通 Bearer 请求的归属取自服务端凭证映射。租户和用户标识沿用工作区的字符规则。

每台 Worker 单独配置。下面给出 node-a 的配置，node-b 修改节点 ID 和证书路径。CPU 和内存表示本节点供沙箱预留的总预算，给宿主操作系统留出余量。`start_slots` 单独限制同时建盘和引导的数量。

```json
{
  "id": "node-a", "listen": ":9443", "server": "https://sandbox.internal.example:8443",
  "tls": {"ca": "/etc/lksb/ca.pem", "cert": "/etc/lksb/node-a.pem", "key": "/etc/lksb/node-a.key"},
  "cpus": 8, "memory_mib": 16384, "start_slots": 2
}
```

```sh
# 控制主机，以可读证书和数据库凭证的服务账号运行
likedocker-sandbox server --config /etc/lksb/server.json
# 每台 KVM 节点，以 root 运行
sudo likedocker-sandbox worker --config /etc/lksb/worker.json
```

用 systemd 管理 Worker 时，设置 `KillMode=process` 可让现有 VM 的独立 supervisor 在滚动重启 Worker 时继续运行。变更节点名单后重启 Server，已运行的任务继续由节点托管。Worker 每 5 秒登记一次状态，最后一次心跳超过 20 秒后停止派单。节点恢复时，Server 按持久化的任务归属与实际磁盘状态对账。异常退出留下的 `recovery` 沿用本页的原写入者和磁盘核查流程。

本地开发使用已登记的共享 PostgreSQL，执行 `local-pg guard likedocker-sandbox` 后再运行服务。

```sh
local-pg guard likedocker-sandbox
eval "$(local-pg env likedocker-sandbox --target host --format shell)"
export LIKEDOCKER_DATABASE_URL="$LOCAL_PG_DSN"
```

### API 和远程 MCP

```sh
base=https://sandbox.internal.example:8443/v1/sandboxes
curl --cacert ca.pem -H "Authorization: Bearer $SANDBOX_TOKEN" \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: conversation-732' \
  -d '{"storage":"nfs","kind":"session","workspace_id":"repo-732"}' "$base"
```

响应返回稳定的 `id`，可按 `Location` 轮询。创建和生命周期请求返回 HTTP 202。相同用户用同一幂等键和相同规格重试将获得原 ID，改变规格会返回 409。独立会话可省略 `workspace_id`。工作区名在租户和所有者范围内解析。

| 接口 | 用途 |
| --- | --- |
| `POST /v1/sandboxes` | 提交 `session` 或 `job`，请求头提供 `Idempotency-Key`。可指定 `cpus`、`memory_mib`、`disk_gib` 和 `arch`。 |
| `GET /v1/sandboxes/{id}` | 查询状态、节点、启动耗时和作业结果。列表 `GET /v1/sandboxes` 仅返回当前所有者的资源，每页最多 100 条，用 `?after=上一页末尾ID` 翻页。 |
| `POST /v1/sandboxes/{id}/call` | 在运行中的会话上调用工具，例如 `{"op":"exec","args":["ls","-A"]}`。二进制读写分别使用 `read`、`write` 和相对工作区的 `path`，JSON 中的 `data` 为 Base64。 |
| `/v1/sandboxes/{id}/mcp` | MCP 客户端使用 Streamable HTTP 传输并携带同一身份凭证。提供与本地一致的工具，包括已绑定工作区的保存和同步。 |
| `POST /v1/sandboxes/{id}/stop`、`/start` | 会话停机时等待在途调用和刷盘。启动时选择兼容节点，从原磁盘冷启动；会话中的文件和已安装依赖随盘恢复。 |
| `DELETE /v1/sandboxes/{id}` | 回收该沙箱和临时系统盘，清除保留的作业输出。创建幂等记录继续可查。已发布的项目文件有独立的工作区归属。 |
| `GET /v1/nodes` | 使用 `nodes` 权限查询注册节点、心跳、启动槽位、可分配资源、宿主可用内存及运行 ID。 |

短作业提交示例为 `{"kind":"job","storage":"nfs","args":["python3","-c","print(42)"],"timeout_seconds":30}`，需要 `manage` 和 `execute` 权限。Server 在回收 VM 和临时盘前记录退出码、超时标志和有界标准输出。状态为 `completed` 时读取 `result`，用 `exit_code`、`timed_out` 或 `error` 判断执行结果。命令发出后若结果丢失，响应包含 `outcome_unknown: true`。重新提交有副作用的命令由调用方决定。

并发配额计入排队、启动、运行和等待确认停机的任务。租户或用户达到上限，或等待队列已满，返回 HTTP 429 和 `Retry-After`。有准入名额而缺少计算容量的任务保留为 `queued`。调度按租户轮转，同一租户先处理已等待且资源匹配的请求。同一沙箱的工具调用串行，多个沙箱可并行。会话默认空闲 1800 秒后停机，`idle_seconds: -1` 可关闭空闲停机。API 显示 `unknown` 时保留原节点预留，重新收到心跳后核对状态。

### 容量试点

在实际部署上，用试点凭证运行下面的脚本。它逐档并发创建会话，等待可运行的 VM，经过真实工具入口测试 4 MiB 写入和刷盘，输出同时运行数、排队数、拒绝数、启动阶段 P95 和样本量。每档结束后删除本档创建的测试沙箱。拥有 `nodes` 权限的第一个试点凭证还会采集节点内存余量。

```sh
export LIKEDOCKER_PILOT_TOKENS="$PILOT_TOKEN_A $PILOT_TOKEN_B"
python3 tests/cluster_capacity.py --url https://sandbox.internal.example:8443 \
  --ca ca.pem --storage nfs --levels 1,2,4 --rounds 3
```

仓库的 `tests/cluster-lima.py` 可针对前述两台 Lima/KVM 测试节点启动临时 Server 与 Worker，使用共享 PostgreSQL 的独立测试 schema，验证归属隔离、并发创建、管理网失联、跨机恢复和作业回收。从 `sandbox/` 执行下列命令，按节点架构设置 `GOARCH`。

```sh
go build -o bin/native/cluster-server ./cmd/likedocker-sandbox
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/cluster-worker ./cmd/likedocker-sandbox
python3 tests/cluster-lima.py --server-bin ./bin/native/cluster-server --worker-bin ./bin/cluster-worker \
  likedocker-sandbox-a likedocker-sandbox-b
```
