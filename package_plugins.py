"""Build self-contained external plugin directories. No input from user data."""
from hashlib import sha256
import json
from pathlib import Path
from shutil import copyfile


def build(source, tools, destination):
    for folder in sorted(source.iterdir()):
        if not folder.is_dir():
            continue
        manifest = folder / "plugin.json"
        config = json.loads(manifest.read_text(encoding="utf-8"))
        if config["id"] != folder.name:
            raise ValueError(folder)
        # Each artifact includes exactly one ID directory for direct extraction.
        out = destination / folder.name / folder.name
        out.mkdir(parents=True)
        copyfile(manifest, out / "plugin.json")
        settings = folder / "settings.json"
        if settings.exists():
            json.loads(settings.read_text(encoding="utf-8"))
            copyfile(settings, out / settings.name)
        entry = (folder / "main.py").read_bytes()
        if config.get("fileImport", {}).get("kind") == "media":
            entry = Path("sdk/file_import.py").read_bytes() + b"\n" + entry
        compile(entry, str(folder / "main.py"), "exec")
        (out / "main.py").write_bytes(entry)
        for name in config.get("tools", []):
            if Path(name).name != name or name not in ("ffmpeg.exe", "ffprobe.exe"):
                raise ValueError(name)
            copyfile(tools / name, out / name)
        if config.get("tools"):
            for name in ("COPYING.LGPLv2.1", "ffprobe.sh"):
                copyfile(tools / name, out / name)
        sums = "".join(f"{sha256(p.read_bytes()).hexdigest()}  {p.name}\n"
                       for p in sorted(out.iterdir()))
        (out / "SHA256SUMS.txt").write_text(sums, encoding="utf-8")


if __name__ == "__main__":
    build(Path("examples"), Path("tools"), Path("plugin-dist"))
