#!/usr/bin/env python3
"""Permanent world + episode staging prototype. DeepSeek text only. No server changes."""
import json, math, os, sys, time, urllib.request
from pathlib import Path

sys.path.insert(0, "/tmp/proto")
from storyboard import chat, parse_json, Meter, parse_script

WORLD_SYS = """You place one scene onto a permanent studio world. Reply with one JSON object and nothing else:
{"set_id":"SET_A","add":{"sets":[],"fixtures":[],"anchors":[]},"staging":{"set_id":"SET_A","actors":[{"character":"NAME","anchor":"ANC_A","facing":"ANC_B","pose":"stand"}],"moves":[{"shot":0,"character":"NAME","to":"ANC_C","pose":"sit"}],"props":[{"name":"...","held_by":"NAME","anchor":null}],"dressing":[{"name":"...","description":"...","x":1.0,"y":1.0,"w":0.4,"d":0.4}],"shots":[{"index":0,"framed":["NAME"],"side":"left","size":"medium","height":"eye","move":"static"}]}}
Fixture and anchor ids are unique in the whole world. Put set_id on every added fixture and anchor. A seat anchor must sit on its seat, not inside the table.

The world is a shared backlot. Read the manifest. Match this scene to an existing set when it is the same place. If the set, a fixture, or an anchor is missing, add it. Never move, rename, or delete an existing id.
What belongs in the world: permanent structure and large fixed furniture, even if only this episode needs it. Walls, doors, windows, tables, benches, beds, counters, stairs.
What stays in episode staging: characters, hand props, and temporary dressing.
Every added set, fixture and anchor needs id, name, and a one-line description. A set also needs size {w,d} in metres. A fixture needs kind (wall, door, window, table, seat, bed, counter, stairs), x, y, w, d. An anchor needs kind (seat, stand, entrance), x, y, and fixture id when it is a seat.
Staging uses anchor ids only. No room or fixture definitions in staging. facing is an anchor id or a character name. pose is stand, sit, lie, or crouch. Two people need about 0.6 m between their anchors.
shots has one row per storyboard shot, same index. framed lists who must be in frame. side is left, right, front, or back. size is wide, medium, medium_close, close, or insert. height is eye, high, or low. move is static, push_in, pull_out, pan, or track.
Do not write camera coordinates."""

BODY_R = 0.28
HEIGHT = {"stand": 1.75, "sit": 1.25, "crouch": 1.05, "lie": 0.45}
EYE = {"stand": 1.6, "sit": 1.15, "crouch": 0.95, "lie": 0.4}


def load_world(path):
    if path.exists():
        return json.loads(path.read_text())
    return {"sets": []}


def index_world(world):
    sets, fixtures, anchors = {}, {}, {}
    for st in world.get("sets") or []:
        sets[st["id"]] = st
        for fx in st.get("fixtures") or []:
            fixtures[fx["id"]] = (st["id"], fx)
        for an in st.get("anchors") or []:
            anchors[an["id"]] = (st["id"], an)
    return sets, fixtures, anchors


def one_line(text):
    return " ".join(str(text or "").split())


def validate_add(world, add, episode, default_set=None):
    sets, fixtures, anchors = index_world(world)
    problems = []
    add = add or {}
    for st in add.get("sets") or []:
        sid = st.get("id")
        if not sid:
            problems.append(f"set id missing: {sid}")
            continue
        if sid in sets:
            problems.append(f"set {sid} already exists; cannot replace")
            continue
        if not one_line(st.get("name")) or not one_line(st.get("description")):
            problems.append(f"set {sid} needs name and description")
        size = st.get("size") or {}
        if not (isinstance(size.get("w"), (int, float)) and isinstance(size.get("d"), (int, float)) and size["w"] > 1 and size["d"] > 1):
            problems.append(f"set {sid} needs size w,d")
    known_sets = set(sets) | {st.get("id") for st in add.get("sets") or []}
    for fx in add.get("fixtures") or []:
        fid = fx.get("id")
        if not fid:
            problems.append(f"fixture id missing: {fid}")
            continue
        if fid in fixtures:
            problems.append(f"fixture {fid} already exists; cannot move or replace")
            continue
        set_id = fx.get("set_id") or default_set
        if set_id not in known_sets:
            problems.append(f"fixture {fid} set {set_id} missing")
        if fx.get("kind") not in ("wall", "door", "window", "table", "seat", "bed", "counter", "stairs"):
            problems.append(f"fixture {fid} kind {fx.get('kind')}")
        if not one_line(fx.get("name")) or not one_line(fx.get("description")):
            problems.append(f"fixture {fid} needs name and description")
        for key in ("x", "y", "w", "d"):
            if not isinstance(fx.get(key), (int, float)):
                problems.append(f"fixture {fid} missing {key}")
    for an in add.get("anchors") or []:
        aid = an.get("id")
        if not aid:
            problems.append(f"anchor id missing: {aid}")
            continue
        if aid in anchors:
            problems.append(f"anchor {aid} already exists; cannot move or replace")
            continue
        set_id = an.get("set_id") or default_set
        if set_id not in known_sets:
            problems.append(f"anchor {aid} set missing")
        if an.get("kind") not in ("seat", "stand", "entrance"):
            problems.append(f"anchor {aid} kind {an.get('kind')}")
        if not one_line(an.get("name")) or not one_line(an.get("description")):
            problems.append(f"anchor {aid} needs name and description")
        if not isinstance(an.get("x"), (int, float)) or not isinstance(an.get("y"), (int, float)):
            problems.append(f"anchor {aid} needs x,y")
    return problems


def apply_add(world, add, episode, default_set=None):
    add = add or {}
    by_id = {st["id"]: st for st in world["sets"]}
    for st in add.get("sets") or []:
        row = {
            "id": st["id"],
            "name": one_line(st.get("name")),
            "description": one_line(st.get("description")),
            "size": {"w": float(st["size"]["w"]), "d": float(st["size"]["d"])},
            "added_by": episode,
            "fixtures": [],
            "anchors": [],
        }
        world["sets"].append(row)
        by_id[row["id"]] = row
    for fx in add.get("fixtures") or []:
        by_id[fx.get("set_id") or default_set]["fixtures"].append({
            "id": fx["id"], "name": one_line(fx.get("name")), "description": one_line(fx.get("description")),
            "kind": fx["kind"], "x": float(fx["x"]), "y": float(fx["y"]), "w": float(fx["w"]), "d": float(fx["d"]),
            "added_by": episode,
        })
    for an in add.get("anchors") or []:
        by_id[an.get("set_id") or default_set]["anchors"].append({
            "id": an["id"], "name": one_line(an.get("name")), "description": one_line(an.get("description")),
            "kind": an["kind"], "x": float(an["x"]), "y": float(an["y"]),
            "fixture": an.get("fixture"), "added_by": episode,
        })
    return world


def rects_overlap(a, b, pad=0.0):
    return not (a[0] + a[2] / 2 + pad <= b[0] - b[2] / 2 or b[0] + b[2] / 2 + pad <= a[0] - a[2] / 2
                or a[1] + a[3] / 2 + pad <= b[1] - b[3] / 2 or b[1] + b[3] / 2 + pad <= a[1] - a[3] / 2)


def segment_hits_rect(x1, y1, x2, y2, fx):
    # Liang-Barsky against the fixture box.
    minx, maxx = fx["x"] - fx["w"] / 2, fx["x"] + fx["w"] / 2
    miny, maxy = fx["y"] - fx["d"] / 2, fx["y"] + fx["d"] / 2
    dx, dy = x2 - x1, y2 - y1
    p = [-dx, dx, -dy, dy]
    q = [x1 - minx, maxx - x1, y1 - miny, maxy - y1]
    u1, u2 = 0.0, 1.0
    for pi, qi in zip(p, q):
        if pi == 0:
            if qi < 0:
                return False
            continue
        t = qi / pi
        if pi < 0:
            u1 = max(u1, t)
        else:
            u2 = min(u2, t)
        if u1 > u2:
            return False
    return True


def anchor_map(st):
    return {an["id"]: an for an in st.get("anchors") or []}


def solve_camera(st, shot, positions, force_flip=False):
    framed_names = [name for name in shot.get("framed") or [] if name in positions]
    framed = [positions[name] for name in framed_names]
    if not framed:
        return None, "no framed actor on set"
    tx = sum(p["x"] for p in framed) / len(framed)
    ty = sum(p["y"] for p in framed) / len(framed)
    # Side is relative to a stable actor, so reordering the framed list does not flip the camera.
    lead = positions[sorted(framed_names)[0]]
    face = lead.get("facing_xy") or (0.0, 1.0)
    fx, fy = face
    norm = math.hypot(fx, fy) or 1.0
    fx, fy = fx / norm, fy / norm
    side = shot.get("side") or "front"
    if side == "front":
        dx, dy = fx, fy
    elif side == "back":
        dx, dy = -fx, -fy
    elif side == "left":
        dx, dy = -fy, fx
    else:
        dx, dy = fy, -fx
    want = {"wide": 6.5, "medium": 3.4, "medium_close": 2.2, "close": 1.4, "insert": 1.1}.get(shot.get("size") or "medium", 3.4)
    height = {"eye": 1.55, "high": 2.3, "low": 0.7}.get(shot.get("height") or "eye", 1.55)
    size = shot.get("size") or "medium"
    w, d = st["size"]["w"], st["size"]["d"]
    walls = [fx for fx in st.get("fixtures") or [] if fx.get("kind") == "wall"]

    def inside_wall(cx, cy):
        return any(fx["x"] - fx["w"] / 2 <= cx <= fx["x"] + fx["w"] / 2 and fx["y"] - fx["d"] / 2 <= cy <= fx["y"] + fx["d"] / 2 for fx in walls)

    def place(dirx, diry):
        # Prefer the farthest clear camera that frames everyone. A closer camera crops more.
        fallback = None
        dist = want
        chosen = None
        for _ in range(16):
            cx, cy = tx + dirx * dist, ty + diry * dist
            clear = -0.6 <= cx <= w + 0.6 and -0.6 <= cy <= d + 0.6 and not inside_wall(cx, cy)
            if clear:
                clear = not any(segment_hits_rect(cx, cy, p["x"], p["y"], fx) for p in framed for fx in walls)
            if clear:
                cam = {"x": cx, "y": cy, "z": height, "tx": tx, "ty": ty, "tz": EYE.get(lead.get("pose"), 1.5)}
                if fallback is None:
                    fallback = cam
                if all(project_ok(cam, p, size)[0] for p in framed):
                    chosen = cam
                    break
            dist *= 0.85
            if dist < 0.6:
                break
        return chosen, fallback

    # Stay on the requested side unless that side cannot frame the shot.
    # force_flip keeps later shots on the side an earlier shot already had to use.
    flipped = force_flip
    if force_flip:
        chosen, fallback = place(-dx, -dy)
    else:
        chosen, fallback = place(dx, dy)
        if not chosen:
            alt, alt_fallback = place(-dx, -dy)
            if alt:
                chosen, fallback = alt, alt_fallback
                flipped = True
    cam = chosen or fallback
    if cam:
        cam["flipped"] = flipped
        return cam, None
    # Last resort: requested side at a short distance, even if framing fails.
    dist = 1.2
    return {"x": tx + dx * dist, "y": ty + dy * dist, "z": height, "tx": tx, "ty": ty, "tz": EYE.get(lead.get("pose"), 1.5), "flipped": False}, None


def project_ok(cam, person, size):
    # Pinhole, horizontal FOV 54 deg, portrait 9:16 so vertical FOV is wider in angle? Use 40 deg vertical-equivalent via aspect.
    vx, vy = cam["tx"] - cam["x"], cam["ty"] - cam["y"]
    dist = math.hypot(vx, vy) or 0.01
    # camera looks at target; subject offset sideways
    sx, sy = person["x"] - cam["x"], person["y"] - cam["y"]
    # forward and right
    fwd = (vx / dist, vy / dist)
    right = (fwd[1], -fwd[0])
    depth = sx * fwd[0] + sy * fwd[1]
    if depth < 0.15:
        return False, "behind camera"
    lateral = sx * right[0] + sy * right[1]
    half_w = math.tan(math.radians(27)) * depth
    if abs(lateral) > half_w:
        return False, "outside horizontal frame"
    head = HEIGHT.get(person.get("pose"), 1.75)
    # Wide shots keep feet in frame. Closer sizes only need the head.
    half_h = half_w * (16 / 9)
    zs = (0.1, head) if size == "wide" else (head,)
    for z in zs:
        vz = z - cam["z"]
        if abs(vz) > half_h * 1.05 and size not in ("close", "insert", "medium_close"):
            return False, "outside vertical frame"
    # requested size: apparent height fraction
    frac = head / max(depth, 0.1)
    # Size is a request. Inside a small room the camera may be closer than the size wants.
    # Fail only when the framed body is not in frame, which the checks above already cover.
    return True, ""


def check_staging(world, staging, shots):
    problems = []
    sets, fixtures, anchors = index_world(world)
    sid = (staging or {}).get("set_id")
    if sid not in sets:
        return [f"set {sid} not in world"]
    st = sets[sid]
    amap = anchor_map(st)
    w, d = st["size"]["w"], st["size"]["d"]
    positions = {}
    for actor in staging.get("actors") or []:
        name = actor.get("character")
        aid = actor.get("anchor")
        if aid not in amap:
            problems.append(f"{name} anchor {aid} missing")
            continue
        an = amap[aid]
        pose = actor.get("pose") or "stand"
        if pose not in HEIGHT:
            problems.append(f"{name} pose {pose}")
        if not (BODY_R <= an["x"] <= w - BODY_R and BODY_R <= an["y"] <= d - BODY_R):
            problems.append(f"{name} outside room at {aid}")
        facing = actor.get("facing")
        facing_xy = (0.0, 1.0)
        if facing in amap:
            facing_xy = (amap[facing]["x"] - an["x"], amap[facing]["y"] - an["y"])
        positions[name] = {"x": an["x"], "y": an["y"], "pose": pose, "facing_xy": facing_xy, "anchor": aid}
    names = list(positions)
    for i, a in enumerate(names):
        for fx in st.get("fixtures") or []:
            if fx["kind"] in ("seat", "bed", "table", "counter") and positions[a]["pose"] in ("sit", "lie"):
                continue
            if fx["kind"] in ("door", "window", "stairs"):
                continue
            # Standing beside furniture is allowed. Fail only when the body centre is inside it.
            if fx["x"] - fx["w"] / 2 <= positions[a]["x"] <= fx["x"] + fx["w"] / 2 and fx["y"] - fx["d"] / 2 <= positions[a]["y"] <= fx["y"] + fx["d"] / 2:
                problems.append(f"{a} overlaps fixture {fx['id']}")
    # moves
    cursor = {name: dict(pos) for name, pos in positions.items()}
    shot_pos = []
    moves_by_shot = {}
    for mv in staging.get("moves") or []:
        moves_by_shot.setdefault(mv.get("shot"), []).append(mv)
    nshots = len(shots)
    for si in range(nshots):
        for mv in moves_by_shot.get(si, []):
            name = mv.get("character")
            dest = mv.get("to")
            if name not in cursor or dest not in amap:
                problems.append(f"shot {si} move {name} to {dest} unresolved")
                continue
            an = amap[dest]
            x1, y1 = cursor[name]["x"], cursor[name]["y"]
            for fx in st.get("fixtures") or []:
                if fx["kind"] in ("wall", "table", "counter", "bed") and segment_hits_rect(x1, y1, an["x"], an["y"], fx):
                    # allow if start or end is inside the fixture (standing at a counter)
                    if not (segment_hits_rect(x1, y1, x1, y1, fx) or segment_hits_rect(an["x"], an["y"], an["x"], an["y"], fx)):
                        problems.append(f"shot {si} walk {name} blocked by {fx['id']}")
            cursor[name]["x"], cursor[name]["y"] = an["x"], an["y"]
            if mv.get("pose"):
                cursor[name]["pose"] = mv["pose"]
        shot_pos.append({k: dict(v) for k, v in cursor.items()})
        names_now = list(cursor)
        for i, a in enumerate(names_now):
            for b in names_now[i + 1 :]:
                if math.hypot(cursor[a]["x"] - cursor[b]["x"], cursor[a]["y"] - cursor[b]["y"]) < BODY_R * 2:
                    problems.append(f"shot {si} {a} overlaps {b}")
    prev_order = None
    prev_side = None
    prev_pos = None
    flipped_sides = set()
    intent_rows = staging.get("shots") or []
    if len(intent_rows) != nshots:
        problems.append(f"camera intent count {len(intent_rows)} != shots {nshots}")
    for si, intent in enumerate(intent_rows):
        pos = shot_pos[si] if si < len(shot_pos) else positions
        side_key = intent.get("side") or "front"
        cam, err = solve_camera(st, intent, pos, force_flip=side_key in flipped_sides)
        if cam and cam.get("flipped"):
            flipped_sides.add(side_key)
        if err:
            problems.append(f"shot {si} {err}")
            continue
        if not ( -1.0 <= cam["x"] <= w + 1.0 and -1.0 <= cam["y"] <= d + 1.0):
            # camera may stand just outside a small room; flag only if far outside
            if not (-2.5 <= cam["x"] <= w + 2.5 and -2.5 <= cam["y"] <= d + 2.5):
                problems.append(f"shot {si} camera outside set")
        for name in intent.get("framed") or []:
            if name not in pos:
                problems.append(f"shot {si} framed {name} not placed")
                continue
            ok, why = project_ok(cam, pos[name], intent.get("size") or "medium")
            if not ok:
                problems.append(f"shot {si} {name} {why}")
            for fx in st.get("fixtures") or []:
                if fx["kind"] != "wall":
                    continue
                if segment_hits_rect(cam["x"], cam["y"], pos[name]["x"], pos[name]["y"], fx):
                    problems.append(f"shot {si} wall {fx['id']} between camera and {name}")
        framed = [n for n in intent.get("framed") or [] if n in pos]
        if len(framed) >= 2 and cam:
            # screen order by lateral offset
            vx, vy = cam["tx"] - cam["x"], cam["ty"] - cam["y"]
            dist = math.hypot(vx, vy) or 1
            right = (vy / dist, -vx / dist)
            ordered = sorted(framed, key=lambda n: (pos[n]["x"] - cam["x"]) * right[0] + (pos[n]["y"] - cam["y"]) * right[1])
            side = intent.get("side")
            laterals = [
                (pos[n]["x"] - cam["x"]) * right[0] + (pos[n]["y"] - cam["y"]) * right[1]
                for n in ordered
            ]
            # A flip counts only when the two bodies are clearly apart on screen
            # and neither actor moved since the previous shot.
            separated = max(laterals) - min(laterals) >= 0.25
            held = prev_pos is not None and all(
                name in prev_pos
                and abs(pos[name]["x"] - prev_pos[name]["x"]) < 0.05
                and abs(pos[name]["y"] - prev_pos[name]["y"]) < 0.05
                for name in ordered
            )
            if prev_order and prev_side == side and set(prev_order) == set(ordered) and prev_order != ordered and separated and held:
                problems.append(f"shot {si} screen left/right flipped against previous shot")
            prev_order, prev_side, prev_pos = ordered, side, {n: dict(pos[n]) for n in ordered}
    return problems


def classify(staging, shot_count):
    moves = staging.get("moves") or []
    moved_shots = {mv.get("shot") for mv in moves}
    rows = []
    for intent in staging.get("shots") or []:
        si = intent.get("index")
        cam_moves = (intent.get("move") or "static") != "static"
        actor_moves = si in moved_shots
        framed = intent.get("framed") or []
        size = intent.get("size") or ""
        if actor_moves or cam_moves:
            kind = "video"
        elif len(framed) >= 2:
            kind = "still"
        elif size in ("close", "medium_close", "insert") or len(framed) <= 1:
            kind = "none"
        else:
            kind = "still"
        rows.append({"shot": si, "class": kind})
    return rows


def scene_payload(scene, board, world):
    shots = []
    if board:
        for seg in board.get("segments") or []:
            for shot in seg.get("shots") or []:
                shots.append(shot)
    lines = "\n".join(f"{item['n']}| {item['text']}" for item in scene["lines"])
    shot_txt = "\n".join(
        f"{i}| size {sh.get('size')} move {sh.get('move')} | {sh.get('text')}" for i, sh in enumerate(shots)
    )
    user = (
        f"Episode world manifest:\n{json.dumps(world, ensure_ascii=False)}\n\n"
        f"Scene {scene['scene']} {scene['heading']}\n{lines}\n\n"
        f"Storyboard shots:\n{shot_txt or '(no storyboard shots; invent coverage from the lines, index from 0)'}"
    )
    return user, shots


def run_episode(script_path, boards_path, world_path, out_dir, episode, scene_ids):
    out = Path(out_dir)
    out.mkdir(parents=True, exist_ok=True)
    world = load_world(Path(world_path))
    scenes = {sc["scene"]: sc for sc in parse_script(script_path)}
    boards = {}
    if boards_path and Path(boards_path).exists():
        for board in json.loads(Path(boards_path).read_text()):
            boards[board.get("scene")] = board
    meter = Meter()
    report = []
    staging_all = []
    for sid in scene_ids:
        scene = scenes[sid]
        user, shots = scene_payload(scene, boards.get(sid), world)
        t0 = time.time()
        raw, finish = chat(meter, f"{episode}-{sid}", WORLD_SYS, user, timeout=180)
        parsed, clean = parse_json(raw)
        first_problems = []
        retried = False
        if not isinstance(parsed, dict):
            first_problems = ["reply was not JSON"]
        else:
            first_problems = validate_add(world, parsed.get("add"), episode, parsed.get("set_id"))
            if parsed.get("set_id") and not first_problems:
                trial = json.loads(json.dumps(world))
                apply_add(trial, parsed.get("add"), episode, parsed.get("set_id"))
                staging = parsed.get("staging") or {}
                staging["set_id"] = staging.get("set_id") or parsed.get("set_id")
                first_problems += check_staging(trial, staging, shots or [{}] * max(len(staging.get("shots") or []), 1))
        final = parsed
        final_problems = first_problems
        if first_problems:
            retried = True
            raw2, finish2 = chat(
                meter,
                f"{episode}-{sid}-retry",
                WORLD_SYS,
                user + "\nThe previous reply failed these checks. Return a corrected JSON. Add only missing ids; do not change existing ones.\n- "
                + "\n- ".join(first_problems[:12]),
                timeout=180,
            )
            parsed2, clean2 = parse_json(raw2)
            if isinstance(parsed2, dict):
                probs = validate_add(world, parsed2.get("add"), episode, parsed2.get("set_id"))
                if not probs:
                    trial = json.loads(json.dumps(world))
                    apply_add(trial, parsed2.get("add"), episode, parsed2.get("set_id"))
                    staging = parsed2.get("staging") or {}
                    staging["set_id"] = staging.get("set_id") or parsed2.get("set_id")
                    probs += check_staging(trial, staging, shots or [{}] * max(len(staging.get("shots") or []), 1))
                final, final_problems, clean, finish = parsed2, probs, clean2, finish2
        applied = False
        if isinstance(final, dict) and not validate_add(world, final.get("add"), episode, final.get("set_id")):
            apply_add(world, final.get("add"), episode, final.get("set_id"))
            applied = True
        staging = (final or {}).get("staging") if isinstance(final, dict) else {}
        if isinstance(staging, dict) and isinstance(final, dict):
            staging["set_id"] = staging.get("set_id") or final.get("set_id")
        classes = classify(staging or {}, len(shots))
        row = {
            "scene": sid,
            "heading": scene["heading"],
            "first_pass": not first_problems,
            "first_problems": first_problems,
            "retried": retried,
            "after_retry": not final_problems,
            "final_problems": final_problems,
            "applied": applied,
            "set_id": (staging or {}).get("set_id"),
            "classes": classes,
            "finish": finish,
            "clean": clean,
            "sec": round(time.time() - t0, 1),
        }
        report.append(row)
        staging_all.append({"scene": sid, "staging": staging, "problems": final_problems, "classes": classes})
        Path(world_path).write_text(json.dumps(world, ensure_ascii=False, indent=2))
        print(json.dumps({"scene": sid, "first": row["first_pass"], "after": row["after_retry"], "set": row["set_id"], "cny": round(meter.spent, 4)}, ensure_ascii=False), flush=True)
    (out / "report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2))
    (out / "staging.json").write_text(json.dumps(staging_all, ensure_ascii=False, indent=2))
    (out / "calls.json").write_text(json.dumps(meter.calls, ensure_ascii=False, indent=2))
    summary = {
        "episode": episode,
        "scenes": len(report),
        "first_pass": sum(1 for r in report if r["first_pass"]),
        "after_retry": sum(1 for r in report if r["after_retry"]),
        "input": sum(c["input"] for c in meter.calls),
        "cached": sum(c["cached"] for c in meter.calls),
        "output": sum(c["output"] for c in meter.calls),
        "cny": round(meter.spent, 4),
        "classes": {
            kind: sum(1 for r in report for c in r["classes"] if c["class"] == kind)
            for kind in ("video", "still", "none")
        },
    }
    (out / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2))
    return summary


def recheck_episode(world_path, staging_path, boards_path, script_path):
    world = load_world(Path(world_path))
    staging_all = json.loads(Path(staging_path).read_text())
    boards = {}
    if boards_path and Path(boards_path).exists():
        for board in json.loads(Path(boards_path).read_text()):
            boards[board.get("scene")] = board
    scenes = {sc["scene"]: sc for sc in parse_script(script_path)}
    rows = []
    for item in staging_all:
        sid = item["scene"]
        shots = []
        board = boards.get(sid) or {}
        for seg in board.get("segments") or []:
            shots.extend(seg.get("shots") or [])
        staging = item.get("staging") or {}
        problems = check_staging(world, staging, shots or [{}] * max(len(staging.get("shots") or []), 1))
        # id resolution
        sets, fixtures, anchors = index_world(world)
        unresolved = []
        if staging.get("set_id") not in sets:
            unresolved.append(staging.get("set_id"))
        for actor in staging.get("actors") or []:
            if actor.get("anchor") not in anchors:
                unresolved.append(actor.get("anchor"))
        rows.append({"scene": sid, "resolves": not unresolved, "unresolved": unresolved, "geometry": problems})
    return rows


if __name__ == "__main__":
    # world.py episode <script> <boards> <world> <outdir> <episode> <scene,scene>
    if sys.argv[1] == "recheck":
        rows = recheck_episode(sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5])
        print(json.dumps(rows, ensure_ascii=False, indent=2))
    else:
        summary = run_episode(sys.argv[2], sys.argv[3], sys.argv[4], sys.argv[5], sys.argv[6], sys.argv[7].split(","))
        print(json.dumps(summary, ensure_ascii=False))
