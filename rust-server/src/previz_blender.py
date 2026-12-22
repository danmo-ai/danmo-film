import json
import math
import os
import shutil
import sys

import bpy
from bpy_extras.object_utils import world_to_camera_view
from mathutils import Vector

CONFIG = sys.argv[sys.argv.index("--") + 1]
GROUP_ID = sys.argv[sys.argv.index("--") + 2]

# Linear-light gray levels. Cast shades come from the handoff.
BACKGROUND = 0.45
GROUND = 0.35
SET = 0.18
PROP = 0.65

# Metres. A shorter change of mark is a shift of weight, not a walk.
WALK_MIN = 0.15
STRIDE = 0.65
SWING = math.radians(28)
HIP = 0.9
FAST_WALK = 2.0
WIDE_SIZES = ("wide", "extreme_wide", "full")
# A single on one person is what these sizes mean, so others off screen are expected.
CLOSE_SIZES = ("medium_close", "close", "extreme_close")

UP = (0.0, 0.0, 0.0)
FLAT = (math.pi / 2, 0.0, 0.0)


def load():
    with open(CONFIG, encoding="utf-8") as handle:
        return json.load(handle)


def clear_scene():
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)


def paint(obj, shade):
    obj.color = (shade, shade, shade, 1.0)
    return obj


def box(name, loc, dims, shade=SET, yaw=0.0):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    obj.scale = (max(dims[0], 0.05), max(dims[1], 0.05), max(dims[2], 0.05))
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    obj.rotation_euler = (0, 0, yaw)
    return paint(obj, shade)


def cylinder(name, loc, radius, depth, shade=SET):
    bpy.ops.mesh.primitive_cylinder_add(radius=radius, depth=depth, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    return paint(obj, shade)


def vec(value, fallback):
    value = value or {}
    return (
        float(value.get("x") if value.get("x") is not None else fallback[0]),
        float(value.get("y") if value.get("y") is not None else fallback[1]),
        float(value.get("z") if value.get("z") is not None else fallback[2]),
    )


def turned(dx, dy, yaw):
    cos, sin = math.cos(yaw), math.sin(yaw)
    return dx * cos - dy * sin, dx * sin + dy * cos


def build_space(space):
    """Builds the set and returns object name -> display name."""
    box("previz_ground", (0, 0, -0.03), (40, 40, 0.02), GROUND)
    labels = {"previz_ground": "地面"}
    for entity in space.get("entities") or []:
        pos = vec(entity.get("position"), (0, 0, 0))
        dims = vec(entity.get("dimensions"), (1, 1, 1))
        name = entity.get("entity_id") or "entity"
        label = entity.get("name") or name
        yaw = math.radians(float(entity.get("yaw_deg") or 0))
        if entity.get("kind") == "wall":
            labels[box(name + "_floor", (pos[0], pos[1], 0.02), (dims[0], dims[1], 0.04), yaw=yaw).name] = label
            for index, (sx, sy) in enumerate(((-1, -1), (1, -1), (-1, 1), (1, 1))):
                dx, dy = turned(sx * dims[0] / 2, sy * dims[1] / 2, yaw)
                post = cylinder(f"{name}_post_{index}", (pos[0] + dx, pos[1] + dy, dims[2] / 2), 0.08, dims[2])
                labels[post.name] = label
        else:
            labels[box(name, (pos[0], pos[1], pos[2] + dims[2] / 2), dims, yaw=yaw).name] = label
    return labels


def inside(entity, x, y):
    pos = vec(entity.get("position"), (0, 0, 0))
    dims = vec(entity.get("dimensions"), (1, 1, 1))
    lx, ly = turned(x - pos[0], y - pos[1], -math.radians(float(entity.get("yaw_deg") or 0)))
    return abs(lx) <= dims[0] / 2 and abs(ly) <= dims[1] / 2


def world_has_set(space):
    names = {obj.name for obj in bpy.data.objects}
    for entity in space.get("entities") or []:
        entity_id = entity.get("entity_id") or ""
        if entity_id and (entity_id in names or any(name.startswith(entity_id) for name in names)):
            return True
    return False


def primitive(kind, name, parent, shade):
    """A unit mesh under `parent`, so posture changes only need transform keys."""
    if kind == "box":
        bpy.ops.mesh.primitive_cube_add(size=1)
    elif kind == "cylinder":
        bpy.ops.mesh.primitive_cylinder_add(radius=1, depth=1)
    else:
        bpy.ops.mesh.primitive_uv_sphere_add(radius=1)
    obj = bpy.context.active_object
    obj.name = name
    obj.parent = parent
    return paint(obj, shade)


def pose_parts(mark, posture=None):
    """Part transforms in the character's own frame: +Y is forward, or head-ward lying."""
    floor = vec(mark.get("position"), (0, 0, 0))[2]
    seat = float(mark.get("support_z", floor))
    posture = posture or mark.get("posture") or "stand"
    if posture == "sit":
        leg = lambda x: ((x, 0.22, seat + 0.08), (0.13, 0.45, 0.16), UP)
        return {
            "leg_l": leg(-0.08),
            "leg_r": leg(0.08),
            "body": ((0, 0, seat + 0.3), (0.2, 0.2, 0.6), UP),
            "head": ((0, 0, seat + 0.72), (0.13, 0.13, 0.13), UP),
            "nose": ((0, 0.15, seat + 0.72), (0.06, 0.1, 0.06), UP),
            "hand": ((0.27, 0.22, seat + 0.3), UP, UP),
        }
    if posture == "lie":
        leg = lambda x: ((x, -0.425, seat + 0.1), (0.13, 0.9, 0.18), UP)
        return {
            "leg_l": leg(-0.08),
            "leg_r": leg(0.08),
            "body": ((0, 0.325, seat + 0.14), (0.2, 0.14, 0.6), FLAT),
            "head": ((0, 0.75, seat + 0.14), (0.13, 0.13, 0.13), UP),
            "nose": ((0, 0.75, seat + 0.29), (0.06, 0.06, 0.1), UP),
            "hand": ((0.3, 0.2, seat + 0.15), UP, UP),
        }
    leg = lambda x: ((x, 0, floor + HIP / 2), (0.13, 0.2, HIP), UP)
    return {
        "leg_l": leg(-0.085),
        "leg_r": leg(0.085),
        "body": ((0, 0, floor + 1.2), (0.22, 0.22, 0.6), UP),
        "head": ((0, 0, floor + 1.63), (0.13, 0.13, 0.13), UP),
        "nose": ((0, 0.15, floor + 1.63), (0.06, 0.1, 0.06), UP),
        "hand": ((0.29, 0.1, floor + 1.0), UP, UP),
    }


def ease(t):
    t = min(max(t, 0.0), 1.0)
    return t * t * (3 - 2 * t)


def mix(a, b, t):
    return tuple(x + (y - x) * t for x, y in zip(a, b))


def mix_parts(a, b, t):
    return {name: tuple(mix(x, y, t) for x, y in zip(a[name], b[name])) for name in a}


def mix_yaw(a, b, t):
    return a + math.remainder(b - a, math.tau) * t


def yaw_of(x, y):
    return math.atan2(-x, y)


def mark_yaw(mark):
    heading = vec(mark.get("heading"), (0, -1, 0))
    return yaw_of(heading[0], heading[1])


class Walk:
    """One character's motion across the shot: get up, walk, settle, or just shift."""

    def __init__(self, start, end):
        self.start, self.end = start, end
        self.a = vec(start.get("position"), (0, 0, 0))
        self.b = vec(end.get("position"), (0, 0, 0))
        dx, dy = self.b[0] - self.a[0], self.b[1] - self.a[1]
        self.distance = math.hypot(dx, dy)
        self.walking = self.distance > WALK_MIN
        self.travel = yaw_of(dx, dy) if self.walking else mark_yaw(end)
        self.rise = 0.22 if self.walking and (start.get("posture") or "stand") != "stand" else 0.0
        self.settle = 0.22 if self.walking and (end.get("posture") or "stand") != "stand" else 0.0

    def walk_share(self):
        return 1.0 - self.rise - self.settle

    def at(self, s):
        """(position, yaw, parts) at linear shot progress s."""
        yaw_a, yaw_b = mark_yaw(self.start), mark_yaw(self.end)
        if not self.walking:
            t = ease(s)
            parts = mix_parts(pose_parts(self.start), pose_parts(self.end), t)
            return mix(self.a, self.b, t), mix_yaw(yaw_a, yaw_b, t), parts
        if s < self.rise:
            t = ease(s / self.rise)
            parts = mix_parts(pose_parts(self.start), pose_parts(self.start, "stand"), t)
            return self.a, mix_yaw(yaw_a, self.travel, t), parts
        if self.settle and s > 1.0 - self.settle:
            t = ease((s - (1.0 - self.settle)) / self.settle)
            parts = mix_parts(pose_parts(self.end, "stand"), pose_parts(self.end), t)
            return self.b, mix_yaw(self.travel, yaw_b, t), parts
        u = (s - self.rise) / self.walk_share()
        t = ease(u)
        position = mix(self.a, self.b, t)
        yaw = self.travel
        if not self.rise and u < 0.2:
            yaw = mix_yaw(yaw_a, self.travel, ease(u / 0.2))
        if not self.settle and u > 0.8:
            yaw = mix_yaw(self.travel, yaw_b, ease((u - 0.8) / 0.2))
        parts = mix_parts(pose_parts(self.start, "stand"), pose_parts(self.end, "stand"), t)
        angle = SWING * math.sin(self.distance * t / STRIDE * math.pi) * min(1.0, u / 0.15, (1.0 - u) / 0.15)
        for name, sign in (("leg_l", 1), ("leg_r", -1)):
            (x, _, z), scale, _ = parts[name]
            swing = angle * sign
            hip = z + HIP / 2
            parts[name] = (
                (x, math.sin(swing) * HIP / 2, hip - math.cos(swing) * HIP / 2),
                scale,
                (swing, 0.0, 0.0),
            )
        return position, yaw, parts


def body_ends(mark):
    """Head and feet in world space, for the projection check."""
    x, y, floor = vec(mark.get("position"), (0, 0, 0))
    seat = float(mark.get("support_z", floor))
    heading = vec(mark.get("heading"), (0, -1, 0))
    posture = mark.get("posture") or "stand"
    if posture == "sit":
        return (x, y, seat + 0.85), (x, y, seat)
    if posture == "lie":
        head = (x + heading[0] * 0.88, y + heading[1] * 0.88, seat + 0.3)
        return head, (x - heading[0] * 0.875, y - heading[1] * 0.875, seat)
    return (x, y, floor + 1.75), (x, y, floor)


def hand_side(raw):
    hand = str(raw).partition(":")[2].strip()
    if hand in ("left", "left_hand", "左手"):
        return -1
    if hand in ("both", "both_hands", "双手"):
        return 0
    return 1


def place_cast(spatial, shades, frames):
    entry = {row.get("character_id"): row for row in spatial.get("entry") or []}
    exit_rows = {row.get("character_id"): row for row in spatial.get("exit") or []}
    proxies = []
    for cast in shades:
        character_id = cast.get("character_id")
        shade = float(cast.get("value", 0.85))
        head_shade = float(cast.get("head_value", shade))
        start = entry.get(character_id) or exit_rows.get(character_id)
        if start is None:
            continue
        end = exit_rows.get(character_id) or start
        walk = Walk(start, end)
        root = bpy.data.objects.new(character_id, None)
        bpy.context.scene.collection.objects.link(root)
        parts = {
            "leg_l": primitive("box", character_id + "_leg_l", root, shade),
            "leg_r": primitive("box", character_id + "_leg_r", root, shade),
            "body": primitive("cylinder", character_id + "_body", root, shade),
            "head": primitive("sphere", character_id + "_head", root, head_shade),
            # The marker contrasts with its own head so facing stays readable.
            "nose": primitive("box", character_id + "_nose", root, 0.02 if head_shade > 0.2 else 0.85),
        }
        props = [
            (hand_side(raw), primitive("box", f"{character_id}_prop_{index}", root, PROP))
            for index, raw in enumerate(start.get("hand_props") or [])
        ]
        track = []
        for frame in range(1, frames + 1):
            s = (frame - 1) / (frames - 1) if frames > 1 else 0.0
            position, yaw, pose = walk.at(s)
            root.location = (position[0], position[1], 0)
            root.rotation_euler = (0, 0, yaw)
            root.keyframe_insert(data_path="location", frame=frame)
            root.keyframe_insert(data_path="rotation_euler", frame=frame)
            for name, obj in parts.items():
                obj.location, obj.scale, obj.rotation_euler = pose[name]
                for path in ("location", "scale", "rotation_euler"):
                    obj.keyframe_insert(data_path=path, frame=frame)
            hand = pose["hand"][0]
            for side, obj in props:
                obj.location = (hand[0] * side, hand[1] + (0.2 if side == 0 else 0.0), hand[2])
                obj.scale = (0.12, 0.12, 0.18)
                obj.keyframe_insert(data_path="location", frame=frame)
                obj.keyframe_insert(data_path="scale", frame=frame)
            head = pose["head"][0]
            dx, dy = turned(head[0], head[1], yaw)
            track.append({"feet": position, "head": (position[0] + dx, position[1] + dy, head[2])})
        proxies.append({
            "id": character_id,
            "name": cast.get("name") or character_id,
            "walk": walk,
            "track": track,
        })
    return proxies


def shake(t, rate, phase):
    return math.sin(math.tau * rate * t + phase) + 0.5 * math.sin(math.tau * rate * 2.3 * t + phase * 2.0)


def place_camera(camera, data, spatial, proxies, frames, fps):
    rig = spatial.get("camera") or {}
    start = rig.get("start") or {}
    end = rig.get("end") or start
    a_pos = Vector(vec(start.get("position"), (0, -4, 1.7)))
    b_pos = Vector(vec(end.get("position"), tuple(a_pos)))
    a_aim = Vector(vec(start.get("target"), (0, 0, 1.2)))
    b_aim = Vector(vec(end.get("target"), tuple(a_aim)))
    handheld = rig.get("movement") == "handheld"
    subject = rig.get("subject_character_id")
    followed = next((p["track"] for p in proxies if p["id"] == subject), None) if rig.get("movement") == "pan" else None
    head = lambda index: Vector(followed[index]["head"])
    previous = None
    for frame in range(1, frames + 1):
        t = ease((frame - 1) / (frames - 1)) if frames > 1 else 0.0
        position = a_pos.lerp(b_pos, t)
        aim = a_aim.lerp(b_aim, t)
        if followed:
            # A walk has its own timing, so the pan turns with the head and only
            # its place in the frame eases from the first aim to the last.
            aim = head(frame - 1) + (a_aim - head(0)).lerp(b_aim - head(-1), t)
        if handheld:
            seconds = (frame - 1) / fps
            forward = (aim - position).normalized()
            right = forward.cross(Vector((0, 0, 1))).normalized()
            up = right.cross(forward)
            position += right * 0.008 * shake(seconds, 1.3, 0.0) + up * 0.007 * shake(seconds, 1.9, 0.6)
            aim += right * 0.012 * shake(seconds, 1.1, 2.1) + up * 0.010 * shake(seconds, 1.7, 4.0)
        rotation = (aim - position).to_track_quat("-Z", "Y")
        # Keep each frame's angles next to the last one, so motion blur and
        # external tools never see a spin through the +-180 degree seam.
        euler = rotation.to_euler("XYZ", previous) if previous else rotation.to_euler("XYZ")
        previous = euler.copy()
        camera.location = position
        camera.rotation_euler = euler
        data.lens = float(start.get("lens_mm") or 35)
        camera.keyframe_insert(data_path="location", frame=frame)
        camera.keyframe_insert(data_path="rotation_euler", frame=frame)
    data.keyframe_insert(data_path="lens", frame=1)


def project(scene, camera, point):
    co = world_to_camera_view(scene, camera, Vector(point))
    return {
        "x": co.x,
        "y": co.y,
        "depth": co.z,
        "in_frame": co.z > 0 and 0.0 <= co.x <= 1.0 and 0.0 <= co.y <= 1.0,
    }


def check_projection(scene, camera, proxies, size, key):
    """Both ends of the shot must hold the framing the gate promised: a wide shot
    the whole cast, an insert or empty shot nobody, any other size someone."""
    wide = size in WIDE_SIZES
    rows, failures, outside = [], [], []
    for frame, label, shown in ((scene.frame_start, "start", "首帧"), (scene.frame_end, "end", "尾帧")):
        scene.frame_set(frame)
        missing = []
        for proxy in proxies:
            walk = proxy["walk"]
            head_point, feet_point = body_ends(walk.start if label == "start" else walk.end)
            head = project(scene, camera, head_point)
            feet = project(scene, camera, feet_point)
            rows.append({"frame": label, "character_id": proxy["id"], "head": head, "feet": feet})
            if wide and not head["in_frame"]:
                failures.append(f"{shown}里{proxy['name']}的头部不在画内")
            if wide and not feet["in_frame"]:
                failures.append(f"{shown}里{proxy['name']}的脚不在画内")
            if not wide and not head["in_frame"] and not feet["in_frame"]:
                missing.append((proxy["id"], f"{shown}里{proxy['name']}不在画内"))
        if size not in ("insert", "empty") and proxies and len(missing) == len(proxies):
            failures.extend(line for _, line in missing)
        else:
            # A tight frame holds its subject; the rest of the cast may be out of it.
            outside.extend(line for who, line in missing if who in key)
    return rows, failures, outside


def review_motion(scene, camera, proxies, space, labels, wide, fps):
    """Problems an operator should look at. They never stop the render."""
    warnings = []
    frames = scene.frame_end
    entities = [row for row in space.get("entities") or [] if row.get("kind") != "wall"]
    seconds = lambda index: f"{index / fps:.1f}"
    samples = sorted(set(range(0, frames, 4)) | {frames - 1})
    blocked = {}
    left_frame = {}
    seen = set()
    depsgraph = None
    for index in samples:
        scene.frame_set(index + 1)
        depsgraph = bpy.context.evaluated_depsgraph_get()
        origin = camera.matrix_world.translation.copy()
        for proxy in proxies:
            head = Vector(proxy["track"][index]["head"])
            head_view = project(scene, camera, head)
            feet_view = project(scene, camera, proxy["track"][index]["feet"])
            gone = not head_view["in_frame"] and (wide or not feet_view["in_frame"])
            if not gone:
                seen.add(proxy["id"])
            elif proxy["id"] in seen and index < frames - 1:
                left_frame.setdefault(proxy["id"], index)
            if not head_view["in_frame"]:
                continue
            direction = head - origin
            hit, _, _, _, obj, _ = scene.ray_cast(depsgraph, origin, direction.normalized(), distance=max(direction.length - 0.16, 0.0))
            if hit and not obj.name.startswith(proxy["id"] + "_"):
                blocker = next((other["name"] for other in proxies if obj.name.startswith(other["id"] + "_")), None)
                blocked.setdefault(proxy["id"], []).append(blocker or labels.get(obj.name) or obj.name)
        for entity in entities:
            top = vec(entity.get("position"), (0, 0, 0))[2] + vec(entity.get("dimensions"), (1, 1, 1))[2]
            x, y, z = origin
            if z < top and inside(entity, x, y):
                message = f"机位穿进了{entity.get('name') or entity.get('entity_id')}"
                if message not in warnings:
                    warnings.append(message)

    for proxy in proxies:
        name, walk = proxy["name"], proxy["walk"]
        hits = blocked.get(proxy["id"], [])
        share = len(hits) / len(samples)
        if share >= 0.3:
            blocker = max(set(hits), key=hits.count)
            warnings.append(f"{name}的头部约 {share:.0%} 的时间被{blocker}挡住")
        if proxy["id"] in left_frame:
            warnings.append(f"{name}在约 {seconds(left_frame[proxy['id']])} 秒时出画")
        if not walk.walking:
            continue
        duration = frames / fps * walk.walk_share()
        if walk.distance / duration > FAST_WALK:
            warnings.append(f"{name}要在 {duration:.1f} 秒内走 {walk.distance:.1f} 米，走得过快")
        supports = {walk.start.get("support_name"), walk.end.get("support_name")}
        for entity in entities:
            label = entity.get("name") or entity.get("entity_id")
            base = vec(entity.get("position"), (0, 0, 0))[2]
            top = base + vec(entity.get("dimensions"), (1, 1, 1))[2]
            if label in supports or top < 0.35 or base > 1.0:
                continue
            if any(inside(entity, row["feet"][0], row["feet"][1]) for row in proxy["track"]):
                warnings.append(f"{name}的走位穿过{label}")

    for index, first in enumerate(proxies):
        for second in proxies[index + 1:]:
            for frame, (a, b) in enumerate(zip(first["track"], second["track"])):
                if math.hypot(a["feet"][0] - b["feet"][0], a["feet"][1] - b["feet"][1]) < 0.3:
                    warnings.append(f"{first['name']}和{second['name']}在约 {seconds(frame)} 秒时重叠")
                    break
    return warnings


def style_render(scene):
    scene.view_settings.view_transform = "Standard"
    scene.view_settings.exposure = 0.8
    world = scene.world or bpy.data.worlds.new("PrevizWorld")
    scene.world = world
    world.color = (BACKGROUND, BACKGROUND, BACKGROUND)
    # Flat grey volumes do not gain from the default eight samples.
    scene.display.render_aa = "5"
    shading = scene.display.shading
    shading.light = "STUDIO"
    shading.color_type = "OBJECT"
    shading.show_object_outline = True


def report_frame(scene, *_):
    print(f"PREVIZ_FRAME {scene.frame_current}", flush=True)


def main():
    packet = load()
    group = packet["group"]
    workdir = group["workdir"]
    os.makedirs(os.path.join(workdir, "frames"), exist_ok=True)
    world = packet.get("world") or {}
    blend = world.get("blend") or ""
    space_id = group.get("space_id") or ""
    space = next((row for row in packet.get("scene_spaces") or [] if row.get("space_id") == space_id), {"entities": []})
    labels = {}
    if blend and os.path.isfile(blend) and world.get("read_only") is True:
        copied = os.path.join(workdir, "world_readonly.blend")
        shutil.copy2(blend, copied)
        bpy.ops.wm.open_mainfile(filepath=copied)
        for obj in bpy.data.objects:
            paint(obj, SET)
        if not world_has_set(space):
            labels = build_space(space)
    else:
        clear_scene()
        labels = build_space(space)

    spatial = group.get("spatial") or {}
    frames = int(group.get("duration_frames") or 1)
    fps = int(packet.get("fps") or 24)
    proxies = place_cast(spatial, group.get("cast") or [], frames)

    camera_data = bpy.data.cameras.new("PrevizCamera")
    start = ((spatial.get("camera") or {}).get("start") or {})
    camera_data.sensor_fit = "HORIZONTAL"
    camera_data.sensor_width = float(start.get("sensor_width_mm") or 36)
    camera = bpy.data.objects.new("PrevizCamera", camera_data)
    bpy.context.scene.collection.objects.link(camera)
    bpy.context.scene.camera = camera

    width, height = [int(part) for part in str(packet.get("output_size") or "720x1280").lower().split("x")]
    scene = bpy.context.scene
    scene.frame_start = 1
    scene.frame_end = frames
    scene.render.fps = fps
    scene.render.resolution_x = width
    scene.render.resolution_y = height
    scene.render.resolution_percentage = 100
    scene.render.image_settings.file_format = "PNG"
    scene.render.filepath = os.path.join(workdir, "frames", GROUP_ID + "_####")
    scene.render.use_file_extension = True
    try:
        scene.render.engine = "BLENDER_WORKBENCH"
    except Exception:
        scene.render.engine = "CYCLES"
    style_render(scene)
    place_camera(camera, camera_data, spatial, proxies, frames, fps)

    size = str(group.get("shot_size") or "")
    wide = size in WIDE_SIZES
    rig = spatial.get("camera") or {}
    subject = rig.get("subject_character_id")
    # Without a subject the server kept the authored frame, so anyone missing is news.
    key = {subject, *(rig.get("speaker_character_ids") or [])} if subject else {p["id"] for p in proxies}
    projection, failures, outside = check_projection(scene, camera, proxies, size, key)
    warnings = [] if failures else outside + review_motion(scene, camera, proxies, space, labels, wide, fps)
    projection_path = os.path.join(workdir, "projection.json")
    with open(projection_path, "w", encoding="utf-8") as handle:
        json.dump({"wide": wide, "samples": projection, "failures": failures, "warnings": warnings}, handle, ensure_ascii=False, indent=2)
    if failures:
        print("PREVIZ_ERROR 构图检查未通过：" + "；".join(failures), flush=True)
        raise SystemExit(1)

    blend_path = os.path.join(workdir, GROUP_ID + ".blend")
    bpy.context.preferences.filepaths.save_version = 0
    scene.frame_set(1)
    bpy.ops.wm.save_as_mainfile(filepath=blend_path)
    bpy.app.handlers.render_post.append(report_frame)
    bpy.ops.render.render(animation=True)
    start_png = os.path.join(workdir, "frames", f"{GROUP_ID}_0001.png")
    end_png = os.path.join(workdir, "frames", f"{GROUP_ID}_{frames:04d}.png")
    if os.path.isfile(start_png):
        shutil.copy2(start_png, os.path.join(workdir, "start.png"))
    if os.path.isfile(end_png):
        shutil.copy2(end_png, os.path.join(workdir, "end.png"))


if __name__ == "__main__":
    main()
