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


def load():
    with open(CONFIG, encoding="utf-8") as handle:
        return json.load(handle)


def clear_scene():
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)


def paint(obj, shade):
    obj.color = (shade, shade, shade, 1.0)
    return obj


def box(name, loc, dims, shade=SET):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    obj.scale = (max(dims[0], 0.05), max(dims[1], 0.05), max(dims[2], 0.05))
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return paint(obj, shade)


def cylinder(name, loc, radius, depth, shade=SET):
    bpy.ops.mesh.primitive_cylinder_add(radius=radius, depth=depth, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    return paint(obj, shade)


def look_at(obj, target):
    direction = Vector(target) - obj.location
    obj.rotation_euler = direction.to_track_quat("-Z", "Y").to_euler()


def vec(value, fallback):
    value = value or {}
    return (
        float(value.get("x") if value.get("x") is not None else fallback[0]),
        float(value.get("y") if value.get("y") is not None else fallback[1]),
        float(value.get("z") if value.get("z") is not None else fallback[2]),
    )


def build_space(space):
    box("previz_ground", (0, 0, -0.03), (40, 40, 0.02), GROUND)
    for entity in space.get("entities") or []:
        pos = vec(entity.get("position"), (0, 0, 0))
        dims = vec(entity.get("dimensions"), (1, 1, 1))
        name = entity.get("entity_id") or "entity"
        if entity.get("kind") == "wall":
            box(name + "_floor", (pos[0], pos[1], 0.02), (dims[0], dims[1], 0.04))
            for index, (px, py) in enumerate((
                (pos[0] - dims[0] / 2, pos[1] - dims[1] / 2),
                (pos[0] + dims[0] / 2, pos[1] - dims[1] / 2),
                (pos[0] - dims[0] / 2, pos[1] + dims[1] / 2),
                (pos[0] + dims[0] / 2, pos[1] + dims[1] / 2),
            )):
                cylinder(f"{name}_post_{index}", (px, py, dims[2] / 2), 0.08, dims[2])
        else:
            box(name, (pos[0], pos[1], pos[2] + dims[2] / 2), dims)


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


def pose_parts(mark):
    """Part transforms in the character's own frame: +Y is forward, or head-ward lying."""
    floor = vec(mark.get("position"), (0, 0, 0))[2]
    seat = float(mark.get("support_z", floor))
    posture = mark.get("posture") or "stand"
    flat = (math.pi / 2, 0.0, 0.0)
    up = (0.0, 0.0, 0.0)
    if posture == "sit":
        return {
            "legs": ((0, 0.22, seat + 0.08), (0.3, 0.45, 0.16), up),
            "body": ((0, 0, seat + 0.3), (0.2, 0.2, 0.6), up),
            "head": ((0, 0, seat + 0.72), (0.13, 0.13, 0.13), up),
            "nose": ((0, 0.15, seat + 0.72), (0.06, 0.1, 0.06), up),
            "hand": (0.27, 0.22, seat + 0.3),
        }
    if posture == "lie":
        return {
            "legs": ((0, -0.425, seat + 0.1), (0.3, 0.9, 0.18), up),
            "body": ((0, 0.325, seat + 0.14), (0.2, 0.14, 0.6), flat),
            "head": ((0, 0.75, seat + 0.14), (0.13, 0.13, 0.13), up),
            "nose": ((0, 0.75, seat + 0.29), (0.06, 0.06, 0.1), up),
            "hand": (0.3, 0.2, seat + 0.15),
        }
    return {
        "legs": ((0, 0, floor + 0.45), (0.3, 0.2, 0.9), up),
        "body": ((0, 0, floor + 1.2), (0.22, 0.22, 0.6), up),
        "head": ((0, 0, floor + 1.63), (0.13, 0.13, 0.13), up),
        "nose": ((0, 0.15, floor + 1.63), (0.06, 0.1, 0.06), up),
        "hand": (0.29, 0.1, floor + 1.0),
    }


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


def place_cast(spatial, shades, frame_start, frame_end):
    entry = {row.get("character_id"): row for row in spatial.get("entry") or []}
    exit_rows = {row.get("character_id"): row for row in spatial.get("exit") or []}
    proxies = []
    for cast in shades:
        character_id = cast.get("character_id")
        shade = float(cast.get("value", 0.85))
        start = entry.get(character_id) or exit_rows.get(character_id)
        if start is None:
            continue
        end = exit_rows.get(character_id) or start
        root = bpy.data.objects.new(character_id, None)
        bpy.context.scene.collection.objects.link(root)
        parts = {
            "legs": primitive("box", character_id + "_legs", root, shade),
            "body": primitive("cylinder", character_id + "_body", root, shade),
            "head": primitive("sphere", character_id + "_head", root, shade),
            # The marker contrasts with its own stand-in so facing stays readable.
            "nose": primitive("box", character_id + "_nose", root, 0.02 if shade > 0.2 else 0.85),
        }
        props = [
            (hand_side(raw), primitive("box", f"{character_id}_prop_{index}", root, PROP))
            for index, raw in enumerate(start.get("hand_props") or [])
        ]
        previous_yaw = None
        for mark, frame in ((start, frame_start), (end, frame_end)):
            x, y, _ = vec(mark.get("position"), (0, 0, 0))
            heading = vec(mark.get("heading"), (0, -1, 0))
            yaw = math.atan2(-heading[0], heading[1])
            if previous_yaw is not None:
                # Turn the short way round.
                yaw = previous_yaw + math.remainder(yaw - previous_yaw, math.tau)
            previous_yaw = yaw
            root.location = (x, y, 0)
            root.rotation_euler = (0, 0, yaw)
            root.keyframe_insert(data_path="location", frame=frame)
            root.keyframe_insert(data_path="rotation_euler", frame=frame)
            pose = pose_parts(mark)
            for name, obj in parts.items():
                obj.location, obj.scale, obj.rotation_euler = pose[name]
                for path in ("location", "scale", "rotation_euler"):
                    obj.keyframe_insert(data_path=path, frame=frame)
            hand = pose["hand"]
            for side, obj in props:
                obj.location = (hand[0] * side, hand[1] + (0.2 if side == 0 else 0.0), hand[2])
                obj.scale = (0.12, 0.12, 0.18)
                obj.keyframe_insert(data_path="location", frame=frame)
                obj.keyframe_insert(data_path="scale", frame=frame)
        proxies.append((character_id, start, end))
    return proxies


def project(scene, camera, point):
    co = world_to_camera_view(scene, camera, Vector(point))
    return {
        "x": co.x,
        "y": co.y,
        "depth": co.z,
        "in_frame": co.z > 0 and 0.0 <= co.x <= 1.0 and 0.0 <= co.y <= 1.0,
    }


def check_projection(scene, camera, proxies, wide):
    rows = []
    failures = []
    for frame, label in ((scene.frame_start, "start"), (scene.frame_end, "end")):
        scene.frame_set(frame)
        for character_id, start, end in proxies:
            head_point, feet_point = body_ends(start if label == "start" else end)
            head = project(scene, camera, head_point)
            feet = project(scene, camera, feet_point)
            rows.append({"frame": label, "character_id": character_id, "head": head, "feet": feet})
            if wide and not head["in_frame"]:
                failures.append(f"{character_id} head out of frame at {label}")
            if wide and not feet["in_frame"]:
                failures.append(f"{character_id} feet out of frame at {label}")
            if not wide and not head["in_frame"] and not feet["in_frame"]:
                failures.append(f"{character_id} is out of frame at {label}")
    return rows, failures


def style_render(scene):
    scene.view_settings.view_transform = "Standard"
    scene.view_settings.exposure = 0.8
    world = scene.world or bpy.data.worlds.new("PrevizWorld")
    scene.world = world
    world.color = (BACKGROUND, BACKGROUND, BACKGROUND)
    shading = scene.display.shading
    shading.light = "STUDIO"
    shading.color_type = "OBJECT"
    shading.show_object_outline = True


def main():
    packet = load()
    group = packet["group"]
    workdir = group["workdir"]
    os.makedirs(os.path.join(workdir, "frames"), exist_ok=True)
    world = packet.get("world") or {}
    blend = world.get("blend") or ""
    space_id = group.get("space_id") or ""
    space = next((row for row in packet.get("scene_spaces") or [] if row.get("space_id") == space_id), {"entities": []})
    if blend and os.path.isfile(blend) and world.get("read_only") is True:
        copied = os.path.join(workdir, "world_readonly.blend")
        shutil.copy2(blend, copied)
        bpy.ops.wm.open_mainfile(filepath=copied)
        for obj in bpy.data.objects:
            paint(obj, SET)
        if not world_has_set(space):
            build_space(space)
    else:
        clear_scene()
        build_space(space)

    spatial = group.get("spatial") or {}
    frames = int(group.get("duration_frames") or 1)
    proxies = place_cast(spatial, group.get("cast") or [], 1, frames)

    camera_data = bpy.data.cameras.new("PrevizCamera")
    start = ((spatial.get("camera") or {}).get("start") or {})
    end = ((spatial.get("camera") or {}).get("end") or start)
    camera_data.sensor_fit = "HORIZONTAL"
    camera_data.sensor_width = float(start.get("sensor_width_mm") or 36)
    camera = bpy.data.objects.new("PrevizCamera", camera_data)
    bpy.context.scene.collection.objects.link(camera)
    bpy.context.scene.camera = camera

    width, height = [int(part) for part in str(packet.get("output_size") or "720x1280").lower().split("x")]
    scene = bpy.context.scene
    scene.frame_start = 1
    scene.frame_end = frames
    scene.render.fps = int(packet.get("fps") or 24)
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

    def key(frame, cam):
        pos = vec(cam.get("position"), (0, -4, 1.7))
        target = vec(cam.get("target"), (0, 0, 1.2))
        camera.location = pos
        look_at(camera, target)
        camera_data.lens = float(cam.get("lens_mm") or 35)
        camera.keyframe_insert(data_path="location", frame=frame)
        camera.keyframe_insert(data_path="rotation_euler", frame=frame)
        camera_data.keyframe_insert(data_path="lens", frame=frame)

    key(1, start)
    key(frames, end)
    wide = str(group.get("shot_size") or "") in ("wide", "extreme_wide", "full")
    projection, failures = check_projection(scene, camera, proxies, wide)
    projection_path = os.path.join(workdir, "projection.json")
    with open(projection_path, "w", encoding="utf-8") as handle:
        json.dump({"wide": wide, "samples": projection, "failures": failures}, handle, ensure_ascii=False, indent=2)
    if failures:
        raise SystemExit("projection check failed: " + "; ".join(failures))

    blend_path = os.path.join(workdir, GROUP_ID + ".blend")
    bpy.ops.wm.save_as_mainfile(filepath=blend_path)
    scene.frame_set(1)
    bpy.ops.render.render(animation=True)
    start_png = os.path.join(workdir, "frames", f"{GROUP_ID}_0001.png")
    end_png = os.path.join(workdir, "frames", f"{GROUP_ID}_{frames:04d}.png")
    if os.path.isfile(start_png):
        shutil.copy2(start_png, os.path.join(workdir, "start.png"))
    if os.path.isfile(end_png):
        shutil.copy2(end_png, os.path.join(workdir, "end.png"))


if __name__ == "__main__":
    main()
