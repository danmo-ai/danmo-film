import json
import os
import shutil
import sys

import bpy
from bpy_extras.object_utils import world_to_camera_view
from mathutils import Vector

CONFIG = sys.argv[sys.argv.index("--") + 1]
GROUP_ID = sys.argv[sys.argv.index("--") + 2]


def load():
    with open(CONFIG, encoding="utf-8") as handle:
        return json.load(handle)


def clear_scene():
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)


def box(name, loc, dims):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    obj.scale = (max(dims[0], 0.05), max(dims[1], 0.05), max(dims[2], 0.05))
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return obj


def cylinder(name, loc, radius, depth):
    bpy.ops.mesh.primitive_cylinder_add(radius=radius, depth=depth, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    return obj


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


def place_cast(spatial, frame_start, frame_end):
    entry = {row.get("character_id"): row for row in spatial.get("entry") or []}
    exit_rows = {row.get("character_id"): row for row in spatial.get("exit") or []}
    ids = list(dict.fromkeys([*(entry.keys()), *(exit_rows.keys())]))
    proxies = []
    for character_id in ids:
        start = entry.get(character_id) or exit_rows.get(character_id) or {}
        end = exit_rows.get(character_id) or start
        start_pos = vec(start.get("position"), (0, 0, 0))
        end_pos = vec(end.get("position"), start_pos)
        proxy = cylinder(character_id or "cast", (start_pos[0], start_pos[1], start_pos[2] + 0.875), 0.25, 1.75)
        proxy.location = (start_pos[0], start_pos[1], start_pos[2] + 0.875)
        proxy.keyframe_insert(data_path="location", frame=frame_start)
        proxy.location = (end_pos[0], end_pos[1], end_pos[2] + 0.875)
        proxy.keyframe_insert(data_path="location", frame=frame_end)
        proxies.append((character_id, start_pos, end_pos))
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
        for character_id, start_pos, end_pos in proxies:
            pos = start_pos if label == "start" else end_pos
            head = project(scene, camera, (pos[0], pos[1], pos[2] + 1.75))
            feet = project(scene, camera, (pos[0], pos[1], pos[2]))
            rows.append({"frame": label, "character_id": character_id, "head": head, "feet": feet})
            if wide and not head["in_frame"]:
                failures.append(f"{character_id} head out of frame at {label}")
            if wide and not feet["in_frame"]:
                failures.append(f"{character_id} feet out of frame at {label}")
            if not wide and not head["in_frame"] and not feet["in_frame"]:
                failures.append(f"{character_id} is out of frame at {label}")
    return rows, failures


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
        if not world_has_set(space):
            build_space(space)
    else:
        clear_scene()
        build_space(space)

    spatial = group.get("spatial") or {}
    frames = int(group.get("duration_frames") or 1)
    proxies = place_cast(spatial, 1, frames)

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
