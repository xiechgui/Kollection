"""Shared by the external importer packages. No file writes."""
import json
import os
import stat
import subprocess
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
    if not stat.S_ISREG(s.st_mode) or getattr(s, "st_file_attributes", 0) & 0x401400:
        raise ValueError("link or non-regular file")
    return s


def run_import(extensions, inspect):
    fields = [base.field("locations"), media.field("source")]
    rows = list(base.items(select={"fields": ["id", "revision", "tags"], "properties": fields}, limit=200))
    done = failed = no_thumb = 0
    for i, row in enumerate(rows):
        if i % 20 == 0:
            client.progress(i, len(rows), "正在检查已索引文件")
        for raw in base.read(row, "locations"):
            try:
                loc = json.loads(raw)
                path = Path(loc["path"])
                if loc["state"] != "正常" or path.suffix.lower() not in extensions:
                    continue
                if not settings["refresh"] and media.read(row, "source") == loc["sig"]:
                    break
                if signature(normal_file(path)) != loc["sig"]:
                    continue
                metadata, thumb = inspect(path)
                if signature(normal_file(path)) != loc["sig"]:
                    raise ValueError("changed")
            except (ValueError, KeyError, OSError, IndexError, OverflowError, subprocess.SubprocessError):
                failed += 1
                continue
            metadata["source"] = loc["sig"]
            tags = [tag for tag in row["tags"] if tag != base.tag]
            if media.tag not in tags:
                tags.append(media.tag)
            values = media.values({k: metadata.get(k) for k in media._fields})
            receipt = client.commands([dict(op="item.update", id=row["id"], revision=row["revision"],
                                            tags=tags, values=values)])
            change = receipt["results"][0]
            done += 1
            try:
                client.preview(change["id"], change["revision"], thumb or None)
                if not thumb:
                    no_thumb += 1
            except APIError as e:
                if e.status not in (400, 413):
                    raise
                client.preview(change["id"], change["revision"], None)
                no_thumb += 1
            break
    result = f"已写入 {done} · 读取异常 {failed} · 无缩略图 {no_thumb}"
    log(result)
    client.progress(len(rows), len(rows), result)
