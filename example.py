"""Trusted local metadata example. Use as py:example in the UI."""
import json
import sys

request = json.load(sys.stdin)
print(json.dumps({"title": "Sample " + request["code"], "studio": "Local demo"}))
