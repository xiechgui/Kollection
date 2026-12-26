"""Run only a trusted Kollection v1 plugin against a synthetic fixture."""
import json
from pathlib import Path
import subprocess
import sys

directory = Path(sys.argv[1] if len(sys.argv) > 1 else "site-helper").resolve()
manifest = json.loads((directory / "plugin.json").read_text(encoding="utf-8"))
if (manifest["apiVersion"], manifest["engine"], manifest["id"]) != (1, "python", directory.name):
    raise SystemExit("Expected a v1 Python plugin with a matching folder name")
for action in manifest["actions"]:
    fixture = {"title": "[绘画] 色彩笔记", "tags": ["笔记"], "source": "https://example.org/demo"}
    item = {}
    for name in manifest["read"]:
        if name.startswith("field:"):
            item.setdefault("fields", {})[name[6:]] = ["example"]
        else:
            item[name] = fixture[name]
    request = {"apiVersion": 1, "action": action, "item": item}
    result = subprocess.run(
        [sys.executable, "-I", "-B", "-X", "utf8", "main.py"],
        cwd=directory, input=json.dumps(request), encoding="utf-8",
        stdout=subprocess.PIPE, check=True, timeout=(manifest.get("timeoutMs") or 5000) / 1000,
    )
    if len(result.stdout.encode("utf-8")) > 524288:
        raise SystemExit("Output too large")
    data = json.loads(result.stdout)
    if data.get("apiVersion") != 1 or not isinstance(data.get("suggest"), dict):
        raise SystemExit("Invalid v1 response")
    print(action, json.dumps(data, ensure_ascii=True))
