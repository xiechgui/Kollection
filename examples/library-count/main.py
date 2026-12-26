"""Read-only example for Kollection's local Python host."""
import json
import time
from urllib.request import Request, build_opener, ProxyHandler

client = build_opener(ProxyHandler({}))
headers = {"Authorization": "Bearer " + kollection["token"]}
while True:
    req = Request(kollection["api"] + "/items?limit=1", headers=headers)
    with client.open(req, timeout=5) as response:
        count = json.load(response)["total"]
    print(json.dumps({"message": f"当前库有 {count} 个收藏"}), flush=True)
    time.sleep(30)
