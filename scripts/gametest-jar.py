#!/usr/bin/env python3
"""The one gametest jar both loaders load: the Paper plugin's jar (gametest/paper, with the case library under
azaleajs-gametest/) and the Fabric mod's jar (gametest/fabric) as one. Fabric reads fabric.mod.json and ignores
paper-plugin.yml, Paper the other way round, and neither loads the other's classes.

Both loaders compile the shared runner (gametest/common), against vanilla and against Paper; the jar can hold only one
copy, so an entry in both jars must be the same bytes, else this fails naming them: the runner then calls something
Paper changed, which belongs behind Platform. The manifests merge, Paper's attributes first
(paperweight-mappings-namespace: mojang keeps Paper from remapping the plugin).

    scripts/gametest-jar.py <paper.jar> <fabric.jar> <out.jar>      (scripts/gametest.sh jar builds both and runs this)
"""
import sys
import zipfile


def manifest(data):
    """The main section's attributes, in order (continuation lines joined)."""
    lines = []
    for line in data.decode().replace("\r\n", "\n").split("\n"):
        if not line:
            break
        if line.startswith(" ") and lines:
            lines[-1] += line[1:]
        else:
            lines.append(line)
    return dict(line.split(": ", 1) for line in lines)


def write_manifest(attributes):
    out = []
    for key, value in attributes.items():
        line = f"{key}: {value}"
        # 72 bytes a line, continuations start with a space.
        out.append(line[:72])
        line = line[72:]
        while line:
            out.append(" " + line[:71])
            line = line[71:]
    return ("\r\n".join(out) + "\r\n\r\n").encode()


def main():
    if len(sys.argv) != 4:
        sys.exit(__doc__.strip().splitlines()[-1].strip())
    paper, fabric = (zipfile.ZipFile(path) for path in sys.argv[1:3])
    out = sys.argv[3]
    names = {}
    for jar in (paper, fabric):
        for info in jar.infolist():
            names.setdefault(info.filename, []).append(jar)

    MANIFEST = "META-INF/MANIFEST.MF"
    differ = [name for name, jars in names.items()
              if len(jars) == 2 and name != MANIFEST and not name.endswith("/") and paper.read(name) != fabric.read(name)]
    if differ:
        sys.exit("gametest-jar.py: the two loaders' jars differ in " + ", ".join(sorted(differ)))
    for name in ("paper-plugin.yml", "fabric.mod.json", "azaleajs-gametest/version.txt"):
        if name not in names:
            sys.exit(f"gametest-jar.py: no {name} in either jar")

    attributes = manifest(fabric.read(MANIFEST)) if MANIFEST in fabric.namelist() else {}
    attributes.update(manifest(paper.read(MANIFEST)))
    attributes = {"Manifest-Version": "1.0", **{k: v for k, v in attributes.items() if k != "Manifest-Version"}}

    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as merged:
        # The manifest first, as java.util.jar.JarInputStream wants it.
        merged.writestr("META-INF/", b"")
        merged.writestr(MANIFEST, write_manifest(attributes))
        for name, jars in sorted(names.items(), key=lambda item: item[0]):
            if name in (MANIFEST, "META-INF/"):
                continue
            source = jars[0].getinfo(name)
            # A new ZipInfo: writestr sets the offsets of the one it is given, which jars[0] still reads by.
            info = zipfile.ZipInfo(name, source.date_time)
            info.compress_type = source.compress_type
            info.external_attr = source.external_attr
            merged.writestr(info, jars[0].read(name))
    print(f"gametest-jar.py: {out}: {len(names)} entries, commit {paper.read('azaleajs-gametest/version.txt').decode().strip()[:12]}")


main()
