"""A read-only, name-independent mapping example."""
from kollection import Client, log

client = Client()
record = client.binding("record")
labels = {"description": "文本", "released": "日期", "credits": "关联对象"}
counts = {k: 0 for k in labels if record.has(k)}
total = 0
client.progress(message="正在检查字段")
for item in record.items(select={"fields": ["id"], "properties": [record.field(k) for k in counts]}):
    total += 1
    if total % 100 == 0:
        client.progress(total, message="正在检查字段")
    for key in counts:
        value = record.read(item, key)
        if value is not None and value != []:
            counts[key] += 1

client.progress(total, total, "检查完成")
log(f"共 {total} 条收藏 · " + " · ".join(f"{labels[k]}已填 {v}/{total}" for k, v in counts.items()))

if client.invocation():
    client.respond({"total": total, "filled": counts})
