"""Kollection API v1. Standard library only. No network access."""
import json
import sys
from urllib.parse import urlsplit


def suggest(request):
    if request["apiVersion"] != 1:
        raise ValueError("Unsupported protocol version")
    host = urlsplit(request["item"].get("source", "")).hostname
    if not host:
        return {}
    return {
        "tags": ["资料/网络来源"],
        "fields": [{"name": "来源站点", "kind": "文本", "value": host}],
    }


if __name__ == "__main__":
    data = json.load(sys.stdin)
    json.dump({"apiVersion": 1, "suggest": suggest(data)}, sys.stdout)
