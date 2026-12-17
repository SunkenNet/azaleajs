#!/usr/bin/env python3
"""Build the opt-in Entity Lab add-on and optionally a fresh, auto-starting world."""
import argparse
import io
import json
from pathlib import Path
import struct
import zipfile

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "bedrock/fixtures"
NAME = "Entity Lab - Disposable"


def tree(name):
    root = FIXTURES / name
    return {p.relative_to(root).as_posix(): p.read_bytes() for p in sorted(root.rglob("*")) if p.is_file()}


def encode(value):
    return json.dumps(value, indent=2).encode()


def archive(files):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as z:
        for name, data in sorted(files.items()):
            info = zipfile.ZipInfo(name)
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, data)
    return buffer.getvalue()


def make_packs(auto):
    rp = tree("probe")
    rp["particles/orbit.particle.json"] = (FIXTURES / "orbit/particles/orbit.particle.json").read_bytes()
    bp = tree("actors")
    bp.update(tree("entity-stage"))
    manifest = json.loads(bp["manifest.json"])
    header = manifest["header"]
    header["name"] = "Entity Lab - Stage"
    header["description"] = "Disposable worlds only. Run /function az_actors to rebuild a test stage at Y 200."
    header["uuid"] = "10f45b4c-cd84-4eb8-88ff-dfece94bf07e" if auto else "8076aa62-8adf-42ea-9ad6-87473a9e97a2"
    manifest["modules"][0]["uuid"] = "f6354912-84d5-4dc2-926b-286ec6bc0837"
    manifest["modules"][1]["uuid"] = "9ddd4b3e-a934-48bf-a8b2-d3ddf629627b"
    resource = json.loads(rp["manifest.json"])["header"]
    manifest["dependencies"].append({"uuid": resource["uuid"], "version": resource["version"]})
    bp["manifest.json"] = encode(manifest)
    bp["scripts/main.js"] = b"import './stage.js';\n" + bp["scripts/main.js"]
    if auto:
        bp["functions/tick.json"] = encode({"values": ["az_lab_init"]})
        bp["functions/az_lab_init.mcfunction"] = (
            b"tag @a[tag=!az_lab_ready] add az_lab_start\n"
            b"tag @a[tag=!az_lab_ready] add az_lab_ready\n")
    return {"behavior": bp, "resource": rp}


def world(template):
    # Only reuse the empty database and settings of the original disposable
    # template. Never import a player's saved world or other pack contents.
    with zipfile.ZipFile(template) as z:
        if z.read("levelname.txt").decode().strip() != "Camera Test - Disposable":
            raise ValueError("Expected the clean disposable camera template")
        files = {key: z.read(key) for key in ("db/CURRENT", "db/000003.log", "db/MANIFEST-000002")}
        level = z.read("level.dat")
    old = b"Camera Test - Disposable"
    key = b"\x08\x09\x00LevelName"
    old_field = key + struct.pack("<H", len(old)) + old
    if level.count(old_field) != 1 or b"MultiplayerGame\x00" not in level:
        raise ValueError("Expected the offline template")
    level = level.replace(old_field, key + struct.pack("<H", len(NAME)) + NAME.encode())
    files["level.dat"] = level[:4] + struct.pack("<I", len(level)-8) + level[8:]
    files["levelname.txt"] = NAME.encode()
    for kind, pack in make_packs(True).items():
        header = json.loads(pack["manifest.json"])["header"]
        files[f"world_{kind}_packs.json"] = encode([{"pack_id": header["uuid"], "version": header["version"]}])
        files.update({f"{kind}_packs/lab/{key}": data for key, data in pack.items()})
    return archive(files)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--template", type=Path, help="clean offline camera .mcworld")
    parser.add_argument("--output", type=Path, default=ROOT / ".azaleajs/media/entity-lab")
    parser.add_argument("--unpacked", type=Path, help="also write the stage packs unzipped here, for scripts/bds.sh")
    args = parser.parse_args()
    if args.unpacked:
        for kind, pack in make_packs(False).items():
            for name, data in pack.items():
                path = args.unpacked / kind / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(data)
            print(args.unpacked / kind)
    args.output.mkdir(parents=True, exist_ok=True)
    packs = make_packs(False)
    (args.output / "Entity Lab.mcaddon").write_bytes(archive({
        f"Signal-{kind}.mcpack": archive(pack) for kind, pack in packs.items()
    }))
    if args.template:
        (args.output / "Entity Lab.mcworld").write_bytes(world(args.template))
    for name in sorted(args.output.glob("Entity Lab.mc*")):
        print(name)


if __name__ == "__main__":
    main()
