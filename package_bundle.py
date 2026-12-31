"""Stage a single versioned ZIP for upload-artifact, leaving dist/ untouched."""
import os
import json
import re
from hashlib import sha256
from pathlib import Path
from shutil import copytree
from zipfile import ZipFile, ZIP_DEFLATED


def check(folder):
    manifest = folder / "SHA256SUMS.txt"
    names = set()
    for line in manifest.read_text(encoding="utf-8-sig").splitlines():
        digest, name = line.split(None, 1)
        if (not name or Path(name).name != name or name in names
                or sha256((folder / name).read_bytes()).hexdigest() != digest.lower()):
            raise ValueError(f"Invalid checksum in {folder} for {name}")
        names.add(name)
    return names


def bundle(tag, run, commit):
    if not re.fullmatch(r"v[0-9a-z.-]+", tag):
        raise ValueError("Invalid version")
    stem = f"Kollection-{tag}-win-x64"
    main = Path("dist")
    exe = stem + ".exe"
    if exe not in check(main) or tag.encode("utf-16-le") not in (main / exe).read_bytes():
        raise ValueError("Version mismatch")
    for name in ("web", "plugins", "data"):
        if (main / name).exists():
            raise ValueError("Unexpected distribution data")
    out = Path("bundle-dist") / stem
    copytree(main, out)
    plugins = out / "optional-plugins"
    plugins.mkdir()
    required = {"file-index", "image-import", "video-import", "library-count", "field-check"}
    for package in sorted(Path("plugin-dist").iterdir()):
        name = package.name
        src = package / name
        if json.loads((src / "plugin.json").read_bytes())["id"] != name:
            raise ValueError("Plugin ID mismatch")
        entries = check(src) | {"SHA256SUMS.txt"}
        if entries != {p.name for p in src.iterdir()} or not {"main.py", "plugin.json"} <= entries:
            raise ValueError(f"Incomplete plugin {name}")
        target = plugins / f"Kollection-plugin-{name}-{tag}-win-x64.zip"
        with ZipFile(target, "x", compression=ZIP_DEFLATED) as archive:
            for entry in sorted(entries):
                archive.write(src / entry, f"{name}/{entry}")
        with ZipFile(target) as archive:
            if archive.testzip() or any(archive.read(f"{name}/{e}") != (src/e).read_bytes() for e in entries):
                raise ValueError(f"Archive verification failed for {name}")
        print("Verified optional package", name)
        required.discard(name)
    if required:
        raise ValueError(f"Missing plugins: {required}")
    (out / "START-HERE.txt").write_text(f"""Kollection {tag}  |  Windows x64

将整个文件夹解压到可写位置，运行 {stem}.exe。
建议在新目录和空白库试用。数据默认写入程序旁的 data，网页首次释放到 web。
旧 web 会优先加载。如沿用程序目录，请先退出并将旧 web 改名备份。
本版不迁移旧文件标签或旧插件设置。

本地文件索引
1. 插件需要 Python 3，推荐 3.12 或更高版本。将 python.exe 加入 PATH 后重启程序。
2. 在「插件管理」查看插件目录。解压 optional-plugins 中带 file-index 的压缩包到该目录。
   保留 file-index 子目录，确保其中能直接看到 plugin.json、main.py 和 settings.json。
3. 重新扫描并安装「本地文件索引」。点击「创建缺少的标签并映射」，核对后确认。
4. 点击设置，为每个目录保存扫描方案。先试一个小目录，启用后在「任务中心」确认。
   自动运行需要插件授权与所选配置均允许。离开或锁定启动会话时任务停止。
5. 同长度文件会触发完整校验。相同内容共用一个对象，路径在详情中分别显示。
   「文件中心」可处理变化和离线候选，选择后重新扫描。此操作不删除磁盘文件。
6. 图片、视频元信息插件另行安装和启用。请在索引完成后运行，内容变化后重新提取。
   其他两个示例插件可按需选装。插件会以当前 Windows 用户身份运行，请只运行可信代码。

详细说明见 QUICKSTART.md。
构建记录 https://github.com/xiechgui/Kollection/actions/runs/{run}
源码版本 {commit}
""", encoding="utf-8-sig")
    files = sorted(p for p in out.rglob("*") if p.is_file())
    sums = "".join(f"{sha256(p.read_bytes()).hexdigest()}  {p.relative_to(out).as_posix()}\n"
                   for p in files)
    (out / "BUNDLE-SHA256.txt").write_text(sums, encoding="utf-8")
    print("Verified portable bundle", stem, len(files), "files")


if __name__ == "__main__":
    bundle(os.environ["BUILD_TAG"], os.environ["GITHUB_RUN_ID"], os.environ["GITHUB_SHA"])
