"""Read-only example using the embedded Python SDK."""
import time
from kollection import Client, log

client = Client()
request = client.invocation()
if request:
    if request["id"] == "catalog.search":
        page = client.query(where={"search": request["value"].strip()}, limit=20,
                            select={"fields": ["id", "name"]})
        items = [{"id": row["id"], "name": row["name"][:180]} for row in page["items"]]
        client.respond({"total": page["total"], "items": items})
    else:
        client.respond({"total": client.query(limit=1, select={"fields": ["id"]})["total"]})
    raise SystemExit(0)

while True:
    count = client.query(limit=1, select={"fields": ["id"]})["total"]
    log(f"当前库有 {count} 个收藏")
    for _ in range(30):
        client.progress(message=f"当前库有 {count} 个收藏，等待下次统计")
        time.sleep(1)
