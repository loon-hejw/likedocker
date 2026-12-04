"""Public HTTPS acceptance with one actual previous-release guest or worker."""
from phase2_roundtrip import PORT


def exercise(api, previous, profile, tracked):
    old_worker = previous == "worker"
    report, = api.request("GET", "/v1/nodes")
    offer = report["backends"]["microvm"]
    assert bool(offer.get("preview")) == (not old_worker), offer
    assert bool(offer.get("processes")) == (not old_worker), offer
    base = "/v1/sandboxes"
    plain = {"driver": "microvm", "kind": "session", "storage": profile,
             "cpus": 1, "memory_mib": 256, "disk_gib": 3}
    requested = dict(plain, policy={"version": 1, "network": "none", "allow_preview_ports": [PORT]})
    preview_id = api.request("POST", base, requested, "preview", 202)["id"]
    tracked.append((api, preview_id))
    if old_worker:
        # An ordinary session can run while the earlier, incompatible request stays queued.
        task = api.request("POST", base, plain, "ordinary", 202)["id"]
        tracked.append((api, task))
    else:
        task = preview_id
    api.task(task, "running")
    session = f"{base}/{task}"
    api.request("GET", session + "/processes", expected=409)
    api.request("POST", session + "/processes", {"args": ["/bin/true"]}, expected=409)
    if old_worker:
        assert api.request("GET", f"{base}/{preview_id}")["state"] == "queued"
        api.request("POST", session + f"/preview/{PORT}", expected=403)
    else:
        api.request("POST", session + f"/preview/{PORT}", expected=409)
    result = api.request("POST", session + "/call", {"op": "exec", "args": ["/bin/echo", "sync-ok"]})
    assert result["exit_code"] == 0 and result["stdout"].strip() == "sync-ok", result
    print(f"Previous {previous}: interactive processes and preview denied, ordinary synchronous exec passed", flush=True)
