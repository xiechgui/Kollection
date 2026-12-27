"""Save kollection.py from the plugin manager alongside this script."""
from getpass import getpass
from kollection import Client

api = input("API address (http://127.0.0.1:5279/api/v1): ").strip()
client = Client(api or "http://127.0.0.1:5279/api/v1", getpass("Read-only token: "))
print("Items:", client.query(limit=1, select={"fields": ["id"]})["total"])
