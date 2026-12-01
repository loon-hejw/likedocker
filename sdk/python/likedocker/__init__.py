"""Client for a likedocker controller's HTTPS v1 API."""
import base64
import binascii
import json
from http.client import HTTPException
import re
import ssl
import time
import uuid
from urllib import error, parse, request


class APIError(RuntimeError):
    def __init__(self, status, message, outcome_unknown=False, retry_after=None):
        super().__init__(message)
        self.status = status
        self.retry_after = retry_after
        self.outcome_unknown = outcome_unknown


class _NoRedirect(request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Client:
    def __init__(self, url: str, token: str, *, tls: ssl.SSLContext = None, timeout=660):
        address = parse.urlsplit(url)
        if address.scheme != "https" or not address.hostname or address.username is not None or address.query or address.fragment:
            raise ValueError("controller URL must be HTTPS")
        self._base = url.rstrip("/") + "/v1"
        self._token = token
        self._timeout = timeout
        self._http = request.build_opener(_NoRedirect(), request.HTTPSHandler(context=tls))

    def _request(self, method, path, body=None, key=None, *, timeout=None, on_output=None, claim_info=False):
        headers = {"Authorization": "Bearer " + self._token, "Accept": "application/json"}
        if on_output is not None:
            headers["Accept"] = "application/vnd.likedocker.exec-ndjson"
        if key is not None:
            headers["Idempotency-Key"] = key
        data = None
        if body is not None:
            headers["Content-Type"] = "application/json"
            data = json.dumps(body).encode()
        req = request.Request(self._base + path, data=data, headers=headers, method=method)
        try:
            with self._http.open(req, timeout=self._timeout if timeout is None else timeout) as response:
                if on_output is not None:
                    return self._frames(response, on_output)
                result = json.load(response)
                if claim_info:
                    return {"task": result, "source": response.headers.get("X-Likedocker-Claim")}
                return result
        except error.HTTPError as exc:
            with exc:
                raw = exc.read(65536)
            try:
                result = json.loads(raw)
            except (ValueError, UnicodeDecodeError):
                result = {}
            if not isinstance(result, dict):
                result = {}
            if path.endswith("/merge") and exc.code == 409 and result.get("status") == "conflict":
                return result
            raise APIError(exc.code, result.get("error", str(exc)), result.get("outcome_unknown", False), exc.headers.get("Retry-After")) from exc
        except (OSError, HTTPException) as exc:
            if on_output is not None:
                raise APIError(502, "exec outcome unknown after disconnect", True) from exc
            raise

    @staticmethod
    def _id(sandbox_id):
        if not isinstance(sandbox_id, str) or not re.fullmatch("[0-9a-f]{24}", sandbox_id):
            raise ValueError("invalid sandbox ID")
        return sandbox_id

    def _task(self, sandbox_id):
        return "/sandboxes/" + self._id(sandbox_id)

    def create(self, spec: dict, *, idempotency_key=None):
        return self._request("POST", "/sandboxes", spec, idempotency_key or uuid.uuid4().hex)

    def claim(self, template: str, *, workspace=None, idempotency_key=None):
        return self.claim_with_info(template, workspace=workspace, idempotency_key=idempotency_key)["task"]

    def claim_with_info(self, template: str, *, workspace=None, idempotency_key=None):
        body = {"template": template}
        if workspace:
            body["workspace_id"] = workspace
        return self._request("POST", "/sandboxclaims", body, idempotency_key or uuid.uuid4().hex, claim_info=True)

    def release(self, sandbox_id: str):
        return self._request("DELETE", "/sandboxclaims/" + self._id(sandbox_id))

    def get(self, sandbox_id: str):
        return self._request("GET", self._task(sandbox_id))

    def list(self, *, after=None):
        cursor = "?after=" + self._id(after) if after is not None else ""
        return self._request("GET", "/sandboxes" + cursor)

    def wait(self, sandbox_id: str, state="running", *, timeout=120):
        deadline = time.monotonic() + timeout
        while True:
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                raise TimeoutError(f"sandbox {sandbox_id} did not reach {state}")
            task = self._request("GET", self._task(sandbox_id), timeout=min(self._timeout, remaining))
            if task["state"] == state:
                return task
            if task["state"] in {"completed", "failed", "deleted", "faulted"}:
                raise RuntimeError(task.get("error") or f"sandbox entered {task['state']}")
            time.sleep(min(0.25, max(0, deadline - time.monotonic())))

    @staticmethod
    def _command(args, timeout_seconds, env, working_dir):
        if isinstance(args, (str, bytes)) or isinstance(env, (str, bytes)):
            raise TypeError("pass argument and environment vectors")
        cmd = {"op": "exec", "args": list(args), "timeout_seconds": timeout_seconds}
        if env is not None:
            cmd["env"] = list(env)
        if working_dir is not None:
            cmd["working_dir"] = working_dir
        return cmd

    def exec(self, sandbox_id: str, args, *, timeout_seconds=0, env=None, working_dir=None):
        return self._request("POST", self._task(sandbox_id) + "/call", self._command(args, timeout_seconds, env, working_dir))

    def list_nodes(self):
        return self._request("GET", "/nodes")

    def _resource(self, sandbox_id, op, **fields):
        result = self._request("POST", self._task(sandbox_id) + "/call", {"op": op, **fields})
        return json.loads(base64.b64decode(result["data"], validate=True))

    def workspace_tree(self, sandbox_id, path=".", *, cursor=""):
        return self._resource(sandbox_id, "workspace_tree", path=path, cursor=cursor)

    def execution_logs(self, sandbox_id, *, cursor=""):
        return self._resource(sandbox_id, "execution_logs", cursor=cursor)

    def execution_log(self, sandbox_id, execution_id):
        return self._resource(sandbox_id, "execution_log", path=self._id(execution_id))

    def fork(self, sandbox_id: str, count=1, *, idempotency_key=None):
        return self._request("POST", self._task(sandbox_id) + "/fork", {"count": count}, idempotency_key or uuid.uuid4().hex)

    def merge(self, child: str):
        return self._request("POST", self._task(child) + "/merge")

    def _workspace(self, sandbox_id, op, revision, resolve):
        body = {"op": op}
        if revision is not None:
            body["revision"] = revision
        if resolve is not None:
            if isinstance(resolve, (str, bytes)):
                raise TypeError("pass a sequence of conflict paths")
            body["resolve"] = list(resolve)
        return self._request("POST", self._task(sandbox_id) + "/call", body)["workspace"]

    def workspace_save(self, sandbox_id: str, *, revision=None, resolve=None):
        return self._workspace(sandbox_id, "workspace_save", revision, resolve)

    def workspace_sync(self, sandbox_id: str, *, revision=None, resolve=None):
        return self._workspace(sandbox_id, "workspace_sync", revision, resolve)

    @staticmethod
    def _frames(response, on_output):
        limit = 12 << 20
        while True:
            try:
                line = response.readline(limit + 1)
            except (OSError, HTTPException) as exc:
                raise APIError(502, "exec outcome unknown after disconnect", True) from exc
            if not line or len(line) > limit:
                raise APIError(502, "incomplete exec stream", True)
            try:
                frame = json.loads(line)
            except (ValueError, UnicodeDecodeError) as exc:
                raise APIError(502, "invalid exec frame", True) from exc
            if not isinstance(frame, dict):
                raise APIError(502, "invalid exec frame", True)
            channel = frame.get("channel")
            if channel == "result":
                result = frame.get("result")
                if not isinstance(result, dict) or type(result.get("exit_code")) is not int:
                    raise APIError(502, "invalid terminal exec result", True)
                if result.get("error"):
                    raise APIError(502, result["error"], bool(result.get("outcome_unknown")))
                return result
            if channel not in ("stdout", "stderr"):
                raise APIError(502, "invalid exec frame", True)
            try:
                value = frame["data"]
                if not isinstance(value, str):
                    raise TypeError("expected base64 string")
                data = base64.b64decode(value, validate=True)
            except (KeyError, ValueError, TypeError, binascii.Error) as exc:
                raise APIError(502, "invalid exec output frame", True) from exc
            on_output(channel, data)

    def exec_stream(self, sandbox_id: str, args, on_output, *, timeout_seconds=0, env=None, working_dir=None):
        if isinstance(args, (str, bytes)) or not callable(on_output):
            raise TypeError("pass an argument vector and an output callback")
        return self._request("POST", self._task(sandbox_id) + "/call",
                             self._command(args, timeout_seconds, env, working_dir), on_output=on_output)

    def put(self, sandbox_id: str, path: str, data: bytes):
        self._request("POST", self._task(sandbox_id) + "/call",
                      {"op": "write", "path": path, "data": base64.b64encode(data).decode("ascii")})

    def read(self, sandbox_id: str, path: str) -> bytes:
        result = self._request("POST", self._task(sandbox_id) + "/call", {"op": "read", "path": path})
        return base64.b64decode(result.get("data", ""), validate=True)

    def install(self, sandbox_id: str, packages):
        if isinstance(packages, (str, bytes)):
            raise TypeError("pass a sequence of package names")
        return self._request("POST", self._task(sandbox_id) + "/install", {"packages": list(packages)})

    def start(self, sandbox_id: str):
        return self._request("POST", self._task(sandbox_id) + "/start")

    def stop(self, sandbox_id: str):
        return self._request("POST", self._task(sandbox_id) + "/stop")

    def remove(self, sandbox_id: str):
        return self._request("DELETE", self._task(sandbox_id))
