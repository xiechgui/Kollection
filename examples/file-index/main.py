"""External, read-only filesystem indexer. All state lives in the selected library."""
import ctypes
import hashlib
import json
import os
import re
import stat
import time
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path

from kollection import APIError, Client, log

def norm(p):
    return os.path.normcase(os.path.normpath(str(p)))


def identity(s):
    birth = getattr(s, "st_birthtime_ns", s.st_ctime_ns)
    return f"{s.st_dev}:{s.st_ino}:{birth}" if s.st_ino else ""


def signature(s):
    return f"{identity(s)}:{s.st_size}:{s.st_mtime_ns}"


def normal_file(p):
    s = p.lstat()
    if not stat.S_ISREG(s.st_mode) or getattr(s, "st_file_attributes", 0) & 0x401400:
        raise ValueError("link or non-regular file")
    return s


def stamp(s):
    return dict(sig=signature(s), size=s.st_size,
                created=datetime.fromtimestamp(getattr(s, "st_birthtime", s.st_ctime), timezone.utc).isoformat(),
                modified=datetime.fromtimestamp(s.st_mtime, timezone.utc).isoformat())


def digest(path, sig, client):
    h = hashlib.sha256()
    with path.open("rb") as src:
        if signature(os.fstat(src.fileno())) != sig:
            raise ValueError("changed before reading")
        for n, block in enumerate(iter(lambda: src.read(2 << 20), b"")):
            h.update(block)
            if n % 64 == 63:
                client.progress(message=f"完整校验 · {(n+1)*2} MiB")
    if signature(normal_file(path)) != sig:
        raise ValueError("changed during read")
    return h.hexdigest().upper()


def parts(value):
    return {x.strip().lower().replace("\\", "/") for x in re.split("[,，;\n]", value or "") if x.strip()}


class Rules:
    def __init__(self, conf):
        self.root = Path(os.path.abspath(conf["path"]))
        self.deep = conf.get("recursive", True)
        self.folders = parts(conf.get("folders"))
        self.include, self.exclude = ({v.lstrip(".") for v in parts(conf.get(k))} for k in ("include", "exclude"))
        self.words, self.omit = (parts(conf.get(k)) for k in ("words", "omit"))
        self.pattern = re.compile(conf.get("pattern") or "", re.I)
        self.minimum, self.maximum = ((conf.get(k) or 0) << 20 for k in ("minMiB", "maxMiB"))
        if self.maximum and self.minimum > self.maximum:
            raise ValueError("size range")
        self.errors = 0

    def accept(self, path, size):
        ext, name = path.suffix[1:].lower(), path.name.lower()
        return (size >= self.minimum and (not self.maximum or size <= self.maximum)
                and ext not in self.exclude and (not self.include or ext in self.include)
                and (not self.words or any(w in name for w in self.words))
                and not any(w in name for w in self.omit) and self.pattern.search(path.name))

    def contains(self, path):
        if path == self.root:
            return True
        if not path.is_relative_to(self.root):
            return False
        parent = path.relative_to(self.root).parent
        if not self.deep and parent.parts:
            return False
        return all(p.name.lower() not in self.folders and p.as_posix().lower() not in self.folders
                   for p in (parent, *parent.parents) if p.parts)

    def files(self):
        def error(exc):
            raise exc
        if not self.root.is_dir():
            if self.root.exists():
                yield self.root
            return
        if self.root.is_symlink() or getattr(self.root.lstat(), "st_file_attributes", 0) & 0x400:
            raise ValueError("reparse root")
        for folder, dirs, files in os.walk(self.root, onerror=error, followlinks=False):
            safe = []
            if self.deep:
                for name in dirs:
                    p = Path(folder)/name
                    try:
                        if (self.contains(p/"_") and not p.is_symlink()
                                and not getattr(p.lstat(), "st_file_attributes", 0) & 0x401400):
                            safe.append(name)
                    except OSError as exc:
                        error(exc)
            dirs[:] = sorted(safe)
            for name in sorted(files):
                yield Path(folder)/name


def volumes():
    result = {}
    if hasattr(os, "listvolumes"):
        try:
            for vol in os.listvolumes():
                for mount in os.listmounts(vol):
                    if Path(mount).anchor == mount:
                        result[norm(mount)] = vol
        except OSError:
            pass
    return result


def encode(entries):
    return [json.dumps(x, ensure_ascii=False, separators=(",", ":")) for x in entries]


def decode_record(raw, pending=False):
    x = json.loads(raw)
    def strings(*keys):
        return all(isinstance(x.get(k), str) and x[k] for k in keys)
    if not isinstance(x, dict) or not strings("path") or not Path(x["path"]).is_absolute():
        raise ValueError("bad path record")
    if pending:
        if not strings("reason") or (x.get("choice") != "relink" and not strings("sig")):
            raise ValueError("bad decision")
    elif (not strings("vol", "state", "sig", "created", "modified")
          or type(x.get("size")) is not int or x["size"] < 0):
        raise ValueError("bad location")
    return x


class Record:
    def __init__(self, base, row=None, size=None):
        self.base, self.row = base, row
        self.size = base.read(row, "size") if row else size
        self.fp = base.read(row, "fingerprint") if row else f"{size:X}"
        self.locs = [decode_record(s) for s in base.read(row, "locations")] if row else []
        self.pending = [decode_record(s, True) for s in base.read(row, "pending")] if row else []
        self.before = self.snapshot() if row else None
        self.original_keys = {norm(x["path"]) for x in self.locs + self.pending}
        self.locs = list({norm(x["path"]): x for x in self.locs}.values())

    def snapshot(self):
        return (self.fp, encode(self.locs), encode(self.pending))

    def operation(self):
        if self.snapshot() == self.before:
            return
        states = {x["state"] for x in self.locs}
        if len(self.locs) > 1:
            states.add("重复")
        if self.pending:
            states.add("待处理")
        values = dict(fingerprint=self.fp, size=self.size, path=[x["path"] for x in self.locs],
                      status=sorted(states or {"丢失"}), locations=encode(self.locs), pending=encode(self.pending))
        first = next((x for x in self.locs if x["state"] == "正常"), None)
        if first:
            p = Path(first["path"])
            values.update(filename=p.name, extension=p.suffix[1:].lower() or None,
                          created=first["created"], modified=first["modified"])
        if self.row:
            op = dict(op="item.update", id=self.row["id"], revision=self.row["revision"])
            if first and self.row["name"] == self.base.read(self.row, "filename"):
                op["name"] = p.name
        else:
            op = dict(op="item.create", tags=[self.base.tag], name=p.name)
        op["values"] = self.base.values(values)
        return op


class Index:
    def __init__(self, client):
        self.client, self.base = client, client.binding("file")
        self.records, self.lengths, self.paths, self.issues = [], defaultdict(set), {}, {}
        self.verified, self.unverified = {}, defaultdict(set)
        self.changed = set()
        self.checked = {}
        self.blocked, self.damaged = set(), set()
        self.guards, self.drives = {}, volumes()
        self.hashed = self.copies = self.added = 0
        self.revision = client.query(limit=1, select={"fields": ["id"]})["revision"]
        fields = [self.base.field(k) for k in ("path","filename","size","fingerprint","locations","pending")]
        for row in self.base.items(select={"fields": ["id", "name", "revision", "tags"],
                                           "properties": fields}, limit=200, stream=True):
            if not self.base.read(row, "fingerprint") or self.base.read(row, "size") is None:
                continue
            try:
                record = Record(self.base, row)
            except (ValueError, TypeError, KeyError, RecursionError):
                self.damaged.add(self.base.read(row, "size"))
                self.blocked.update(norm(x) for x in self.base.read(row, "path"))
                log(f"路径记录异常，已保留原值 · 对象 {row['id']}")
                continue
            self.register(record)
            for x in record.locs[:]:
                key = norm(x["path"])
                if key in self.paths:
                    # Replay an interrupted move from the original decision.
                    other, old = self.paths[key]
                    def moving(r):
                        return any(norm(i["path"]) == key and i.get("choice") == "new"
                                   for i in r.pending)
                    if moving(record) == moving(other):
                        log("路径归属冲突，请先复核重复的文件对象")
                        raise ValueError("ambiguous path ownership")
                    if moving(other):
                        record.locs.remove(x)
                        continue
                    other.locs.remove(old)
                self.paths[key] = (record, x)
            for x in record.pending:
                self.issues[norm(x["path"])] = (record, x)

    def register(self, record):
        self.records.append(record)
        self.track(record)

    def track(self, record):
        if record.row and not record.locs and ":" not in record.fp:
            return
        self.lengths[record.size].add(record)
        if ":" in record.fp:
            self.verified[record.fp] = record
        else:
            self.unverified[record.size].add(record)

    def untrack(self, record):
        self.lengths[record.size].discard(record)
        self.unverified[record.size].discard(record)
        if self.verified.get(record.fp) is record:
            del self.verified[record.fp]

    def volume(self, p):
        return self.drives.get(norm(p.anchor), norm(p.anchor))

    def root_identity(self):
        p = self.root
        try:
            s = p.lstat()
        except (FileNotFoundError, NotADirectoryError):
            # Only an explicitly indexed single file may be missing here.
            if not self.single_file:
                raise
            parent = p.parent.stat()
            return ("missing", parent.st_dev, parent.st_ino)
        if stat.S_ISLNK(s.st_mode) or getattr(s, "st_file_attributes", 0) & 0x400:
            raise ValueError("reparse root")
        return (stat.S_IFMT(s.st_mode), s.st_dev, s.st_ino)

    def check_root(self):
        if self.root_identity() != self.origin:
            raise OSError("scan root changed")

    def check_locations(self, rules):
        self.root = rules.root
        self.single_file = norm(self.root) in self.paths or norm(self.root) in self.issues
        self.origin = self.root_identity()
        # Resolve stale candidates only inside a reachable, explicitly scanned scope.
        for _, issue in list(self.issues.values()):
            p = Path(issue["path"])
            if issue.get("choice") == "relink" or not rules.contains(p) or not Path(p.anchor).is_dir():
                continue
            try:
                p.lstat()
            except (FileNotFoundError, NotADirectoryError):
                self.dismiss(p)
            except OSError:
                pass
        for record, x in self.paths.values():
            p = Path(x["path"])
            # A volume GUID remains stable when Windows assigns a new drive letter.
            if x["vol"] != self.volume(p):
                mount = next((m for m, v in self.drives.items() if v == x["vol"]), None)
                if not mount:
                    x["state"] = "离线"
                    continue
                candidate = Path(mount)/p.relative_to(p.anchor)
                try:
                    if norm(candidate) not in self.paths and signature(normal_file(candidate)) == x["sig"]:
                        x.update(path=str(candidate), state="正常")
                        self.guards[candidate] = x["sig"]
                        continue
                except (ValueError, OSError):
                    pass
                x["state"] = "离线"
                continue
            if not rules.contains(p):
                continue
            try:
                if norm(p) in self.issues:
                    x["state"] = "待处理"
                elif signature(normal_file(p)) == x["sig"]:
                    x["state"] = "正常"
                    self.dismiss(p)
                else:
                    x["state"] = "待处理"
            except (FileNotFoundError, NotADirectoryError):
                x["state"] = "丢失" if Path(p.anchor).is_dir() else "离线"
            except (ValueError, OSError):
                x["state"] = "读取失败"
        self.paths = {norm(x["path"]): (r, x) for r in self.records for x in r.locs}

    def dismiss(self, path):
        found = self.issues.pop(norm(path), None)
        if found:
            found[0].pending.remove(found[1])

    def defer(self, record, loc, reason, fp=None):
        self.dismiss(loc["path"])
        issue = dict(path=loc["path"], sig=loc["sig"], reason=reason, fp=fp)
        record.pending.append(issue)
        self.issues[norm(loc["path"])] = (record, issue)

    def full(self, loc):
        path = Path(loc["path"])
        key = (norm(path), loc["sig"])
        if key in self.checked:
            return self.checked[key]
        sha = digest(path, loc["sig"], self.client)
        self.hashed += 1
        self.guards[path] = loc["sig"]
        self.checked[key] = f"{loc['size']:X}:{sha}"
        return self.checked[key]

    def confirm_match(self, record):
        # An unchanged timestamp is not proof when attaching a new copy.
        for slot in record.locs:
            path = Path(slot["path"])
            if self.volume(path) != slot["vol"]:
                slot["state"] = "离线"
                continue
            try:
                s = normal_file(path)
                if signature(s) != slot["sig"] or norm(path) in self.issues:
                    slot["state"] = "待处理"
                    return False
                actual = self.full(slot)
                if actual != record.fp:
                    slot["state"] = "待处理"
                    self.defer(record, slot, "同路径文件变化", actual)
                    return False
                slot["state"] = "正常"
            except (FileNotFoundError, NotADirectoryError):
                slot["state"] = "丢失"
            except (ValueError, OSError):
                slot["state"] = "读取失败"
                return False
        return True

    def upgrade(self, record):
        if ":" in record.fp:
            return True
        for loc in record.locs:
            p = Path(loc["path"])
            if self.volume(p) != loc["vol"]:
                loc["state"] = "离线"
                continue
            try:
                if signature(normal_file(p)) != loc["sig"]:
                    loc["state"] = "待处理"
                    continue
                fp = self.full(loc)
                self.untrack(record)
                record.fp = fp
                self.track(record)
                loc["state"] = "正常"
                return True
            except (FileNotFoundError, NotADirectoryError):
                loc["state"] = "丢失" if Path(p.anchor).is_dir() else "离线"
            except (ValueError, OSError):
                loc["state"] = "读取失败"
        return False

    def visit(self, p, s):
        key = norm(p)
        loc = dict(path=str(p), state="正常", vol=self.volume(p), **stamp(s))
        prev, slot = self.paths.get(key, (None, None))
        owner, issue = self.issues.get(key, (None, {}))
        if key in self.blocked or s.st_size in self.damaged:
            raise ValueError("isolated damaged record")
        if issue.get("choice") == "relink" and not owner.locs:
            if prev or owner.size != s.st_size:
                issue["reason"] = "路径已占用或大小不符，请撤销后重新选择"
                return
            fp = self.full(loc)
            if (":" in owner.fp and fp != owner.fp) or self.verified.get(fp, owner) is not owner:
                issue["reason"] = "内容不符或已有相同对象，请撤销后重新选择"
                return
            self.dismiss(p)
            self.untrack(owner)
            owner.fp = fp
            owner.locs.append(loc)
            self.track(owner)
            self.paths[key] = (owner, loc)
            return
        agreed = issue.get("sig") == loc["sig"]
        choice = issue.get("choice") if agreed else None
        fp = self.full(loc) if agreed and issue.get("fp") else None
        if fp and fp != issue["fp"]:
            choice = None
        if prev:
            if slot["vol"] != loc["vol"]:
                self.defer(prev, loc, "盘符已被其他磁盘占用")
                return
            if slot["sig"] == loc["sig"] and not issue:
                return
            if prev.size == s.st_size and ":" in prev.fp:
                fp = fp or self.full(loc)
                if fp == prev.fp:
                    slot.update(loc)
                    self.dismiss(p)
                    self.guards[p] = loc["sig"]
                    return
            if choice not in ("replace", "new") or (choice == "replace" and len(prev.locs) != 1):
                self.defer(prev, loc, "同路径文件变化", fp)
                return
        candidates = self.lengths[s.st_size]
        match = unknown = None
        if len(candidates) > int(choice == "replace" and prev in candidates):
            fp = fp or self.full(loc)
            # Only records with missing digests require work, even in a large equal-size group.
            for other in list(self.unverified[s.st_size]):
                if other is not prev and other.locs and not self.upgrade(other):
                    unknown = other
            match = self.verified.get(fp)
            if match is prev:
                match = None
        if match and not self.confirm_match(match):
            if not prev:
                self.defer(match, loc, "等待原路径复核", fp)
            return
        # An explicit path decision never authorizes linking an unreadable
        # third object. Keep it independent and use the fresh full digest.
        if not match and unknown and not prev and choice != "separate":
            if choice == "link" and owner == unknown and len(unknown.locs) == 1 and unknown.locs[0]["state"] in ("丢失", "离线"):
                match = unknown
                self.untrack(match)
                match.fp = fp
                self.track(match)
                match.locs.clear()
            else:
                self.defer(unknown, loc, "旧文件无法校验", fp)
                return
        if choice == "replace" and match:
            self.defer(prev, loc, "内容已在其他对象中", fp)
            return
        self.dismiss(p)
        self.guards[p] = loc["sig"]
        if prev:
            prev.locs.remove(slot)
            if choice == "replace":
                self.untrack(prev)
                self.changed.add(prev.row["id"])
                prev.size, prev.fp = s.st_size, fp or f"{s.st_size:X}"
                match = prev
        if not match:
            match = Record(self.base, size=s.st_size)
            match.fp = fp or match.fp
            self.register(match)
            self.added += 1
        elif match != prev:
            self.copies += 1
            match.locs[:] = [x for x in match.locs if not (x["state"] == "丢失" and
                             x["sig"] == loc["sig"] and x["vol"] == loc["vol"] and s.st_ino)]
        match.locs[:] = [x for x in match.locs if norm(x["path"]) != key]
        match.locs.append(loc)
        if choice == "replace":
            self.track(match)
        self.paths[key] = (match, loc)

    def write(self, batch):
        self.check_root()
        receipt = self.client.commands(batch, revision=self.revision)
        self.revision = receipt["revision"]
        for change in receipt["results"]:
            if change["id"] in self.changed:
                self.client.preview(change["id"], change["revision"], None)

    def batches(self):
        # Connect all edits touching the same path, including pending claims.
        # No transaction boundary may cut an ownership transfer or a chain.
        parent, claims, final, edits = {}, {}, set(), {}
        def find(r):
            while parent[r] is not r:
                parent[r] = parent[parent[r]]
                r = parent[r]
            return r
        for r in self.records:
            for loc in r.locs:
                key = norm(loc["path"])
                if key in final:
                    raise ValueError("duplicate path")
                final.add(key)
            op = r.operation()
            if not op:
                continue
            if r.row and r.row["id"] in self.changed:
                for field in globals().get("kollection", {}).get("derived", []):
                    op["values"][field] = []
            edits[r] = op
            parent[r] = r
            keys = r.original_keys | {norm(x["path"]) for x in r.locs + r.pending}
            for key in keys:
                parent[find(r)] = find(claims.setdefault(key, r))
        groups = defaultdict(list)
        for r, op in edits.items():
            groups[find(r)].append(op)
        batch, size = [], 0
        for group in groups.values():
            length = len(json.dumps(group))
            if len(group) > 200 or length > 2000000:
                log("关联路径变更超出单次事务上限，请缩小扫描范围后重试")
                raise ValueError("transfer exceeds atomic batch")
            if batch and (len(batch) + len(group) > 150 or size + length > 1400000):
                yield batch
                batch, size = [], 0
            batch.extend(group)
            size += length
        if batch:
            yield batch

    def commit(self, auto, skipped, review=None):
        batches = list(self.batches())
        count = sum(map(len, batches))
        summary = (f"新增 {self.added} · 合并路径 {self.copies} · 完整校验 {self.hashed} · "
                   f"待处理 {len(self.issues)} · 跳过 {skipped}")
        missing = any(x["state"] == "丢失" for r in self.records
                      if r.before and r.snapshot() != r.before for x in r.locs)
        if count and not auto and (self.guards or missing):
            message = f"共 {count} 个对象 · {summary}"
            if review:
                digest = hashlib.sha256(json.dumps(batches, sort_keys=True).encode()).hexdigest()
                if not review(digest, message):
                    return None
            while not review and self.client._request("POST", "tasks/progress", {"review": True, "message": message})["paused"]:
                time.sleep(.5)
        self.check_root()
        for p, sig in self.guards.items():
            if signature(normal_file(p)) != sig:
                raise ValueError("changed after review")
        for batch in batches:
            self.write(batch)
        self.client.progress(count, count, summary)
        log(summary)
        return summary


def scan(client, conf, review=None):
    rules = Rules(conf)
    client.progress(message="正在读取已有文件索引")
    index = Index(client)
    index.check_locations(rules)
    for n, p in enumerate(rules.files()):
        if n % 250 == 0:
            client.progress(message=f"正在扫描 · {n} 个文件")
        try:
            s = normal_file(p)
            if rules.accept(p, s.st_size) or norm(p) in index.paths:
                index.visit(p, s)
        except (OSError, ValueError, OverflowError):
            rules.errors += 1
    index.check_root()
    return index.commit(conf.get("auto"), rules.errors, review)


class Watch:
    def __init__(self, conf):
        self.conf, self.due, self.handle = conf, 0, None
        if conf.get("mode") == "实时" and os.name == "nt":
            self.api = ctypes.windll.kernel32
            find = self.api.FindFirstChangeNotificationW
            find.restype = ctypes.c_void_p
            root = Path(conf["path"])
            handle = find(str(root if root.is_dir() else root.parent), int(conf["recursive"]), 0x1B)
            if handle and handle != ctypes.c_void_p(-1).value:
                self.handle = ctypes.c_void_p(handle)
            else:
                log("目录通知不可用，改用定时复查")

    def ready(self):
        now = time.monotonic()
        if self.handle and self.api.WaitForSingleObject(self.handle, 0) == 0:
            self.api.FindNextChangeNotification(self.handle)
            self.due = min(self.due, now + 1)
        return now >= self.due

    def close(self):
        if self.handle:
            self.api.FindCloseChangeNotification(self.handle)


def run(client):
    conf = client.settings()
    planned = "plans" in conf
    jobs = {i: Watch(c) for i, c in enumerate(conf.get("plans", [conf]), 1)}
    waiting, failures, finished = {}, set(), set()

    def report(i, state, message):
        if planned:
            return client._request("POST", "tasks/progress", dict(
                plan=i, state=state, message=message[:160])).get("confirmed", False)

    try:
        while jobs:
            for i, job in list(jobs.items()):
                prior = waiting.get(i)
                if prior:
                    if not report(i, "review", prior[1]):
                        continue
                    del waiting[i]
                elif not job.ready():
                    continue

                def review(digest, message):
                    if prior and prior[0] == digest:
                        return True
                    waiting[i] = (digest, message)
                    report(i, "review", message)
                    return False

                try:
                    report(i, "running", "正在扫描")
                    result = scan(client, job.conf, review if planned else None)
                    if result is None:
                        continue
                    report(i, "completed", result)
                    failures.discard(i)
                    finished.add(i)
                except (OSError, ValueError, re.error, APIError) as err:
                    if isinstance(err, APIError) and err.status != 409:
                        raise
                    reason = ("库已修改，请重新扫描" if isinstance(err, APIError) else
                              "正则表达式无效" if isinstance(err, re.error) else
                              "扫描位置不可访问或目录读取失败" if isinstance(err, OSError) else
                              "文件发生变化或筛选规则无效")
                    failures.add(i)
                    finished.discard(i)
                    log(f"方案 {i} · {reason}")
                    report(i, "failed", reason)
                    if not planned and job.conf["mode"] == "手动":
                        client.progress(message=reason)
                        raise
                if job.conf["mode"] == "手动":
                    jobs.pop(i).close()
                job.due = time.monotonic() + job.conf["interval"]
            if planned or jobs:
                client.progress(message=f"成功 {len(finished)} · 失败 {len(failures)} · 等待确认 {len(waiting)} · 活动方案 {len(jobs)}")
            if jobs:
                time.sleep(1)
        if failures:
            raise ValueError("incomplete scan")
    finally:
        for job in jobs.values():
            job.close()


if __name__ == "__main__":
    run(Client())
