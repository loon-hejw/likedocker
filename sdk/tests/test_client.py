import io
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import Mock

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "python"))
from likedocker import APIError, Client


class ClientTests(unittest.TestCase):
    def setUp(self):
        self.client = Client("https://controller.test", "test")
        self.key = "a" * 24

    def test_fork_and_workspace_requests(self):
        self.client._request = Mock(return_value={"workspace": {"status": "saved"}})
        self.client.fork(self.key, 2, idempotency_key="batch")
        self.client._request.assert_called_once_with("POST", "/sandboxes/" + self.key + "/fork", {"count": 2}, "batch")
        self.assertEqual(self.client.workspace_save(self.key, revision="r", resolve=["a"]), {"status": "saved"})
        self.assertEqual(self.client._request.call_args.args[-1]["resolve"], ["a"])

    def test_stream_delivers_output_and_requires_a_result(self):
        records = [{"channel": "stdout", "data": "aGk="}, {"channel": "result", "result": {"exit_code": 7}}]
        stream = io.BytesIO(b"".join(json.dumps(r).encode() + b"\n" for r in records))
        output = Mock()
        self.assertEqual(Client._frames(stream, output)["exit_code"], 7)
        output.assert_called_once_with("stdout", b"hi")
        with self.assertRaises(APIError) as exc:
            Client._frames(io.BytesIO(b'{"channel":"result","result":null}\n'), output)
        self.assertTrue(exc.exception.outcome_unknown)

    def test_connection_error_keeps_outcome_unknown(self):
        stream = Mock()
        stream.readline.side_effect = ConnectionResetError()
        with self.assertRaises(APIError) as exc:
            self.client._frames(stream, Mock())
        self.assertTrue(exc.exception.outcome_unknown)

    def test_output_encoding_errors_preserve_unknown_outcome(self):
        for data in (None, "%", 42):
            with self.subTest(data=data), self.assertRaises(APIError) as caught:
                self.client._frames(io.BytesIO(json.dumps({"channel": "stderr", "data": data}).encode()), Mock())
            self.assertTrue(caught.exception.outcome_unknown)

    def test_claim_metadata_and_request(self):
        response = io.BytesIO(json.dumps({"id": self.key}).encode())
        response.headers = {"X-Likedocker-Claim": "warm"}
        self.client._http.open = Mock(return_value=response)
        got = self.client.claim_with_info("python", workspace="project", idempotency_key="batch")
        self.assertEqual(got, {"task": {"id": self.key}, "source": "warm"})
        req = self.client._http.open.call_args.args[0]
        self.assertEqual(req.full_url, "https://controller.test/v1/sandboxclaims")
        self.assertEqual(req.method, "POST")
        self.assertEqual(req.get_header("Authorization"), "Bearer test")
        self.assertEqual(req.get_header("Idempotency-key"), "batch")
        self.assertEqual(json.loads(req.data), {"template": "python", "workspace_id": "project"})

    def test_merge_conflict_and_retry_after(self):
        from urllib.error import HTTPError

        def failure(code, value):
            return HTTPError("https://controller.test", code, "", {"Retry-After": "3"}, io.BytesIO(value))

        self.client._http.open = Mock(side_effect=[failure(409, b'{"status":"conflict"}'), failure(503, b"Unavailable")])
        self.assertEqual(self.client.merge(self.key), {"status": "conflict"})
        with self.assertRaises(APIError) as caught:
            self.client.get(self.key)
        self.assertEqual(caught.exception.status, 503)
        self.assertEqual(caught.exception.retry_after, "3")
        self.assertEqual(self.client._http.open.call_count, 2)

    def test_command_options_resources_and_node_list(self):
        import base64

        sent = []
        def transport(req, *, timeout):
            body = json.loads(req.data) if req.data else {}
            sent.append((req.full_url, body, req.get_header("Accept")))
            data = {"entries": [], "next": "more"} if body.get("op") != "execution_log" else {"exit_code": 2}
            if body.get("op") == "exec":
                if req.get_header("Accept").endswith("ndjson"):
                    return io.BytesIO(b'{"channel":"result","result":{"exit_code":0}}\n')
                return io.BytesIO(b'{"exit_code":0}')
            if req.method == "GET":
                return io.BytesIO(b'[{"id":"node-a"}]')
            return io.BytesIO(json.dumps({"data": base64.b64encode(json.dumps(data).encode()).decode()}).encode())

        self.client._http.open = transport
        opts = {"env": ["A=1"], "working_dir": "/workspace", "timeout_seconds": 2}
        self.client.exec(self.key, ["tool"], **opts)
        self.client.exec_stream(self.key, ["tool"], lambda *_: None, **opts)
        for _, cmd, _ in sent:
            self.assertEqual(cmd, {"op": "exec", "args": ["tool"], **opts})
        self.assertEqual(self.client.workspace_tree(self.key, "src", cursor="a")["next"], "more")
        self.assertEqual(sent[-1][1], {"op": "workspace_tree", "path": "src", "cursor": "a"})
        self.assertEqual(self.client.execution_logs(self.key)["entries"], [])
        self.assertEqual(self.client.execution_log(self.key, self.key)["exit_code"], 2)
        self.assertEqual(self.client.list_nodes(), [{"id": "node-a"}])
        self.assertTrue(sent[-1][0].endswith("/v1/nodes"))
        with self.assertRaises(TypeError):
            self.client.workspace_save(self.key, resolve="file")
