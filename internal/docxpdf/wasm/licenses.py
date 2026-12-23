"""Prints the licences of the crates inside the module, from `cargo metadata`."""
import json
import pathlib
import sys

data = json.load(sys.stdin)
packages = {p["id"]: p for p in data["packages"]}
nodes = {n["id"]: n for n in data["resolve"]["nodes"]}
seen, todo = set(), [data["resolve"]["root"]]
while todo:
    at = todo.pop()
    if at in seen:
        continue
    seen.add(at)
    for dep in nodes[at]["deps"]:
        if any(k["kind"] is None for k in dep["dep_kinds"]):  # not build or test only
            todo.append(dep["pkg"])
print("docxide-pdf and roxmltree were changed for OpenCAPT: see docxide.patch and roxmltree.patch.\n")
texts = {}  # the same licence text is printed once, for all its crates
for p in sorted((packages[i] for i in seen - {data["resolve"]["root"]}), key=lambda p: (p["name"], p["version"])):
    name = f'{p["name"]} {p["version"]} ({p["license"]})'
    folder = pathlib.Path(p["manifest_path"]).parent
    files = [f for f in sorted(folder.iterdir()) if f.is_file() and f.name.upper().startswith(("LICEN", "COPYING", "NOTICE", "UNLICENSE"))]
    if not files:
        print(f"{name}: {p['repository']}")
    for f in files:
        texts.setdefault(f.read_text(errors="replace").strip(), []).append(name)
for text, names in texts.items():
    print("\n==== " + ", ".join(names) + "\n\n" + text)
