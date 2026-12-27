import subprocess
subprocess.run(["node", "ui/build.cjs"], check=True)
"""Use the official SQLCipher amalgamation in the vendored Go driver."""
from pathlib import Path
from shutil import copyfile

root = Path('vendor/github.com/mattn/go-sqlite3')
for ext in ('c','h'):
    copyfile('native/sqlite3.'+ext, root/('sqlite3-binding.'+ext))
# Key every new connection before the driver's first schema-dependent PRAGMA.
src = root/'sqlite3.go'
code = src.read_text()
start = code.index('if d.ConnectHook != nil {')
end = code.index('runtime.SetFinalizer(conn,',start)
hook = code[start:end]
assert 'conn.Close()' in hook and len(hook)<200
code = code[:start]+code[end:]
pos = code.index('// Password Cipher has to be registered')
src.write_text(code[:pos]+hook+code[pos:])

# Include the job-control dependency's notices with the portable binary.
notice = Path("vendor/golang.org/x/sys/LICENSE").read_text(encoding="utf-8")
readme = Path("QUICKSTART.md")
if notice not in readme.read_text(encoding="utf-8"):
    with readme.open("a", encoding="utf-8") as fp:
        fp.write("\n\n## golang.org/x/sys\n\n" + notice)
