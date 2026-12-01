# likedocker 客户端

Python 3.9+ 和 TypeScript（Node.js 20+）客户端使用控制面的 HTTPS v1 API。以下示例从仓库根目录安装或打包。将 `LIKEDOCKER_SERVER` 设为控制面的 HTTPS 地址，例如 `https://sandbox.example.com:8443`，将 `LIKEDOCKER_TOKEN` 设为有 read、manage 和 execute 权限的令牌。示例中的 `nfs` 是部署时配置的存储名称。

## Python

```sh
python3 -m pip install ./sdk/python
```

```python
import os
import ssl
from likedocker import Client

client = Client(os.environ["LIKEDOCKER_SERVER"], os.environ["LIKEDOCKER_TOKEN"],
                tls=ssl.create_default_context(cafile=os.getenv("LIKEDOCKER_CA")))
task = client.create({"driver": "microvm", "storage": "nfs", "kind": "session"})
sid = task["id"]
try:
    client.wait(sid)
    client.put(sid, "hello.py", b'print("ready")\n')
    result = client.exec(sid, ["python3", "hello.py"])
    print(result["exit_code"], result.get("stdout", ""))
finally:
    client.remove(sid)
    client.wait(sid, "deleted")
```

## TypeScript

在 `sdk/typescript` 目录执行 `npm ci` 和 `npm pack`，然后在应用目录执行 `npm install /path/to/likedocker-0.1.0.tgz`。私有 CA 可在启动 Node.js 前通过 `NODE_EXTRA_CA_CERTS` 指定。

```ts
import { Client } from "likedocker";

const client = new Client(process.env.LIKEDOCKER_SERVER!, process.env.LIKEDOCKER_TOKEN!);
const { id } = await client.create({ driver: "microvm", storage: "nfs", kind: "session" });
try {
  await client.wait(id);
  await client.put(id, "hello.py", new TextEncoder().encode('print("ready")\n'));
  const result = await client.exec(id, ["python3", "hello.py"]);
  console.log(result.exit_code, result.stdout);
} finally {
  await client.remove(id);
  await client.wait(id, "deleted");
}
```

两个 SDK 均支持 `list`、`get`、`wait`、`start`、`stop`、`remove`、`claim` 和 `release`。工作区二进制读写使用相对路径和 `bytes` 或 `Uint8Array`。每页最多列出 100 个任务，可传入上页末条任务的 ID 继续查询。使用预热模板时，以 `claim` 创建会话，再调用 `wait` 和 `release`。创建和认领支持调用方提供幂等键，重试同一请求时应复用原键。

`install` 调用管理端的软件包安装接口，需要在创建 microVM 时启用 `writable_root` 与 `allow_package_install`。普通命令以参数数组传给 `exec`。命令退出码、超时和输出截断状态见响应。控制面报告执行结果未知时，`APIError.outcome_unknown`（Python）或 `APIError.outcomeUnknown`（TypeScript）为真。SDK 对有副作用的工具调用只发送一次请求。

两个 SDK 都提供 `fork` 和 `merge`，Fork 的幂等键用于关联同一批子沙箱。Python 通过 `workspace_save`、`workspace_sync` 和 `exec_stream` 操作工作区与输出流。TypeScript 对应 `workspaceSave`、`workspaceSync` 和 `execStream`。输出回调收到通道名称和字节，最终结果含退出码。提前断开的命令流按执行结果未知处理。默认请求超时为 660 秒，可通过 Python 构造参数 `timeout`（秒）或 TypeScript 构造参数 `timeoutMs`（毫秒）调整。

Python 的 `exec` 和 `exec_stream` 接受 `env=["LANG=C"]`、`working_dir="/workspace"` 和 `timeout_seconds`。TypeScript 的两个执行方法支持 `{ env: ["LANG=C"], workingDir: "/workspace", timeoutSeconds: 30 }`，也兼容原先的数字超时参数。

| 操作 | Python | TypeScript |
| --- | --- | --- |
| 读取工作区目录页 | `workspace_tree` | `workspaceTree` |
| 读取执行记录列表和单条记录 | `execution_logs`、`execution_log` | `executionLogs`、`executionLog` |
| 列出可见工作节点 | `list_nodes` | `listNodes` |
| 认领并读取来源 | `claim_with_info` | `claimWithInfo` |

目录页和日志页的 `next` 可作为下一页的 `cursor`。认领结果包含 `task` 和 `source`，支持该响应头的控制器返回 `warm` 或 `cold`。错误响应附带的 `Retry-After` 保存在 Python 的 `APIError.retry_after` 或 TypeScript 的 `APIError.retryAfter` 中。

## 端到端验证

配置上述地址和令牌，并将 `LIKEDOCKER_TEST_SPEC` 设为该测试集群可以调度的会话 JSON（关闭软件包安装授权）。可选的 `LIKEDOCKER_TEST_TEMPLATE` 用于验证预热认领。以下脚本在控制面创建自己的测试会话，验证执行结果和停机恢复，随后回收会话。

```sh
PYTHONPATH=sdk/python python3 sdk/tests/roundtrip.py
npm --prefix sdk/typescript run build
node sdk/tests/roundtrip.mjs sdk/typescript/dist/index.js
```

可用后端、工作区和策略配置见[集群与沙箱使用说明](../sandbox/README.md)。
