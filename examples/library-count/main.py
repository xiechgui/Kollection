"""Read-only example using the embedded Python SDK."""
import time
from kollection import Client, log

client = Client()
while True:
    count = client.query(limit=1, select={"fields": ["id"]})["total"]
    log(f"当前库有 {count} 个收藏")
    time.sleep(30)
