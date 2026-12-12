"""Install the two read-only probes in the pinned, cache-only renderer checkout."""
from pathlib import Path
import shutil

sources = Path(__file__).resolve().parent
for module, probe, anchor in [
    ("crates/particles/src/system.rs", "particles.rs", None),
    ("app/src/developer_control/state.rs", "state.rs", '    snapshot["inventory"] = super::inventory::snapshot(world);'),
]:
    path = Path(module)
    code = path.read_text()
    addition = 'include!("azaleajs_probe.rs");'
    if addition not in code:
        if anchor is None:
            code += "\n" + addition + "\n"
        elif code.count(anchor) == 1:
            code = code.replace(anchor, anchor + "\n    " + addition)
        else:
            raise SystemExit(f"Unexpected Cinnabar source in {path}")
        path.write_text(code)
    shutil.copyfile(sources / probe, path.with_name("azaleajs_probe.rs"))
