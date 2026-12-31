"""Run with python -B -m unittest test_index. Only temporary synthetic files."""
import hashlib
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path[:0] = ["sdk", "examples/file-index"]
from kollection import Binding
import main as index


class Store:
    def __init__(self):
        fields = json.loads(Path("examples/file-index/plugin.json").read_bytes())["bindings"][0]["fields"]
        self.base = Binding(self, dict(tag="file", fields={x["key"]: dict(x, id=x["key"]) for x in fields}))
        self.rows = []
        self.rev = 1
        self.cleared = []

    def binding(self, _):
        return self.base

    def progress(self, *args, **kw):
        pass

    def query(self, **kw):
        return dict(revision=self.rev)

    def items(self, **kw):
        return self.rows

    def preview(self, item_id, revision, content):
        assert revision == self.rows[item_id]["revision"] and content is None
        self.cleared.append(item_id)

    def commands(self, ops, revision):
        changes = []
        assert self.rev == revision
        for op in ops:
            if "id" in op:
                row = self.rows[op["id"]]
                assert row["revision"] == op["revision"]
            else:
                row = dict(id=len(self.rows), values={})
                self.rows.append(row)
            row.update(revision=self.rev, name=op.get("name", row.get("name")))
            row["values"].update(op["values"])
            changes.append(dict(id=row["id"], revision=self.rev))
        self.rev += 1
        return dict(revision=self.rev, results=changes)

    def read(self, key, n=0):
        return self.base.read(self.rows[n], key)


class Tests(unittest.TestCase):
    def setUp(self):
        self.db = Store()
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.a = self.root / "A.txt"
        self.b = self.root / "B.txt"
        self.c = self.root / "C.txt"

    def scan(self, **opts):
        return index.scan(self.db, dict({"path": str(self.root), "auto": True}, **opts))

    def test_incremental(self):
        self.a.write_bytes(b"A" * 27)
        self.scan()
        self.assertEqual(self.db.read("fingerprint"), "1B")
        self.b.write_bytes(b"B" * 27)
        self.assertIn("完整校验 2", self.scan())
        for i, p in enumerate((self.a, self.b)):
            self.assertEqual(self.db.read("fingerprint", i), "1B:" + hashlib.sha256(p.read_bytes()).hexdigest().upper())
        self.c.write_bytes(self.a.read_bytes())
        self.assertIn("完整校验 1", self.scan())
        rev = self.db.rev
        self.assertEqual(self.db.read("path"), [str(self.a), str(self.c)])
        self.assertIn("完整校验 0", self.scan())
        self.assertEqual(self.db.rev, rev)
        self.c.unlink()
        self.scan()
        self.assertIn("丢失", self.db.read("status"))
        self.assertEqual(len(self.db.rows), 2)

    def test_empty(self):
        self.a.touch()
        self.scan()
        self.assertEqual(self.db.read("fingerprint"), "0")
        self.b.touch()
        self.scan()
        self.assertEqual(len(self.db.rows), 1)
        self.assertEqual(self.db.read("fingerprint"), "0:" + hashlib.sha256(b"").hexdigest().upper())

    def test_missing(self):
        self.a.write_bytes(b"old")
        self.scan()
        self.a.unlink()
        self.b.write_bytes(b"new")
        self.scan()
        self.scan()
        self.assertEqual(len(self.db.rows), 1)
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.assertEqual(len(self.db.read("pending")), 1)
        self.a.write_bytes(b"old")
        self.scan()
        self.assertNotIn(str(self.b), self.db.read("path"))

    def test_change(self):
        self.a.write_bytes(b"old")
        self.scan()
        self.a.write_bytes(b"newer")
        self.scan()
        self.assertEqual(self.db.read("fingerprint"), "3")
        entry = self.db.rows[0]["values"]["pending"][0]
        entry["text"] = json.dumps(dict(json.loads(entry["text"]), choice="replace"))
        self.scan()
        self.assertEqual(self.db.read("fingerprint"), "5")
        self.assertEqual(self.db.cleared, [0])
        self.assertFalse(self.db.read("pending"))

    def test_duplicate_changed(self):
        for p in (self.a, self.b):
            p.write_bytes(b"old")
        self.scan()
        self.b.write_bytes(b"changed")
        self.scan()
        entry = self.db.rows[0]["values"]["pending"][0]
        entry["text"] = json.dumps(dict(json.loads(entry["text"]), choice="new"))
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.assertEqual(self.db.read("path", 1), [str(self.b)])

    def test_guard(self):
        self.a.write_bytes(b"A")
        def review(*args):
            self.a.write_bytes(b"edited")
            return {"paused": False}
        with patch.object(self.db, "_request", review, create=True), self.assertRaises(ValueError):
            self.scan(auto=False)
        self.assertFalse(self.db.rows)

    def test_filter(self):
        self.a.touch()
        self.b.touch()
        (self.root / "hidden").mkdir()
        (self.root / "hidden" / "A.txt").touch()
        (self.root / "A.jpg").touch()
        self.scan(include="txt,jpg", exclude="jpg", pattern="^[a-z]", words="A,B", omit="B", folders="hidden")
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.assertEqual(len(self.db.rows), 1)

    def test_separate_roots(self):
        self.a.write_bytes(b"old")
        self.scan(path=str(self.a))
        self.a.unlink()
        self.b.write_bytes(b"new")
        self.scan(path=str(self.b))
        self.assertIn("丢失", self.db.read("status"))
        self.assertEqual(len(self.db.read("pending")), 1)
        self.b.unlink()
        self.scan(path=str(self.b))
        self.assertFalse(self.db.read("pending"))

    def test_stale_choice(self):
        self.a.write_bytes(b"one")
        self.scan()
        self.a.write_bytes(b"two2")
        self.scan()
        entry = self.db.rows[0]["values"]["pending"][0]
        entry["text"] = json.dumps(dict(json.loads(entry["text"]), choice="replace"))
        self.a.write_bytes(b"three")
        self.scan()
        self.assertEqual(self.db.read("fingerprint"), "3")
        self.assertNotIn("choice",json.loads(self.db.read("pending")[0]))

    def test_offline_collision(self):
        self.a.write_bytes(b"123")
        self.scan()
        self.a.unlink()
        self.b.write_bytes(b"123")
        self.scan()
        entry = self.db.rows[0]["values"]["pending"][0]
        entry["text"] = json.dumps(dict(json.loads(entry["text"]), choice="separate"))
        self.scan()
        self.assertEqual(len(self.db.rows), 2)
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.assertEqual(self.db.read("path", 1), [str(self.b)])
        self.assertNotIn("待处理",self.db.read("status"))

    def test_rename_and_copy(self):
        self.a.write_bytes(b"a")
        self.b.write_bytes(b"a")
        self.scan()
        self.a.rename(self.c)
        self.b.unlink()
        self.scan()
        self.assertEqual(self.db.rows[0]["name"], self.c.name)
        self.assertIn(str(self.c),self.db.read("path"))
        self.assertIn("丢失",self.db.read("status"))

    def test_missing_hash_changed(self):
        self.a.write_bytes(b"a")
        self.b.write_bytes(b"b")
        self.scan()
        first = self.db.read("fingerprint")
        self.a.write_bytes(b"longer")
        self.scan()
        self.assertEqual(self.db.read("fingerprint"),first)
        self.assertIn("待处理",self.db.read("status"))
