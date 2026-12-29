"""Shared by the external importer packages. No file writes."""
import hashlib
import json
import os
import stat
import subprocess
import time
from collections import defaultdict
from datetime import datetime, timezone
from pathlib import Path

from kollection import APIError, Client, log

client = Client()
base, media = client.binding("file"), client.binding("media")
settings = client.settings()


def tool(exe, *args):
    command = [str(Path(kollection["tools"]) / (exe + ".exe")), "-v", "error",
               "-protocol_whitelist", "file,pipe", *map(str, args)]
    return subprocess.run(command, check=True, timeout=45, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, stdin=subprocess.DEVNULL,
                          creationflags=subprocess.CREATE_NO_WINDOW).stdout


def probe(path):
    raw = tool("ffprobe", "-show_streams", "-show_format", "-of", "json", path)
    data = json.loads(raw)
    streams = data.get("streams", [])
    video = next((s for s in streams if s.get("codec_type") == "video"
                  and not s.get("disposition", {}).get("attached_pic")), None)
    if not video or not video.get("width") or not video.get("height"):
        raise ValueError("no picture")
    return video, streams, data.get("format", {})


def frame(path, seek=None):
    args = ["-ss", str(seek)] if seek else []
    return tool("ffmpeg", *args, "-i", path, "-map", "0:v:0", "-frames:v", "1",
                "-vf", "scale=320:-2", "-threads", "1", "-c:v", "mjpeg",
                "-f", "image2pipe", "pipe:1")


def norm(p):
    return os.path.normcase(os.path.normpath(str(p)))


def identity(s):
    birth = getattr(s, "st_birthtime_ns", s.st_ctime_ns)
    return f"{s.st_dev}:{s.st_ino}:{birth}" if s.st_ino else ""


def signature(s):
    return f"{identity(s)}:{s.st_size}:{s.st_mtime_ns}"


def normal_file(p):
    s = p.lstat()
    if not stat.S_ISREG(s.st_mode) or getattr(s, "st_file_attributes", 0) & 0x400:
        raise ValueError("link or non-regular file")
    return s


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as src:
        for n, block in enumerate(iter(lambda: src.read(1024 * 1024), b"")):
            h.update(block)
            if n % 128 == 127:
                client.progress(message=f"正在校验 · {n+1} MiB")
    return h.hexdigest()


def absent(path):
    try:
        Path(path).lstat()
    except FileNotFoundError:
        return True
    except OSError:
        pass
    return False


def walk(root, errors):
    if root.is_file():
        yield root
        return
    if not root.is_dir():
        raise OSError("offline")
    def skipped(_):
        errors.append(1)
    for folder, dirs, files in os.walk(root, onerror=skipped, followlinks=False):
        safe = []
        if settings["recursive"]:
            for name in dirs:
                try:
                    if not getattr((Path(folder)/name).lstat(), "st_file_attributes", 0) & 0x400:
                        safe.append(name)
                except OSError:
                    skipped(None)
        dirs[:] = sorted(safe)
        for name in sorted(files):
            yield Path(folder)/name


def review(message):
    log(message)
    data = {"review": True, "message": message[:160]}
    while client._request("POST", "tasks/progress", data)["paused"]:
        time.sleep(0.6)


def scan(root, extensions, inspect):
    revision = client.query(limit=1, select={"fields":["id"]})["revision"]
    known, identities, hashes = {}, defaultdict(list), defaultdict(set)
    fields = [base.field(k) for k in ("identity","path","sha","status","signature","filename")]
    client.progress(message="正在读取已有文件索引")
    for row in base.items(select={"fields":["id","name","revision","tags"], "properties":fields}, limit=200):
        path = base.read(row,"path")
        if not path:
            continue
        key = norm(path)
        known[key] = row
        identities[base.read(row,"identity")].append(key)
        sha = base.read(row,"sha")
        if sha:
            hashes[sha].add(key)
    errors, found, todo = [], set(), []
    moved = added = modified = unchanged = missing = duplicates = 0
    for path in walk(root, errors):
        if path.suffix.lower() not in extensions:
            continue
        if len(found) % 100 == 0:
            client.progress(len(found), message="正在扫描文件")
        key = norm(path)
        if key in found:
            continue
        found.add(key)
        try:
            s = normal_file(path)
            sig = signature(s)
            row = known.get(key)
            if not row and identity(s):
                candidates = identities[identity(s)]
                if len(candidates) == 1 and candidates[0] not in found and absent(candidates[0]) and Path(candidates[0]).anchor.lower()==path.anchor.lower():
                    old = candidates[0]
                    row = known[old]
                    found.add(old)
                    hashes[base.read(row,"sha")].discard(old)
            if row and media.tag not in row["tags"]:
                errors.append(1)
                continue
            same = row and sig == base.read(row,"signature")
            sha = base.read(row,"sha") if same else None
            if same and str(path)==base.read(row,"path") and base.read(row,"status") in ("正常","重复") and (sha or not settings["hash"]):
                unchanged += 1
                continue
            if settings["hash"] and not sha:
                sha = digest(path)
            duplicate = bool(sha and hashes[sha] - {key})
            if row and base.read(row,"sha")!=sha:
                hashes[base.read(row,"sha")].discard(key)
            if sha:
                hashes[sha].add(key)
            if duplicate:
                duplicates += 1
            if not row:
                added += 1
            elif str(path)!=base.read(row,"path"):
                moved += 1
            else:
                modified += 1
            todo.append((path,sig,row,sha,duplicate))
        except (OSError,ValueError):
            errors.append(1)
    if not root.exists():
        raise FileNotFoundError("scan root disconnected")
    if root.is_dir() and not errors:
        for key,row in known.items():
            if key in found or media.tag not in row["tags"] or base.read(row,"status")=="丢失":
                continue
            path = Path(base.read(row,"path"))
            if not path.is_relative_to(root) or (not settings["recursive"] and path.parent != root):
                continue
            if absent(path):
                missing += 1
                todo.append((path,None,row,None,False))
    summary = (f"新增 {added} · 更新 {modified} · 移动 {moved} · 丢失 {missing} · "
               f"未变 {unchanged} · 其中重复 {duplicates} · 跳过 {len(errors)}")
    if not todo:
        client.progress(message=summary)
        log(summary)
        return
    names = '、'.join(x[0].name for x in todo[:3])
    review(summary+" · "+names[:64]+("…" if len(todo)>3 or len(names)>64 else ""))
    failed = done = no_thumb = 0
    for i,(path,sig,row,sha,duplicate) in enumerate(todo):
        if i%10==0:
            client.progress(i,len(todo),f"正在索引 · {path.name[:85]}")
        thumb = None
        if not sig:
            if not root.is_dir() or not absent(path):
                continue
            values = base.values({"status":"丢失"})
        else:
            try:
                s = normal_file(path)
                if signature(s)!=sig:
                    failed += 1
                    continue
                state = "重复" if duplicate else "正常"
                try:
                    metadata,thumb = inspect(path)
                except (OSError, ValueError, subprocess.SubprocessError, IndexError, OverflowError):
                    state,metadata = "读取失败",{}
                    failed += 1
                if signature(normal_file(path))!=sig:
                    failed += 1
                    continue
                values = base.values(dict(filename=path.name,path=str(path),size=s.st_size,
                    extension=path.suffix[1:].lower(),sha=sha,identity=identity(s) or None,
                    signature=sig,status=state,
                    created=datetime.fromtimestamp(getattr(s,"st_birthtime",s.st_ctime),timezone.utc),
                    modified=datetime.fromtimestamp(s.st_mtime,timezone.utc)))
                values.update(media.values({k:metadata.get(k) for k in media._fields}))
            except (OSError, ValueError, OverflowError):
                failed += 1
                continue
        if row:
            op = dict(op="item.update",id=row["id"],revision=row["revision"],values=values)
            if row["name"] == base.read(row,"filename"):
                op["name"] = path.name
        else:
            op = dict(op="item.create",tags=[media.tag],name=path.name,values=values)
        receipt = client.commands([op], revision=revision)
        revision = receipt["revision"]
        change = receipt["results"][0]
        done += 1
        if sig:
            try:
                client.preview(change["id"], change["revision"], thumb or None)
                if not thumb:
                    no_thumb += 1
            except APIError as e:
                if e.status not in (400,413):
                    raise
                client.preview(change["id"], change["revision"], None)
                no_thumb += 1
    result = f"已写入 {done} · 读取异常 {failed} · 无缩略图 {no_thumb} · 跳过 {len(errors)}"
    log(result)
    client.progress(len(todo),len(todo),result)


def run_import(extensions, inspect):
    root = Path(os.path.abspath(settings["path"]))
    if root.is_file() and root.suffix.lower() not in extensions:
        log("文件格式不受此插件支持")
        raise ValueError("unsupported extension")
    while True:
        if not root.exists():
            log("扫描位置不可访问，未标记文件丢失")
            if not settings["watch"]:
                raise FileNotFoundError()
        else:
            try:
                scan(root, extensions, inspect)
            except APIError as e:
                log("库已变化，请重新扫描" if e.status==409 else f"接口错误 {e.status} · {e.code}")
                raise
        if not settings["watch"]:
            break
        for n in range(settings["interval"], 0, -1):
            client.progress(message=f"监控中 · {n} 秒后检查")
            time.sleep(1)
