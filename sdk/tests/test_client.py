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
