"""Blender white-model render from a world manifest plus episode staging.
Reuses the grey proxy conventions from rust-server/src/previz_blender.py:
metric Z-up, cutaway walls as floor strips and posts, upright proxies.
Run: blender -b -P render_world.py -- <packet.json> <outdir>
"""
import json
import math
import os
import sys

import bpy

PACKET = sys.argv[sys.argv.index("--") + 1]
OUT = sys.argv[sys.argv.index("--") + 2]


def paint(obj, shade):
    obj.color = (shade, shade, shade, 1.0)
    return obj


def box(name, loc, dims, shade=0.18):
    bpy.ops.mesh.primitive_cube_add(size=1, location=loc)
    obj = bpy.context.active_object
    obj.name = name
    obj.scale = (max(dims[0], 0.04), max(dims[1], 0.04), max(dims[2], 0.04))
    bpy.ops.object.transform_apply(location=False, rotation=False, scale=True)
    return paint(obj, shade)


def clear():
    bpy.ops.object.select_all(action="SELECT")
    bpy.ops.object.delete(use_global=False)


def build_set(st):
    w, d = st["size"]["w"], st["size"]["d"]
    box("ground", (w / 2, d / 2, -0.03), (w + 1, d + 1, 0.04), 0.35)
    heights = {"wall": 2.4, "door": 2.1, "window": 1.2, "table": 0.75, "seat": 0.45, "bed": 0.5, "counter": 0.9, "stairs": 0.4}
    for fx in st.get("fixtures") or []:
        h = heights.get(fx["kind"], 0.8)
        z = h / 2
        if fx["kind"] == "wall":
            box(fx["id"] + "_sill", (fx["x"], fx["y"], 0.03), (fx["w"], fx["d"], 0.06), 0.18)
            for i, (sx, sy) in enumerate(((-1, -1), (1, -1), (-1, 1), (1, 1))):
                bpy.ops.mesh.primitive_cylinder_add(radius=0.06, depth=h, location=(fx["x"] + sx * fx["w"] / 2, fx["y"] + sy * fx["d"] / 2, h / 2))
                post = bpy.context.active_object
                post.name = f"{fx['id']}_p{i}"
                paint(post, 0.18)
        elif fx["kind"] == "window":
            box(fx["id"], (fx["x"], fx["y"], 1.4), (fx["w"], max(fx["d"], 0.08), h), 0.55)
        else:
            box(fx["id"], (fx["x"], fx["y"], z), (fx["w"], fx["d"], h), 0.22 if fx["kind"] != "door" else 0.4)
    for an in st.get("anchors") or []:
        bpy.ops.mesh.primitive_cylinder_add(radius=0.08, depth=0.04, location=(an["x"], an["y"], 0.03))
        mark = bpy.context.active_object
        mark.name = an["id"]
        paint(mark, 0.7)


def proxy(name, x, y, pose, shade):
    root = bpy.data.objects.new(name, None)
    bpy.context.collection.objects.link(root)
    root.location = (x, y, 0)
    if pose == "sit":
        parts = [("body", (0, 0, 0.75), (0.28, 0.22, 0.55)), ("head", (0, 0, 1.15), (0.16, 0.16, 0.16)), ("leg", (0, 0.18, 0.4), (0.22, 0.4, 0.12))]
    elif pose == "lie":
        parts = [("body", (0, 0.2, 0.28), (0.28, 0.9, 0.16)), ("head", (0, 0.75, 0.32), (0.16, 0.16, 0.16))]
    elif pose == "crouch":
        parts = [("body", (0, 0, 0.55), (0.3, 0.24, 0.5)), ("head", (0, 0, 0.95), (0.16, 0.16, 0.16))]
    else:
        parts = [("body", (0, 0, 1.05), (0.28, 0.2, 0.7)), ("head", (0, 0, 1.58), (0.16, 0.16, 0.16)), ("leg", (0, 0, 0.4), (0.2, 0.16, 0.8))]
    for label, loc, dims in parts:
        obj = box(f"{name}_{label}", loc, dims, shade)
        obj.parent = root
    return root


def camera_at(cam):
    data = bpy.data.cameras.new("cam")
    data.lens = 32
    data.sensor_fit = "HORIZONTAL"
    obj = bpy.data.objects.new("cam", data)
    bpy.context.collection.objects.link(obj)
    obj.location = (cam["x"], cam["y"], cam["z"])
    direction = (cam["tx"] - cam["x"], cam["ty"] - cam["y"], cam["tz"] - cam["z"])
    obj.rotation_euler = direction_euler(direction)
    bpy.context.scene.camera = obj
    return obj


def direction_euler(direction):
    dx, dy, dz = direction
    yaw = math.atan2(dx, dy)
    horiz = math.hypot(dx, dy) or 0.01
    pitch = math.atan2(dz, horiz)
    # Blender camera looks down -Z; rotate so it looks along direction.
    return (math.pi / 2 - pitch, 0.0, -yaw + math.pi)


def setup_render(path, res=(540, 960)):
    scene = bpy.context.scene
    scene.render.engine = "BLENDER_WORKBENCH"
    scene.display.shading.light = "STUDIO"
    scene.display.shading.color_type = "OBJECT"
    scene.render.resolution_x, scene.render.resolution_y = res
    scene.render.filepath = path
    scene.render.image_settings.file_format = "PNG"
    scene.view_settings.view_transform = "Standard"


def main():
    packet = json.load(open(PACKET))
    os.makedirs(OUT, exist_ok=True)
    st = packet["set"]
    clear()
    build_set(st)
    shades = [0.75, 0.55, 0.9, 0.45]
    actors = {}
    for i, actor in enumerate(packet.get("actors") or []):
        actors[actor["character"]] = proxy(actor["character"], actor["x"], actor["y"], actor.get("pose") or "stand", shades[i % len(shades)])
    for i, item in enumerate(packet.get("dressing") or []):
        box(f"dress_{i}", (item["x"], item["y"], 0.15), (item.get("w") or 0.3, item.get("d") or 0.3, 0.3), 0.65)
    # top-down
    bpy.ops.object.camera_add(location=(st["size"]["w"] / 2, st["size"]["d"] / 2, max(st["size"]["w"], st["size"]["d"]) * 1.3))
    top = bpy.context.active_object
    top.rotation_euler = (0, 0, 0)
    top.data.type = "ORTHO"
    top.data.ortho_scale = max(st["size"]["w"], st["size"]["d"]) * 1.25
    bpy.context.scene.camera = top
    setup_render(os.path.join(OUT, "top.png"), (800, 800))
    bpy.ops.render.render(write_still=True)
    # one still per camera setup
    for shot in packet.get("shots") or []:
        cam = shot["camera"]
        # remove previous perspective cams named cam
        for obj in list(bpy.data.objects):
            if obj.name.startswith("cam"):
                bpy.data.objects.remove(obj, do_unlink=True)
        camera_at(cam)
        setup_render(os.path.join(OUT, f"shot_{shot['index']:02d}.png"))
        bpy.ops.render.render(write_still=True)
    # short clip: 8 frames per shot, actors slide to their shot positions
    scene = bpy.context.scene
    scene.render.fps = 8
    scene.frame_start = 1
    frames = max(len(packet.get("shots") or []), 1) * 8
    scene.frame_end = frames
    scene.render.image_settings.file_format = "FFMPEG"
    scene.render.ffmpeg.format = "MPEG4"
    scene.render.filepath = os.path.join(OUT, "clip.mp4")
    # key cameras and actor positions
    for shot in packet.get("shots") or []:
        frame = shot["index"] * 8 + 1
        for name, pos in (shot.get("positions") or {}).items():
            if name in actors:
                actors[name].location = (pos["x"], pos["y"], 0)
                actors[name].keyframe_insert("location", frame=frame)
    if packet.get("shots"):
        for obj in list(bpy.data.objects):
            if obj.type == "CAMERA" and obj.name != top.name:
                bpy.data.objects.remove(obj, do_unlink=True)
        camera_at(packet["shots"][0]["camera"])
        # hold first camera; clip is a blocking rehearsal, not a cut reel
    setup_render(os.path.join(OUT, "clip.mp4"), (540, 960))
    scene.render.image_settings.file_format = "FFMPEG"
    bpy.ops.render.render(animation=True)


if __name__ == "__main__":
    main()
