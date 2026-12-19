#!/usr/bin/env python3
"""Export a scripted scene or calibrate the renderer locally."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SCENE = ROOT / "js/examples/bedrock-scene.json"
MEDIA = Path(".azaleajs/media")
WIDTH, HEIGHT = 160, 90
# Ranges bound the search to plausible camera and lighting settings.
STEPS = {"FOV": (4, 45, 125), "Side": (.08, .3, 1), "Front": (.08, .3, 1),
         "Sky": (.06, .5, 1.3), "Brightness": (.08, .5, 1.4), "Pitch": (.4, -3, 3)}


def pack(scene, path):
    """The player runs /function az_start in a disposable cheats-enabled world."""
    manifest = {
        "format_version": 2,
        "header": {"name": "Azaleajs camera test", "description": "Disposable worlds only",
                   "uuid": "56d33f5b-06e2-4b84-93b9-2ac087552cd6", "version": [1, 0, 0],
                   "min_engine_version": [1, 21, 0]},
        "modules": [{"type": "data", "uuid": "876d0870-3015-4237-9ee8-03a7e4cfde1a",
                     "version": [1, 0, 0]}],
    }
    start = ["gamerule sendcommandfeedback false", "scoreboard objectives add az_view dummy",
             *scene["setup"], "scoreboard players set @s az_view 0"]
    # Tick functions run as the server. Restrict teleports to the player who opted in.
    tick = ["scoreboard players add @a[scores={az_view=0..}] az_view 1"]
    for i, (yaw, pitch) in enumerate(scene["views"]):
        when = 60 + scene["ticksPerView"] * i
        tick.append(f"execute as @a[scores={{az_view={when}}}] at @s run tp @s ~ ~ ~ {yaw} {pitch}")
    end = 60 + len(scene["views"]) * scene["ticksPerView"]
    tick += [f"scoreboard players reset @a[scores={{az_view={end}..}}] az_view"]
    path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(path, "w") as z:
        z.writestr("manifest.json", json.dumps(manifest))
        z.writestr("functions/tick.json", json.dumps({"values": ["az_tick"]}))
        z.writestr("functions/az_start.mcfunction", "\n".join(start) + "\n")
        z.writestr("functions/az_tick.mcfunction", "\n".join(tick) + "\n")
    print(path)


def climb(score, initial, rounds, steps=None):
    params = dict(initial)
    best = score(params)
    history = [{"loss": best, "params": params}]
    scale = 1
    for _ in range(rounds):
        changed = False
        for key, (step, low, high) in (steps or STEPS).items():
            trials = []
            for direction in (-1, 1):
                value = round(params[key] + step * scale * direction, 6)
                if low <= value <= high:
                    candidate = dict(params, **{key: value})
                    trials.append((score(candidate), candidate))
            if trials:
                loss, candidate = min(trials, key=lambda x: x[0])
                if loss < best:
                    best, params, changed = loss, candidate, True
                    history.append({"loss": best, "params": params})
        if not changed:
            scale /= 2
    return history


def reference(video, scene, start):
    """Find the five evenly spaced camera cuts, independent of any renderer output."""
    import numpy as np

    count = len(scene["views"])
    stride = scene["ticksPerView"]
    if count < 2 or stride < 4:
        raise ValueError("expected at least two views held for four or more ticks")
    if start is not None and (not math.isfinite(start) or start < 0):
        raise ValueError("expected a nonnegative start time")
    # The video can include the chat command, loading and up to one minute of pre-roll.
    decode = subprocess.run([
        "ffmpeg", "-v", "quiet", "-protocol_whitelist", "file,pipe", "-ss", str(start or 0), "-i", str(video),
        "-t", str(count * stride / 20 + (60 if start is None else 0)),
        "-vf", f"fps=20,scale={WIDTH}:{HEIGHT}:flags=area", "-pix_fmt", "rgb24", "-f", "rawvideo", "-"], stdout=subprocess.PIPE)
    if decode.returncode:
        raise ValueError("Could not decode the local recording with FFmpeg")
    raw = decode.stdout
    frames = np.frombuffer(raw, dtype=np.uint8).reshape(-1, WIDTH * HEIGHT * 3)
    last = (count - 1) * stride + stride // 2
    if len(frames) <= last:
        raise ValueError("recording too short for the last camera view")
    offset = 0
    if start is None:
        # Compare two frames either side of each expected cut. Maximise the weakest
        # transition so one large loading-screen change cannot dominate alignment.
        sample = frames[:, ::24].astype(np.float32)
        delta = np.mean(np.abs(sample[4:] - sample[:-4]), axis=1)
        offsets = np.arange(len(frames) - last)
        cuts = offsets[:, None] + np.arange(1, count) * stride - 2
        changes = delta[cuts]
        offset = int(np.argmax(changes.min(axis=1) + .1 * changes.mean(axis=1)))
    target = frames[offset + np.arange(count) * stride + stride // 2].astype(np.float32)
    if np.min(np.mean(np.abs(np.diff(target, axis=0)), axis=1)) < 2:
        raise ValueError("near-identical adjacent views, check video alignment")
    return target, (start or 0) + offset / 20


def fingerprint(path):
    with path.open("rb") as source:
        digest = hashlib.sha256()
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
        return digest.hexdigest()


def fit(scene, args, previous=None):
    import numpy as np

    if args.rounds < 0:
        raise ValueError("expected a nonnegative round count")
    views = scene["views"]
    if not list(args.trace.glob("view-*.gz")):
        raise SystemExit(f"Missing {args.trace} views. Run AZALEAJS_VISUAL=1 scripts/test-bedrock.sh --accept-eula first.")
    target, start = reference(args.video, scene, args.start)
    inputs = {"scene": fingerprint(SCENE), "video": fingerprint(args.video),
              "samples": hashlib.sha256(target.astype(np.uint8).tobytes()).hexdigest(),
              "traces": [fingerprint(p) for p in sorted(args.trace.glob("view-*.gz"))]}
    if previous and previous["inputs"] != inputs:
        raise SystemExit("The scene, traces or recording changed. Choose a new --run-dir for this benchmark.")
    print(f"First pose starts at {start:.2f}s")
    # Keep the final camera angle out of the optimisation.
    with subprocess.Popen([args.client, "-replay", str(args.trace)], stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE) as player:
        try:
            meta = json.loads(player.stdout.readline())
            if meta["views"] != views or meta["size"] != [WIDTH, HEIGHT]:
                raise ValueError("trace does not match the scene")

            def residuals(params):
                player.stdin.write(json.dumps(params).encode() + b"\n")
                player.stdin.flush()
                raw = player.stdout.read(target.size)
                if len(raw) != target.size:
                    raise ValueError("renderer terminated during replay")
                pixels = np.frombuffer(raw, dtype=np.uint8).reshape(target.shape)
                return (pixels - target) / 255

            def errors(params):
                return np.mean(np.abs(residuals(params)), axis=1)

            def score(params):
                return float(errors(params)[:-1].mean())

            initial = meta["params"]
            if previous:
                # Re-evaluate the incumbent with the new code before resuming.
                incumbent = previous["history"][-1]["params"]
                # An incumbent fitted before a parameter existed keeps its default.
                incumbent = dict(initial, **incumbent)
                if score(incumbent) < score(initial):
                    initial = incumbent
            history = climb(score, initial, args.rounds)
            first, last = history[0], history[-1]
            before = errors(first["params"])
            residual = residuals(last["params"])
            after = np.mean(np.abs(residual), axis=1)
            # Signed RGB bias and regional MAE for training poses only. Keep
            # the decoded frames in memory and expose aggregate numbers.
            grid = residual[:-1].reshape(len(views) - 1, 3, HEIGHT // 3, 4, WIDTH // 4, 3)
            diagnostics = {
                "rgb_bias": grid.mean(axis=(1, 2, 3, 4)).tolist(),
                "mae_3x4": np.abs(grid).mean(axis=(2, 4, 5)).tolist(),
            }
        finally:
            player.stdin.close()
        if player.wait():
            raise RuntimeError("replay failed")
    report = {"start": start, "history": history,
              "inputs": inputs, "training_diagnostics": diagnostics,
              "before": before.tolist(), "after": after.tolist(), "holdout": len(views) - 1}
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(report, indent=2) + "\n")
    print(f"Training MAE {first['loss']:.5f} -> {last['loss']:.5f}, "
          f"held-out MAE {before[-1]:.5f} -> {after[-1]:.5f}")
    print(args.output)
    return report


def goal(scene, args):
    """Benchmark the working tree against fixed inputs. Never change source or install a fit."""
    champion = args.run_dir / "best.json"
    previous = json.loads(champion.read_text()) if champion.exists() else None
    args.output = args.run_dir / "candidate.json"
    # Keep an exported fit from biasing the baseline of a fresh run.
    os.environ.pop("AZALEAJS_BEDROCK_FIT", None)
    with tempfile.TemporaryDirectory() as tmp:
        args.client = str(Path(tmp) / ("client.exe" if os.name == "nt" else "client"))
        subprocess.run(["go", "build", "-buildvcs=false", "-mod=readonly", "-o", args.client, "./cmd/azaleajs-bedrock"],
                       cwd=ROOT, check=True)
        candidate = fit(scene, args, previous)
    loss = candidate["history"][-1]["loss"]
    validation = candidate["after"][-1]
    if previous:
        accepted = loss < previous["history"][-1]["loss"] and validation <= previous["after"][-1]
    else:
        # The very first run must also protect the uncalibrated validation score.
        accepted = validation <= candidate["before"][-1]
        if not accepted:
            baseline = dict(candidate, history=candidate["history"][:1], after=candidate["before"])
            baseline.pop("training_diagnostics")
            champion.write_text(json.dumps(baseline, indent=2) + "\n")
    if accepted:
        temp = champion.with_suffix(".tmp")
        temp.write_bytes(args.output.read_bytes())
        temp.replace(champion)
    result = {"accepted": accepted, "training": loss, "validation": validation,
              "params": candidate["history"][-1]["params"],
              "source": {p.name: fingerprint(p) for p in sorted((ROOT / "internal/bedrock").glob("*.go"))}}
    with (args.run_dir / "attempts.jsonl").open("a") as log:
        log.write(json.dumps(result) + "\n")
    print("New best" if accepted else "Previous best retained", champion)
    print("Per-view error", " ".join(f"{x:.5f}" for x in candidate["after"]))


ENTITY_SIZE = (320, 180)
SCENES = ["front", "profile", "rear", "walk", "wave", "scan", "pair", "occlusion"]
# Free-camera parameters fitted on the entity training scenes only.
ENTITY_STEPS = {"FreeFOV": (5, -30, 30)}
SCENE_TICKS = 160


def entity_mask(frames):
    """Pixels that look like an actor: saturated or dark bluish, never sky or concrete."""
    import numpy as np

    f = frames.astype(np.int16)
    r, g, b = f[..., 0], f[..., 1], f[..., 2]
    high, low = f.max(axis=-1), f.min(axis=-1)
    sky = (b > 150) & (b >= g) & (g >= r) & (b - r > 40)
    return ((high - low > 45) & ~sky) | ((high < 70) & (b - r > 10))


def decode(video, size, fps=20):
    import numpy as np

    w, h = size
    raw = subprocess.run(["ffmpeg", "-v", "quiet", "-protocol_whitelist", "file,pipe", "-i", str(video),
                          "-vf", f"fps={fps},scale={w}:{h}:flags=area", "-pix_fmt", "rgb24", "-f", "rawvideo", "-"],
                         stdout=subprocess.PIPE)
    if raw.returncode:
        raise ValueError("Could not decode the local recording with FFmpeg")
    return np.frombuffer(raw.stdout, dtype=np.uint8).reshape(-1, h, w, 3)


def movie_cuts(meta):
    """Scene starts on the client timeline: camera cuts from the first actor spawn."""
    cams, actors = meta["cameras"], meta["actors"]
    first = next((i for i, n in enumerate(actors) if n > 0), None)
    if first is None:
        raise ValueError("the movie trace never shows an actor")
    cuts = [c for c in range(1, len(cams)) if cams[c] != cams[c - 1] and c >= first - 3]
    # Setup can also move the camera, and earlier fixtures can leave actors in
    # the world, so take the first run of cuts that follows the scene timing.
    for i in range(len(cuts) - len(SCENES) + 1):
        scenes = cuts[i:i + len(SCENES)]
        if all(abs(b - a - SCENE_TICKS) <= 6 for a, b in zip(scenes, scenes[1:])):
            return scenes
    raise ValueError("camera cuts do not match the stage timeline")


def entity(args):
    import numpy as np

    video = args.video
    check = args.check or video.parent / "entity-check.json"
    if not check.is_file():
        raise SystemExit("Missing entity-check.json beside the entity recording.")
    shots = json.loads(check.read_text())
    if not fingerprint(video).startswith(shots["sha256"]):
        raise SystemExit("The entity recording does not match entity-check.json.")
    if shots.get("frame_rate", 20) != 20 or [s["scene"] for s in shots["sequence"]] != SCENES:
        raise SystemExit("entity-check.json does not describe the eight 20 fps stage scenes.")
    if not args.movie.is_file():
        raise SystemExit(f"Missing {args.movie}. Run the entity stage capture first.")
    packs = [str(ROOT / "bedrock/fixtures" / p) for p in args.packs.split(",")]
    fit = args.fit if args.fit and str(args.fit) not in ("", ".") and args.fit.is_file() else None
    reference = decode(video, ENTITY_SIZE)
    starts = [s["start_frame"] for s in shots["sequence"]] + [len(reference)]
    margin, gap = 4, 2
    entity_fit = args.run_dir / "best.json"

    def loss(m):
        return m["color_mae"] + .25 * (1 - m["silhouette_iou"]) + .25 * (1 - m["motion_iou"])

    with tempfile.TemporaryDirectory() as tmp:
        client = str(Path(tmp) / ("client.exe" if os.name == "nt" else "client"))
        subprocess.run(["go", "build", "-buildvcs=false", "-mod=readonly", "-o", client, "./cmd/azaleajs-bedrock"],
                       cwd=ROOT, check=True)
        w, h = ENTITY_SIZE
        env = dict(os.environ)
        env.pop("AZALEAJS_BEDROCK_FIT", None)
        # The terrain fit describes the recording client's camera, so both
        # benchmarks render with it. Only the free camera's own parameters
        # (ENTITY_STEPS) are fitted to the entity recording, on the training
        # scenes, with the occlusion scene held out.
        if fit:
            env["AZALEAJS_BEDROCK_FIT"] = str(fit)
        with subprocess.Popen([client, "-movie", str(args.movie), "-packs", ",".join(packs), "-size", f"{w}x{h}"],
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE, env=env) as player:
            meta = json.loads(player.stdout.readline())
            scenes = movie_cuts(meta)

            def evaluate(params):
                player.stdin.write(json.dumps(params).encode() + b"\n")
                player.stdin.flush()
                raw = player.stdout.read(len(meta["ticks"]) * w * h * 3)
                rendered = np.frombuffer(raw, dtype=np.uint8).reshape(-1, h, w, 3)
                metrics = {}
                for i, name in enumerate(SCENES):
                    length = min(starts[i + 1] - starts[i], SCENE_TICKS, len(rendered) - scenes[i])
                    ks = np.arange(margin, length - margin)
                    ref = reference[starts[i] + ks].astype(np.float32)
                    out = rendered[scenes[i] + ks].astype(np.float32)
                    ref_mask, out_mask = entity_mask(ref), entity_mask(out)
                    union = (ref_mask | out_mask)
                    diff = np.abs(out - ref).mean(axis=-1) / 255
                    moving_ref = np.any(np.abs(ref[gap:] - ref[:-gap]) > 24, axis=-1)
                    moving_out = np.any(np.abs(out[gap:] - out[:-gap]) > 24, axis=-1)
                    motion_union = (moving_ref | moving_out).sum()
                    metrics[name] = {
                        "frames": int(len(ks)),
                        "color_mae": float(diff.mean()),
                        "actor_color_mae": float(diff[union].mean()) if union.any() else 0.0,
                        "silhouette_iou": float((ref_mask & out_mask).sum() / max(1, union.sum())),
                        "coverage": [float(ref_mask.mean()), float(out_mask.mean())],
                        "motion_iou": float((moving_ref & moving_out).sum() / max(1, motion_union)),
                        "motion": [float(moving_ref.mean()), float(moving_out.mean())],
                    }
                return metrics, rendered

            def training_loss(metrics):
                return float(np.mean([loss(metrics[n]) for n in SCENES[:-1]]))

            base = dict(meta["params"], **{k: 0.0 for k in ENTITY_STEPS})
            params = dict(base)
            if entity_fit.is_file() and not args.climb:
                fitted = json.loads(entity_fit.read_text())["history"][-1]["params"]
                params.update({k: fitted.get(k, 0.0) for k in ENTITY_STEPS})
            if args.climb:
                cache = {}

                def score(candidate):
                    key = json.dumps(candidate, sort_keys=True)
                    if key not in cache:
                        cache[key] = evaluate(candidate)[0]
                        print(f"  entity climb candidate {len(cache)}: training {training_loss(cache[key]):.5f}, "
                              f"held-out {loss(cache[key][SCENES[-1]]):.5f}", flush=True)
                    return training_loss(cache[key])

                history = climb(score, base, args.climb, ENTITY_STEPS)
                start_m = cache[json.dumps(base, sort_keys=True)]
                end_m = cache[json.dumps(history[-1]["params"], sort_keys=True)]
                held_before, held_after = loss(start_m[SCENES[-1]]), loss(end_m[SCENES[-1]])
                accepted = len(history) > 1 and held_after <= held_before
                if accepted and entity_fit.is_file():
                    # A new fit must also beat the one it would replace, re-scored with this build.
                    fitted = json.loads(entity_fit.read_text())["history"][-1]["params"]
                    incumbent = dict(base, **{k: fitted.get(k, 0.0) for k in ENTITY_STEPS})
                    score(incumbent)
                    inc_m = cache[json.dumps(incumbent, sort_keys=True)]
                    print(f"Current fit: training {training_loss(inc_m):.5f}, held-out {loss(inc_m[SCENES[-1]]):.5f}")
                    accepted = (history[-1]["loss"] < training_loss(inc_m)
                                and held_after <= loss(inc_m[SCENES[-1]]))
                    if not accepted:
                        params = incumbent
                print(f"Entity fit from defaults: training {history[0]['loss']:.5f} -> {history[-1]['loss']:.5f}, "
                      f"held-out {held_before:.5f} -> {held_after:.5f}: {'accepted' if accepted else 'rejected'}")
                if accepted:
                    args.run_dir.mkdir(parents=True, exist_ok=True)
                    entity_fit.write_text(json.dumps({"history": history, "terrain_fit": fingerprint(fit) if fit else None},
                                                     indent=2) + "\n")
                    params = history[-1]["params"]
            metrics, rendered = evaluate(params)
            player.stdin.close()
            if player.wait():
                raise RuntimeError("movie replay failed")
    report = {"inputs": {"video": shots["sha256"], "movie": fingerprint(args.movie),
                         "packs": {p: fingerprint_tree(Path(p)) for p in packs},
                         "fit": fingerprint(fit) if fit else None,
                         "entity_fit": fingerprint(entity_fit) if entity_fit.is_file() else None},
              "scenes": metrics, "holdout": SCENES[-1],
              "params": {k: params[k] for k in ENTITY_STEPS}}
    training = [report["scenes"][n] for n in SCENES[:-1]]
    report["training"] = {k: float(np.mean([m[k] for m in training])) for k in ("color_mae", "actor_color_mae", "silhouette_iou", "motion_iou")}
    report["training"]["loss"] = float(np.mean([loss(m) for m in training]))
    report["validation"] = dict(report["scenes"][SCENES[-1]], loss=loss(report["scenes"][SCENES[-1]]))
    args.run_dir.mkdir(parents=True, exist_ok=True)
    (args.run_dir / "candidate.json").write_text(json.dumps(report, indent=2) + "\n")
    with (args.run_dir / "attempts.jsonl").open("a") as log:
        log.write(json.dumps({"training": report["training"], "validation": report["validation"]["loss"],
                              "source": {p.name: fingerprint(p) for p in sorted((ROOT / "internal/bedrock").glob("*.go"))}}) + "\n")
    t = report["training"]
    print(f"Entity training loss {t['loss']:.5f} (color {t['color_mae']:.5f}, actor color {t['actor_color_mae']:.5f}, "
          f"silhouette IoU {t['silhouette_iou']:.3f}, motion IoU {t['motion_iou']:.3f}); "
          f"held-out {SCENES[-1]} loss {report['validation']['loss']:.5f}")
    for name in SCENES:
        m = report["scenes"][name]
        print(f"  {name:10s} color {m['color_mae']:.4f} sil {m['silhouette_iou']:.3f} motion {m['motion_iou']:.3f}")
    if args.dump:
        # Only the renderer's own frames, never the recording.
        args.dump.mkdir(parents=True, exist_ok=True)
        for i, name in enumerate(SCENES):
            frame = rendered[scenes[i] + SCENE_TICKS // 2]
            subprocess.run(["ffmpeg", "-v", "quiet", "-y", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{w}x{h}",
                            "-i", "-", str(args.dump / f"{name}.png")], input=frame.tobytes(), check=True)


def fingerprint_tree(root):
    digest = hashlib.sha256()
    for p in sorted(root.rglob("*")):
        if p.is_file():
            digest.update(p.relative_to(root).as_posix().encode() + b"\0" + p.read_bytes())
    return digest.hexdigest()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="mode", required=True)
    export = sub.add_parser("pack", description=(
        "Enable this pack in a disposable world with cheats. Record the 16:9 game view without HUD, "
        "run /function az_start, then leave the controls alone for 13 seconds. "
        "The fixture replaces blocks at Y 200..207. Keep the recording outside the checkout."))
    export.add_argument("--output", type=Path, default=MEDIA / "azaleajs.mcpack")
    search = sub.add_parser("fit")
    benchmark = sub.add_parser("goal", help="rebuild, fit, and compare to the best previous run",
        description="Requires Go, FFmpeg, NumPy and traces from AZALEAJS_VISUAL=1 scripts/test-bedrock.sh "
                    "--accept-eula. Rebuilds the client and minimizes RGB mean absolute error over five views. "
                    "Keeps best.json only when the sixth view also holds up. Use AZALEAJS_BEDROCK_FIT to load it.")
    benchmark.add_argument("--run-dir", type=Path, default=MEDIA / "goal")
    for command in (search, benchmark):
        command.add_argument("video", type=Path, nargs="?", default=Path(os.getenv(
            "AZALEAJS_BEDROCK_REFERENCE", Path.home() / ".azaleajs/bedrock/reference.mp4")),
            help="local file outside this checkout, defaults to AZALEAJS_BEDROCK_REFERENCE or ~/.azaleajs/bedrock/reference.mp4")
        command.add_argument("--start", type=float, help="override automatic first pose time in seconds")
        command.add_argument("--rounds", type=int, default=8, help="use zero to score only")
        command.add_argument("--trace", type=Path, default=MEDIA / "trace")
    actors = sub.add_parser("entity", help="replay the entity stage movie trace and score it against the entity recording",
        description="Scores silhouette, color and motion per scene at 20 fps using entity-check.json shot boundaries. "
                    "The occlusion scene is held out. Separate from the terrain goal score.")
    actors.add_argument("video", type=Path, nargs="?", default=Path(os.getenv(
        "AZALEAJS_BEDROCK_ENTITY_REFERENCE", Path.home() / ".azaleajs/bedrock/entity-reference.mp4")))
    actors.add_argument("--check", type=Path, help="shot boundaries, defaults to entity-check.json beside the recording")
    actors.add_argument("--movie", type=Path, default=MEDIA / "entity/stage.gob.gz")
    actors.add_argument("--packs", default="probe,orbit", help="fixture resource packs, top of the stack first")
    actors.add_argument("--run-dir", type=Path, default=MEDIA / "entity-goal")
    actors.add_argument("--dump", type=Path, help="write one rendered frame per scene (renderer output only)")
    actors.add_argument("--climb", type=int, default=0,
                        help="fit the free-camera parameters from defaults for this many rounds (training scenes only)")
    actors.add_argument("--fit", type=Path, default=MEDIA / "goal/best.json",
                        help="camera and light calibration from the terrain goal, recorded by the same client; "
                             "use an empty value for defaults")
    search.add_argument("--output", type=Path, default=MEDIA / "fit.json")
    search.add_argument("--client", default=os.environ.get("AZALEAJS_BEDROCK_CLIENT",
                        str(Path(os.environ.get("XDG_CACHE_HOME", Path.home() / ".cache")) /
                            "azaleajs/bedrock/azaleajs-bedrock")))
    args = parser.parse_args()
    scene = json.loads(SCENE.read_text())
    if args.mode == "entity":
        args.video = args.video.expanduser().resolve()
        if args.video.is_relative_to(ROOT):
            raise SystemExit("Keep the entity recording outside the checkout.")
        if not args.video.is_file():
            raise SystemExit("Set AZALEAJS_BEDROCK_ENTITY_REFERENCE to the local entity stage recording.")
        if args.run_dir.resolve().is_relative_to(ROOT) and not args.run_dir.resolve().is_relative_to(ROOT / ".azaleajs"):
            raise SystemExit("Keep reports under .azaleajs or outside the checkout.")
        return entity(args)
    if args.mode != "pack":
        args.video = args.video.expanduser().resolve()
        if args.video.is_relative_to(ROOT):
            raise SystemExit("Keep the recording outside the checkout and set AZALEAJS_BEDROCK_REFERENCE.")
        if not args.video.is_file():
            raise SystemExit("Set AZALEAJS_BEDROCK_REFERENCE to a local recording of /function az_start.")
        output = args.run_dir if args.mode == "goal" else args.output
        if output.resolve().is_relative_to(ROOT) and not output.resolve().is_relative_to(ROOT / ".azaleajs"):
            raise SystemExit("Keep reports under .azaleajs or outside the checkout.")
    if args.mode == "pack":
        pack(scene, args.output)
    elif args.mode == "goal":
        goal(scene, args)
    else:
        fit(scene, args)


if __name__ == "__main__":
    main()
