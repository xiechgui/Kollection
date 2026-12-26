"""Kollection v2 SDK. The host injects this module for each invocation."""
import sys
import json

class Context:
    def __init__(self):
        self.seq = 0

    def _call(self, method, **params):
        self.seq += 1
        print(json.dumps(dict(jsonrpc="2.0", id=self.seq, method=method, params=params)), flush=True)
        packet = json.loads(sys.stdin.readline())
        if packet.get("id") != self.seq or "result" not in packet:
            raise RuntimeError("Host denied request")
        return packet["result"]

    def find(self, url="", identity=None):
        return self._call("items.read", url=url, identity=identity)

    def create(self, url, title, *, identities=(), tags=(), fields=(), links=(), role="", media=""):
        return self._call("items.create", url=url, title=title, identities=identities,
                          suggest=dict(tags=tags, fields=fields, links=links), role=role, media=media)

    def update(self, *, tags=(), fields=(), links=(), identities=()):
        return self._call("items.update", suggest=dict(tags=tags, fields=fields, links=links),
                          identities=identities)

    def get_text(self, url):
        return self._call("network.request", url=url)

    def progress(self, done, total):
        return self._call("progress", done=done, total=total)


def serve():
    request = json.loads(sys.stdin.readline())
    ns = {"__name__": "plugin", "__file__": "main.py"}
    exec(compile(request["script"], "main.py", "exec"), ns)
    ns["run"](Context(), request["params"])
    print(json.dumps(dict(jsonrpc="2.0", id=0, result=True)), flush=True)
