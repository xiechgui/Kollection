"""Run with python -B -m unittest test_index. Only temporary synthetic files."""
import hashlib
import json
import os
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
        self.assertIn("完整校验 2", self.scan())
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

    def decide(self, choice, n=0):
        entry = self.db.rows[n]["values"]["pending"][0]
        entry["text"] = json.dumps(dict(json.loads(entry["text"]), choice=choice))

    def test_same_timestamp_overwrite(self):
        self.a.write_bytes(b"aaa")
        self.b.write_bytes(b"bbb")
        self.scan()
        old = self.a.stat()
        self.a.write_bytes(b"xxx")
        os.utime(self.a, ns=(old.st_atime_ns, old.st_mtime_ns))
        self.c.write_bytes(b"aaa")
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.assertIn("待处理", self.db.read("status"))
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.a)])
        self.decide("new")
        self.scan()
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.c)])
        self.assertEqual(self.db.read("path", 2), [str(self.a)])
        self.assertFalse(self.db.read("pending"))

    def test_missing_directory_retains_decisions(self):
        folder = self.root / "photos"
        folder.mkdir()
        p = folder / "one"
        p.write_bytes(b"x")
        self.scan(path=str(folder))
        p.write_bytes(b"two")
        self.scan(path=str(folder))
        self.decide("replace")
        before = json.dumps(self.db.rows)
        folder.rename(self.root / "moved")
        with self.assertRaises(OSError):
            self.scan(path=str(folder), auto=False)
        self.assertEqual(before, json.dumps(self.db.rows))

    def test_incomplete_walk_never_commits(self):
        self.a.touch()
        self.scan()
        self.a.unlink()
        rev = self.db.rev
        def broken(path, onerror, **kw):
            onerror(PermissionError("denied"))
            return []
        with patch.object(index.os, "walk", broken), self.assertRaises(OSError):
            self.scan()
        self.assertEqual(self.db.rev, rev)

    def test_root_lost_during_review(self):
        folder = self.root / "photos"
        folder.mkdir()
        (folder / "one").touch()
        self.scan(path=str(folder))
        (folder / "one").unlink()
        def review(*args):
            folder.rename(self.root / "gone")
            return {"paused": False}
        with patch.object(self.db, "_request", review, create=True), self.assertRaises(OSError):
            self.scan(path=str(folder), auto=False)
        self.assertEqual(self.db.read("status"), ["正常"])

    def test_interrupted_transfer(self):
        files = [self.root / f"{i:03d}" for i in range(151)]
        for n, p in enumerate(files):
            p.write_bytes(b"x" * (n + 1))
        self.scan()
        files[-1].write_bytes(files[0].read_bytes())
        self.scan()
        self.decide("new", 150)
        for p in files[1:-1]:
            p.unlink()
        calls = []
        write = self.db.commands
        def cut(batch, revision):
            calls.append([op["id"] for op in batch])
            if len(calls) == 2:
                raise InterruptedError()
            return write(batch, revision)
        with patch.object(self.db, "commands", cut), self.assertRaises(InterruptedError):
            self.scan()
        self.assertTrue({0, 150}.issubset(calls[0]))
        self.scan()
        rev = self.db.rev
        self.scan()
        self.assertEqual(self.db.rev, rev)
        paths = [p for n in range(151) for p in self.db.read("path", n)]
        self.assertEqual(paths.count(str(files[-1])), 1)
        self.assertEqual(self.db.read("path"), [str(files[0]), str(files[-1])])

    def test_repair_duplicate_paths(self):
        self.a.write_bytes(b"aaa")
        self.b.write_bytes(b"bbbb")
        self.scan()
        self.b.write_bytes(self.a.read_bytes())
        self.scan()
        self.decide("new", 1)
        # Older partial commit: both the previous owner and a matching digest
        # already have a location; the target also has a duplicated slot.
        vals = self.db.rows[0]["values"]
        vals["fingerprint"][0]["text"] = "3:" + hashlib.sha256(b"aaa").hexdigest().upper()
        loc = dict(json.loads(self.db.read("locations")[0]), path=str(self.b), **index.stamp(self.b.stat()))
        vals["locations"].extend([dict(text=json.dumps(loc))] * 2)
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.a), str(self.b)])
        self.assertFalse(self.db.read("path", 1))
        self.assertFalse(self.db.read("pending", 1))

    def test_unreadable_same_size_after_path_decision(self):
        for choice in ("new", "replace"):
            with self.subTest(choice=choice):
                self.db = Store()
                self.a.write_bytes(b"4444")
                self.b.write_bytes(b"55555")
                self.scan()
                self.b.unlink()
                self.a.write_bytes(b"hello")
                self.scan()
                self.decide(choice)
                self.scan()
                owner = 0 if choice == "replace" else 2
                self.assertEqual(self.db.read("size", owner), 5)
                self.assertEqual(self.db.read("path", owner), [str(self.a)])
                self.assertEqual(self.db.read("path", 1), [str(self.b)])
                self.assertTrue(self.db.read("fingerprint", owner).startswith("5:"))
                self.assertFalse(self.db.read("pending"))
                rev = self.db.rev
                self.scan()
                self.assertEqual(self.db.rev, rev)

    def test_independent_plans(self):
        self.a.write_bytes(b"foo")
        self.b.write_bytes(b"text")
        def plan(path, **kw):
            return dict(mode="手动", interval=60, path=str(path), **kw)
        self.db.settings = lambda: dict(plans=[plan(self.a), plan(self.b, auto=True), plan(self.c, pattern="[")])
        states = {}
        def post(method, route, data):
            i = data["plan"]
            confirm = states.get(i) == "review" and data["state"] == "review"
            if confirm:
                self.assertEqual(self.db.read("path"), [str(self.b)])
                self.assertEqual(states[3], "failed")
            states[i] = data["state"]
            return dict(confirmed=confirm)
        self.db._request = post
        with patch.object(index.time, "sleep", return_value=None), self.assertRaises(ValueError):
            index.run(self.db)
        self.assertEqual(states, {1:"completed", 2:"completed", 3:"failed"})
        self.assertEqual(len(self.db.rows), 2)

    def test_detached_relink(self):
        self.a.write_bytes(b"one")
        self.scan()
        for field in ("locations","path"):
            self.db.rows[0]["values"][field] = []
        self.a.rename(self.c)
        self.b.write_bytes(b"two")
        self.scan(path=str(self.b))
        self.assertEqual(self.db.read("fingerprint", 1), "3")
        self.db.rows[0]["values"]["pending"] = [dict(text=json.dumps(
            dict(path=str(self.c), reason="relink", choice="relink")))]
        self.scan()
        self.assertEqual(self.db.read("path"), [str(self.c)])
        self.assertFalse(self.db.read("pending"))

    def test_corrupt_row_isolated(self):
        self.a.write_bytes(b"one")
        self.scan()
        x = self.db.rows[0]["values"]["locations"][0]
        for invalid in ["bad", "{}", "[1]"]:
            x["text"] = invalid
            self.b.write_bytes(b"two")
            self.c.write_bytes(b"four")
            self.scan()
            self.assertEqual(len(self.db.rows), 2)
            self.assertEqual(x["text"], invalid)
            self.assertEqual(self.db.read("path", 1), [str(self.c)])
