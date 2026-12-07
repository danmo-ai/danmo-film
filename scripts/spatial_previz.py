#!/usr/bin/env python3
"""Build frame-accurate Blender blockouts from Danmo Film's previz manifest.

Validate outside Blender:
  python3 scripts/spatial_previz.py manifest.json --validate-only
Render inside Blender:
  blender -b --python scripts/spatial_previz.py -- manifest.json -o build/previz
"""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

SCHEMA = "1.0"
# Bumped whenever the library geometry contract changes; the signature then
# forces an explicit rebuild instead of silently reusing stale geometry.
LIBRARY_BUILD = "5"


def load_manifest(path):
    with open(path, encoding="utf-8") as f:
        m = json.load(f)
    if m.get("schema_version") != SCHEMA:
        raise ValueError("unsupported previz manifest schema")
    if not m.get("shots") or m.get("fps", 0) <= 0 or m.get("width", 0) <= 0 or m.get("height", 0) <= 0:
        raise ValueError("shots, fps, width and height are required")
    seen = set()
    cursor = 1
    for shot in m["shots"]:
        if shot["id"] in seen or shot["group_id"] in seen:
            raise ValueError("duplicate shot/group id")
        seen.add(shot["id"])
        if shot["frame_start"] != cursor or shot["frame_end"] < shot["frame_start"]:
            raise ValueError(f"non-contiguous frame range for {shot['id']}")
        frames = shot["frame_end"] - shot["frame_start"] + 1
        if abs(frames / m["fps"] - shot["duration_sec"]) > 1e-6:
            raise ValueError(f"frame/duration mismatch for {shot['id']}")
        camera = shot["camera"]["start"]
        if camera["lens_mm"] <= 0 or camera["position"] == camera["target"]:
            raise ValueError(f"invalid camera for {shot['id']}")
        cursor = shot["frame_end"] + 1
    return m


def v3(value):
    return (float(value.get("x", 0)), float(value.get("y", 0)), float(value.get("z", 0)))


def entity_transform(space, entity_id, visiting=None):
    visiting = set() if visiting is None else visiting
    if entity_id in visiting:
        raise ValueError("cyclic parent frame")
    entity = next((e for e in space.get("entities", []) if e["entity_id"] == entity_id), None)
    if entity is None:
        raise ValueError(f"unknown entity {entity_id}")
    position, yaw = v3(entity.get("position", {})), float(entity.get("yaw_deg", 0))
    if not entity.get("parent_id"):
        return position, yaw
    visiting.add(entity_id)
    parent_position, parent_yaw = entity_transform(space, entity["parent_id"], visiting)
    angle = math.radians(parent_yaw)
    local = position
    rotated = (local[0] * math.cos(angle) - local[1] * math.sin(angle), local[0] * math.sin(angle) + local[1] * math.cos(angle), local[2])
    return tuple(parent_position[i] + rotated[i] for i in range(3)), yaw + parent_yaw


def anchor_position(space, anchor_id):
    anchor = next((a for a in space.get("anchors", []) if a["anchor_id"] == anchor_id), None)
    if anchor is None:
        raise ValueError(f"unknown anchor {anchor_id}")
    if not anchor.get("entity_id"):
        return v3(anchor.get("position", {}))
    position, yaw = entity_transform(space, anchor["entity_id"])
    local = v3(anchor.get("local_offset", {}))
    angle = math.radians(yaw)
    rotated = (local[0] * math.cos(angle) - local[1] * math.sin(angle), local[0] * math.sin(angle) + local[1] * math.cos(angle), local[2])
    return tuple(position[i] + rotated[i] for i in range(3))


def run(cmd):
    result = subprocess.run(cmd, text=True, capture_output=True)
    if result.returncode:
        raise RuntimeError(result.stderr or result.stdout)
    return result.stdout



def space_entity_signature(space):
    payload = json.dumps({"builder": LIBRARY_BUILD, "entities": space.get("entities", [])}, sort_keys=True, ensure_ascii=False)
    return hashlib.sha256(payload.encode("utf-8")).hexdigest()


def library_metadata_path(manifest):
    raw = manifest.get("asset_library")
    return Path(raw) if raw else None


def entity_shape(entity):
    shape = str(entity.get("shape") or "").strip().lower()
    if shape in {"box", "room_shell", "plane", "cylinder"}:
        return shape
    if str(entity.get("kind") or "").strip().lower() in {"wall", "room"}:
        return "room_shell"
    dims = v3(entity.get("dimensions", {}))
    if 0 < dims[2] < 0.02:
        return "plane"
    return "box"


def build_entity(entity, collection, material):
    """Create one entity as blockout geometry in the given collection.

    A wall is a room shell by default: solid boxes hide everyone standing in the
    room, which makes a previz clip look empty while the plan is correct.
    """
    import bpy

    position, yaw = entity["_world_position"], entity["_world_yaw"]
    dims = tuple(max(0.01, abs(x)) for x in v3(entity.get("dimensions", {})))
    shape = entity_shape(entity)
    mat = material(entity.get("kind") or "set")

    # SceneSpace positions are base-centre in metres: z is the floor/elevation
    # the entity stands on, not its geometric centre. Marks and character feet
    # also use z=0 at ground, so treating z as a centre would bury every set.
    root = bpy.data.objects.new("SETROOT_" + entity["entity_id"], None)
    root.empty_display_type = "PLAIN_AXES"
    root.location = (position[0], position[1], position[2])
    root.rotation_euler.z = math.radians(yaw)
    collection.objects.link(root)

    def cube(name, local, size):
        bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0))
        obj = bpy.context.object
        obj.name = name
        obj.parent = root
        obj.location = local
        obj.dimensions = size
        obj.data.materials.append(mat)
        for owner in list(obj.users_collection):
            owner.objects.unlink(obj)
        collection.objects.link(obj)
        return obj

    dx, dy, dz = dims
    if shape == "room_shell":
        # A cutaway set: floor plus four corner posts. Full-height walls hide
        # everyone whenever the camera sits outside the room, which makes a
        # correct plan look empty. Posts preserve footprint and height.
        t = 0.05
        post = 0.06
        cube("SETOBJ_" + entity["entity_id"] + "_floor", (0, 0, t / 2), (dx, dy, t))
        for sx in (-1, 1):
            for sy in (-1, 1):
                cube(
                    f"SETOBJ_{entity['entity_id']}_post_{'x' if sx > 0 else 'n'}{'y' if sy > 0 else 's'}",
                    (sx * (dx / 2 - post / 2), sy * (dy / 2 - post / 2), dz / 2),
                    (post, post, dz),
                )
    elif shape == "plane":
        cube("SETOBJ_" + entity["entity_id"], (0, 0, 0.01), (dx, dy, 0.01))
    elif shape == "cylinder":
        radius = max(dx, dy) / 2
        bpy.ops.mesh.primitive_cylinder_add(vertices=16, radius=radius, depth=dz, location=(0, 0, dz / 2))
        obj = bpy.context.object
        obj.name = "SETOBJ_" + entity["entity_id"]
        obj.parent = root
        obj.location.z = dz / 2
        obj.data.materials.append(mat)
        for owner in list(obj.users_collection):
            owner.objects.unlink(obj)
        collection.objects.link(obj)
    else:
        cube("SETOBJ_" + entity["entity_id"], (0, 0, dz / 2), dims)
    return root


def resolve_entity_world(space, entity):
    position, yaw = entity_transform(space, entity["entity_id"])
    enriched = dict(entity)
    enriched["_world_position"], enriched["_world_yaw"] = position, yaw
    return enriched


def build_set_collection(space):
    """Create one reusable SET_<space_id> collection in the current file."""
    import bpy
    import colorsys

    collection = bpy.data.collections.new("SET_" + space["space_id"])
    bpy.context.scene.collection.children.link(collection)
    cache = {}

    def material(key):
        key = key or "set"
        if key in cache:
            return cache[key]
        mat = bpy.data.materials.get("LIB_" + key) or bpy.data.materials.new("LIB_" + key)
        h = (sum(ord(c) for c in key) % 360) / 360.0
        mat.diffuse_color = (*colorsys.hsv_to_rgb(h, 0.55, 0.75), 1)
        cache[key] = mat
        return mat

    for entity in space.get("entities", []):
        build_entity(resolve_entity_world(space, entity), collection, material)
    return collection


def ensure_series_library(manifest):
    """Build the series-level Blender library when any set changed.

    The library owns set geometry. Episode/shot files link it, so a set is not
    copied into every episode. A per-space content signature makes updates
    explicit. Rebuilds start from an empty file so removing or reshaping an
    entity can never leave stale solid geometry behind.
    """
    lib_path = library_metadata_path(manifest)
    if lib_path is None:
        return None
    import bpy

    lib_path.parent.mkdir(parents=True, exist_ok=True)
    expected = {}
    for space in manifest.get("spaces", []):
        signature = space_entity_signature(space)
        expected[space["space_id"]] = {"signature": signature, "version": signature[:16]}
    if lib_path.exists():
        try:
            bpy.ops.wm.open_mainfile(filepath=str(lib_path))
            text = bpy.data.texts.get("DANMO_LIBRARY")
            metadata = json.loads(text.as_string()) if text else {}
            if metadata.get("schema") == "1" and metadata.get("spaces") == expected:
                return {"path": str(lib_path), "spaces": expected}
        except (TypeError, ValueError):
            pass
    bpy.ops.wm.read_factory_settings(use_empty=True)
    for space in manifest.get("spaces", []):
        build_set_collection(space)
    metadata = {"schema": "1", "series_id": manifest.get("series_id", ""), "spaces": expected}
    text = bpy.data.texts.new("DANMO_LIBRARY")
    text.write(json.dumps(metadata, ensure_ascii=False, indent=2, sort_keys=True))
    bpy.ops.wm.save_as_mainfile(filepath=str(lib_path))
    return {"path": str(lib_path), "spaces": expected}


def link_set_collection(manifest, space_id, library):
    """Link the shared set collection into the current shot scene."""
    if not library:
        return False
    import bpy

    name = "SET_" + space_id
    with bpy.data.libraries.load(library["path"], link=True) as (available, target):
        if name not in available.collections:
            raise ValueError(f"series asset library has no collection {name}")
        target.collections = [name]
    collection = target.collections[0]
    if collection is None:
        raise ValueError(f"failed to link collection {name} from {library['path']}")
    bpy.context.scene.collection.children.link(collection)
    return True


def write_episode_master(manifest, out, shot_files):
    """One episode working file whose scenes link the independently rendered shots.

    The episode file is the review/edit entry point. Each linked scene keeps its
    own camera, markers and frame range, so a single shot can be re-rendered and
    replaced without rebuilding the episode.
    """
    if not manifest.get("episode_id") or not shot_files:
        return None
    import bpy

    bpy.ops.wm.read_factory_settings(use_empty=True)
    linked = []
    for path in shot_files:
        with bpy.data.libraries.load(str(path), link=True) as (available, target):
            names = [name for name in available.scenes if name.startswith("PV_")]
            if not names:
                continue
            target.scenes = names
            linked.extend(names)
    master = out / f"episode_{manifest['episode_id']}.blend"
    bpy.ops.wm.save_as_mainfile(filepath=str(master))
    return master


def render_floor_plans(manifest, out):
    """One top orthographic plan per SceneSpace: entities, marks, every camera."""
    import bpy
    from mathutils import Vector
    import colorsys
    plans = out / "floor_plans"
    plans.mkdir(parents=True, exist_ok=True)
    spaces = {space["space_id"]: space for space in manifest.get("spaces", [])}
    for space_id, space in spaces.items():
        shots = [s for s in manifest["shots"] if s["space_id"] == space_id]
        if not shots:
            continue
        bpy.ops.wm.read_factory_settings(use_empty=True)
        scene = bpy.context.scene
        scene.render.engine = "BLENDER_WORKBENCH"
        scene.render.resolution_x = manifest["width"]
        scene.render.resolution_y = manifest["height"]
        scene.render.resolution_percentage = 100
        scene.display.shading.light = "STUDIO"
        scene.display.shading.color_type = "MATERIAL"
        scene.view_settings.view_transform = "Standard"
        xs, ys = [0.0], [0.0]

        def color(key):
            mat = bpy.data.materials.new("FP_" + key)
            h = (sum(ord(c) for c in key) % 360) / 360.0
            mat.diffuse_color = (*colorsys.hsv_to_rgb(h, 0.55, 0.75), 1)
            return mat

        for entity in space.get("entities", []):
            position, yaw = entity_transform(space, entity["entity_id"])
            dims = v3(entity.get("dimensions", {}))
            bpy.ops.mesh.primitive_cube_add(size=1, location=position)
            obj = bpy.context.object
            obj.name = "FP_ENV_" + entity["entity_id"]
            obj.dimensions = tuple(max(0.01, abs(v)) for v in dims)
            obj.rotation_euler.z = math.radians(yaw)
            obj.data.materials.append(color(entity["kind"] or "set"))
            xs += [position[0] - abs(dims[0]) / 2, position[0] + abs(dims[0]) / 2]
            ys += [position[1] - abs(dims[1]) / 2, position[1] + abs(dims[1]) / 2]
        for shot in shots:
            for mark in shot.get("entry", []):
                position = v3(mark["position"])
                bpy.ops.mesh.primitive_cylinder_add(vertices=12, radius=0.24, depth=1.35, location=(position[0], position[1], 0.675))
                bpy.context.object.name = "FP_" + mark["character_id"]
                bpy.context.object.data.materials.append(color(mark["character_id"]))
                xs.append(position[0]); ys.append(position[1])
            start = v3(shot["camera"]["start"]["position"])
            target = v3(shot["camera"]["start"]["target"])
            bpy.ops.mesh.primitive_cone_add(vertices=12, radius1=0.22, radius2=0.02, depth=0.55, location=start)
            camera_proxy = bpy.context.object
            camera_proxy.name = "FP_CAM_" + shot["camera"]["camera_id"].replace("CAM_", "")
            direction = Vector(target) - Vector(start)
            camera_proxy.rotation_euler = direction.to_track_quat("Z", "Y").to_euler()
            camera_proxy.data.materials.append(color("camera"))
            bpy.ops.object.text_add(location=(start[0], start[1], 0.04))
            label = bpy.context.object
            label.data.body = shot["camera"]["camera_id"]
            label.data.size = 0.18
            xs.append(start[0]); ys.append(start[1])
        for anchor in space.get("anchors", []):
            if anchor["anchor_id"] == "ground_origin":
                continue
            position = anchor_position(space, anchor["anchor_id"])
            xs.append(position[0]); ys.append(position[1])
        width = max(xs) - min(xs) + 1.0
        height = max(ys) - min(ys) + 1.0
        center = ((max(xs) + min(xs)) / 2, (max(ys) + min(ys)) / 2, 0)
        bpy.ops.object.camera_add(location=(center[0], center[1], 10))
        top = bpy.context.object
        top.name = "FP_CAM_TOP"
        top.data.type = "ORTHO"
        top.data.ortho_scale = max(width, height * manifest["width"] / manifest["height"]) * 1.15
        scene.camera = top
        scene.render.filepath = str(plans / f"{space_id}.png")
        bpy.ops.render.render(write_still=True)

def build_and_render(manifest, out, only_shot=None, animation=True):
    import bpy
    from mathutils import Vector

    out.mkdir(parents=True, exist_ok=True)
    library = ensure_series_library(manifest)
    render_floor_plans(manifest, out)
    spaces = {space["space_id"]: space for space in manifest.get("spaces", [])}
    shot_files = []
    for shot in manifest["shots"]:
        if only_shot and shot["id"] != only_shot:
            continue
        name = shot["id"]
        shot_dir = out / name
        shot_dir.mkdir(exist_ok=True)
        space = spaces[shot["space_id"]]
        bpy.ops.wm.read_factory_settings(use_empty=True)
        scene = bpy.context.scene
        scene.name = f"PV_{name}"
        scene.unit_settings.system = "METRIC"
        scene.render.fps = manifest["fps"]
        scene.frame_start, scene.frame_end = 1, shot["frame_end"] - shot["frame_start"] + 1
        scene.render.resolution_x, scene.render.resolution_y = manifest["width"], manifest["height"]
        scene.render.resolution_percentage = 100
        scene.render.engine = "BLENDER_WORKBENCH"
        scene.display.shading.light = "STUDIO"
        scene.display.shading.color_type = "MATERIAL"
        scene.view_settings.view_transform = "Standard"

        def material(key):
            mat = bpy.data.materials.new(key)
            h = (sum(ord(c) for c in key) % 360) / 360.0
            import colorsys
            mat.diffuse_color = (*colorsys.hsv_to_rgb(h, 0.65, 0.8), 1)
            return mat

        if not link_set_collection(manifest, shot["space_id"], library):
            # No series library requested: keep the standalone debug path.
            for entity in space.get("entities", []):
                build_entity(resolve_entity_world(space, entity), scene.collection, material)

        for state_index, state in enumerate(shot.get("entry", [])):
            exit_state = next((s for s in shot.get("exit", []) if s["character_id"] == state["character_id"]), state)
            key = state["character_id"]
            bpy.ops.object.empty_add(type="PLAIN_AXES", location=(0, 0, 0))
            root = bpy.context.object
            root.name = f"PV_{key}_root"
            root.scale = (1, 1, 1)  # never inherit a scaled proxy parent
            bpy.ops.mesh.primitive_cylinder_add(vertices=12, radius=0.24, depth=1.35)
            body = bpy.context.object
            body.name = f"PV_{key}_body"
            body.parent = root
            body.location = (0, 0, 0.7)
            body.data.materials.append(material(key))
            for frame, position, gaze in ((scene.frame_start, state["position"], state.get("gaze_point")), (scene.frame_end, exit_state["position"], exit_state.get("gaze_point"))):
                root.location = v3(position)
                yaw = 0.0
                if gaze:
                    # Gaze turns the standing proxy around Z. Tracking the full
                    # 3D vector with a Y-up quaternion tips the body over and a
                    # correct blocking then looks like an empty room.
                    direction = Vector(v3(gaze)) - Vector(v3(position))
                    if math.hypot(direction.x, direction.y) > 1e-6:
                        yaw = math.atan2(direction.y, direction.x) - math.pi / 2
                root.rotation_euler = (0.0, 0.0, yaw)
                root.keyframe_insert("location", frame=frame)
                root.keyframe_insert("rotation_euler", frame=frame)

        camera_data = bpy.data.cameras.new("Cam_" + name)
        camera = bpy.data.objects.new("Cam_" + name, camera_data)
        scene.collection.objects.link(camera)
        camera_data.sensor_width = shot["camera"]["start"]["sensor_width_mm"]
        camera_data.lens = shot["camera"]["start"]["lens_mm"]
        camera_data.clip_start, camera_data.clip_end = 0.01, 200
        scene.camera = camera
        for frame, pose in ((scene.frame_start, shot["camera"]["start"]), (scene.frame_end, shot["camera"]["end"])):
            camera.location = v3(pose["position"])
            target = Vector(v3(pose["target"]))
            camera.rotation_euler = (target - camera.location).to_track_quat("-Z", "Y").to_euler()
            camera.keyframe_insert("location", frame=frame)
            camera.keyframe_insert("rotation_euler", frame=frame)
        marker = scene.timeline_markers.new(name, frame=scene.frame_start)
        marker.camera = camera

        blend_path = shot_dir / f"{name}.blend"
        bpy.ops.wm.save_as_mainfile(filepath=str(blend_path))
        frames_dir = shot_dir / "frames"
        frames_dir.mkdir(exist_ok=True)
        render_frames = sorted({scene.frame_start, (scene.frame_start + scene.frame_end) // 2, scene.frame_end})
        if animation:
            render_frames = list(range(scene.frame_start, scene.frame_end + 1))
        for frame in render_frames:
            scene.frame_set(frame)
            scene.render.filepath = str(frames_dir / f"{frame:06d}.png")
            bpy.ops.render.render(write_still=True)
        if animation:
            part = shot_dir / f"{name}.part.mp4"
            final = shot_dir / f"{name}.mp4"
            expected = scene.frame_end - scene.frame_start + 1
            run(["ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-framerate", str(manifest["fps"]),
                 "-i", str(frames_dir / "%06d.png"), "-frames:v", str(expected), "-c:v", "libx264",
                 "-pix_fmt", "yuv420p", str(part)])
            info = None
            # ffprobe can observe a just-finalized MP4 before its frame index is
            # stable; retry briefly before declaring a corrupt clip.
            for _ in range(5):
                probe = run(["ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0",
                             "-show_entries", "stream=nb_read_frames,width,height,r_frame_rate", "-of", "json", str(part)])
                info = json.loads(probe)["streams"][0]
                if int(info["nb_read_frames"]) == expected:
                    break
                time.sleep(0.2)
            if info is None or int(info["nb_read_frames"]) != expected:
                raise RuntimeError(f"{name}: expected {expected} frames, got {info['nb_read_frames'] if info else 0}")
            os.replace(part, final)
        shot_files.append(blend_path)
        index = {"shot_id": name, "group_id": shot["group_id"], "frame_start": scene.frame_start, "frame_end": scene.frame_end, "camera": camera.name, "blend": str(blend_path), "guide_video": str(shot_dir / f"{name}.mp4") if animation else None,
                 "space_id": shot["space_id"], "asset_library": (library or {}).get("path"), "space_asset_signature": ((library or {}).get("spaces", {}).get(shot["space_id"]) or {}).get("signature")}
        (shot_dir / "index.json").write_text(json.dumps(index, ensure_ascii=False, indent=2), encoding="utf-8")
    master = write_episode_master(manifest, out, shot_files) if not only_shot else None
    manifest["episode_blend"] = str(master) if master else None
    (out / "previz_manifest.json").write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("manifest")
    parser.add_argument("-o", "--output", default="build/previz")
    parser.add_argument("--shot")
    parser.add_argument("--validate-only", action="store_true")
    parser.add_argument("--stills-only", action="store_true")
    args = parser.parse_args()
    manifest = load_manifest(args.manifest)
    if args.validate_only:
        print(json.dumps({"ok": True, "shots": len(manifest["shots"]), "frames": manifest["shots"][-1]["frame_end"]}))
        return
    build_and_render(manifest, Path(args.output), args.shot, not args.stills_only)


if __name__ == "__main__":
    main()