"""Collect the project license and notices for Go code linked on the target platform."""
from pathlib import Path
import shutil
import subprocess


def copy_go_notices(base, dest, packages, env=None):
    listing = subprocess.check_output(["go", "list", "-deps", "-f",
               "{{with .Module}}{{if .Version}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}",
               *packages], cwd=base, text=True, env=env)
    for line in sorted(set(listing.splitlines()) - {""}):
        mod, version, directory = line.split(" ", 2)
        notices = [p for p in Path(directory).iterdir()
                   if p.is_file() and p.suffix.lower() != ".go"
                   and p.name.upper().startswith(("LICENSE", "COPYING", "NOTICE"))]
        if not notices:
            raise RuntimeError(f"missing notices for {mod}")
        folder = dest / "go" / (mod + "@" + version)
        folder.mkdir(parents=True)
        for p in notices:
            shutil.copy2(p, folder / p.name)
    shutil.copy2(base / "LICENSE", dest / "LICENSE")
    shutil.copy2(base / "go.sum", dest / "go.sum")
    go_root = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
    shutil.copy2(go_root / "LICENSE", dest / "go/LICENSE")
