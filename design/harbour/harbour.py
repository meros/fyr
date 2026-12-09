# The status screen's harbour (V0.harbour-render): Fyr's lighthouse (design/logo/lighthouse.blend) on its islet in a
# calm sea, rendered with Cycles. Two moods: "day" (a soft evening, for the light theme) and "night" (for the dark one).
#   blender -b -P harbour.py -- MODE OUT_DIR [WIDTH] [SAMPLES]
# Writes OUT_DIR/harbour-MODE-WIDTH.png and OUT_DIR/harbour-MODE.blend.
import math
import os
import random
import sys

import bpy
from mathutils import Vector

argv = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
MODE = argv[0] if argv else "day"
OUT = argv[1] if len(argv) > 1 else "/tmp"
WIDTH = int(argv[2]) if len(argv) > 2 else 960
SAMPLES = int(argv[3]) if len(argv) > 3 else 128
ASPECT = 8 / 3  # shown at up to 480 x 180
NIGHT = MODE == "night"
HERE = os.path.dirname(os.path.abspath(__file__))
LOGO = os.path.join(HERE, "..", "logo", "lighthouse.blend")


def srgb(c):
    return tuple(x / 12.92 if x <= 0.04045 else ((x + 0.055) / 1.055) ** 2.4 for x in c)


def lerp(a, b, t):
    return tuple(x + (y - x) * t for x, y in zip(a, b))


bpy.ops.wm.read_factory_settings(use_empty=True)
scene = bpy.context.scene
random.seed(7)

# --- The lighthouse: the logo's own meshes and lamp light, without its camera, studio lights or beams. -------------
with bpy.data.libraries.load(LOGO, link=False) as (src, dst):
    dst.objects = [n for n in src.objects if not n.startswith(("Cone", "Camera", "Area", "Sun"))]
for o in dst.objects:
    scene.collection.objects.link(o)
lamp_light = bpy.data.objects["Point"]
LAMP_Z = lamp_light.location.z
LAMP = (1.0, 0.42, 0.04)
lamp_light.data.energy = 220 if NIGHT else 90
# The logo's world-lit tower white reads grey under a real sky: a touch brighter here.
bpy.data.materials["tower"].node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = (*srgb((0.97, 0.97, 0.96)), 1)
bpy.data.materials["lamp"].node_tree.nodes["Principled BSDF"].inputs["Emission Strength"].default_value = 30 if NIGHT else 18


def mat(name, color, rough=0.8, bump=0.0, bump_scale=6.0):
    m = bpy.data.materials.new(name)
    m.use_nodes = True
    nt = m.node_tree
    b = nt.nodes["Principled BSDF"]
    b.inputs["Base Color"].default_value = (*srgb(color), 1)
    b.inputs["Roughness"].default_value = rough
    if bump:
        n = nt.nodes.new("ShaderNodeTexNoise")
        n.inputs["Scale"].default_value = bump_scale
        n.inputs["Detail"].default_value = 8
        bp = nt.nodes.new("ShaderNodeBump")
        bp.inputs["Strength"].default_value = bump
        nt.links.new(n.outputs["Fac"], bp.inputs["Height"])
        nt.links.new(bp.outputs["Normal"], b.inputs["Normal"])
    return m


m_rock = bpy.data.materials["rock"]
m_rock_top = bpy.data.materials["rocktop"]
m_wet = mat("wet rock", (0.16, 0.19, 0.22), rough=0.35, bump=0.4)
m_far = mat("far land", (0.30, 0.36, 0.42) if not NIGHT else (0.06, 0.08, 0.11), rough=1.0)


def boulder(loc, r, sq=(1, 0.85, 0.6), m=None, subdiv=2, seed=0):
    bpy.ops.mesh.primitive_ico_sphere_add(subdivisions=subdiv, radius=r, location=loc)
    b = bpy.context.object
    b.scale = sq
    b.rotation_euler = (random.uniform(-0.3, 0.3), random.uniform(-0.3, 0.3), random.uniform(0, 6.28))
    rng = random.Random(seed)
    for v in b.data.vertices:
        v.co *= 1 + rng.uniform(-0.12, 0.12)
    mod = b.modifiers.new("bevel", "BEVEL")
    mod.width, mod.segments = 0.02, 2
    b.data.materials.append(m or m_rock)
    return b


# The islet grows past the logo's mound: a wider, lower shelf of rock, then a skirt of wet boulders at the sea.
bpy.ops.mesh.primitive_ico_sphere_add(subdivisions=4, radius=1, location=(0, 0, -0.12))
shelf = bpy.context.object
shelf.scale = (1.9, 1.7, 0.34)
rng = random.Random(3)
for v in shelf.data.vertices:
    v.co *= 1 + rng.uniform(-0.06, 0.06)
shelf.data.materials.append(m_wet)
# The islet grows past the logo's mound: a skirt of wet boulders where it meets the sea.
for i in range(22):
    a = i / 22 * 2 * math.pi + random.uniform(-0.15, 0.15)
    d = random.uniform(1.0, 1.5)
    boulder((d * math.cos(a), d * math.sin(a), random.uniform(-0.1, 0.1)), random.uniform(0.24, 0.46), sq=(1, 0.85, 0.85), m=(m_rock, m_wet, m_rock_top)[i % 3], seed=i)
for i in range(14):
    a = i / 14 * 2 * math.pi + random.uniform(-0.2, 0.2)
    d = random.uniform(1.6, 2.2)
    boulder((d * math.cos(a), d * math.sin(a), -0.15), random.uniform(0.18, 0.34), sq=(1, 0.8, 0.45), m=m_wet, seed=20 + i)
for i in range(6):
    a = random.uniform(0, 2 * math.pi)
    d = random.uniform(2.4, 3.0)
    boulder((d * math.cos(a), d * math.sin(a), -0.12), random.uniform(0.08, 0.14), m=m_wet, seed=40 + i)

# Far land: low headlands on the horizon to the left, soft with distance.
for x, y, sx, sz in ((-80, -120, 18, 1.7), (-60, -126, 14, 1.0), (-40, -130, 10, 0.6), (70, -160, 22, 0.9), (92, -150, 9, 1.3)):
    bpy.ops.mesh.primitive_uv_sphere_add(radius=1, segments=48, ring_count=24, location=(x, y, -0.4))
    h = bpy.context.object
    h.scale = (sx, 5, sz)
    h.data.materials.append(m_far)
    for p in h.data.polygons:
        p.use_smooth = True

# --- The sea: a large plane, glossy, with small and long waves in its normal. ------------------------------------------
bpy.ops.mesh.primitive_plane_add(size=600, location=(0, 0, -0.08))
sea = bpy.context.object
ms = bpy.data.materials.new("sea")
ms.use_nodes = True
nt = ms.node_tree
b = nt.nodes["Principled BSDF"]
b.inputs["Base Color"].default_value = (*srgb((0.04, 0.11, 0.20) if not NIGHT else (0.01, 0.02, 0.035)), 1)
b.inputs["Roughness"].default_value = 0.06
b.inputs["IOR"].default_value = 1.33
tc = nt.nodes.new("ShaderNodeTexCoord")
mp = nt.nodes.new("ShaderNodeMapping")
mp.inputs["Scale"].default_value = (1, 4, 1)  # waves stretched across the view
w1 = nt.nodes.new("ShaderNodeTexWave")
w1.inputs["Scale"].default_value = 1.6
w1.inputs["Distortion"].default_value = 6
w1.inputs["Detail"].default_value = 3
n1 = nt.nodes.new("ShaderNodeTexNoise")
n1.inputs["Scale"].default_value = 3
n1.inputs["Detail"].default_value = 6
mx = nt.nodes.new("ShaderNodeMath")
mx.operation = "ADD"
bp = nt.nodes.new("ShaderNodeBump")
bp.inputs["Strength"].default_value = 0.3
bp.inputs["Distance"].default_value = 0.2
nt.links.new(tc.outputs["Object"], mp.inputs["Vector"])
nt.links.new(mp.outputs["Vector"], w1.inputs["Vector"])
nt.links.new(mp.outputs["Vector"], n1.inputs["Vector"])
nt.links.new(w1.outputs["Fac"], mx.inputs[0])
nt.links.new(n1.outputs["Fac"], mx.inputs[1])
nt.links.new(mx.outputs[0], bp.inputs["Height"])
nt.links.new(bp.outputs["Normal"], b.inputs["Normal"])
sea.data.materials.append(ms)

# --- Sky: a hand-made gradient (the camera sees it), and a dim matching light for the scene. ---------------------------
if NIGHT:
    ZENITH, HORIZON, GLOW = (0.012, 0.025, 0.06), (0.09, 0.14, 0.26), (0.22, 0.28, 0.42)
else:
    ZENITH, HORIZON, GLOW = (0.20, 0.40, 0.76), (1.0, 0.64, 0.40), (1.0, 0.50, 0.22)
world = bpy.data.worlds.new("sky")
scene.world = world
world.use_nodes = True
nt = world.node_tree
bg = nt.nodes["Background"]
tc = nt.nodes.new("ShaderNodeTexCoord")
sep = nt.nodes.new("ShaderNodeSeparateXYZ")
ramp = nt.nodes.new("ShaderNodeValToRGB")
cr = ramp.color_ramp
cr.elements[0].position, cr.elements[0].color = 0.0, (*srgb(HORIZON), 1)
cr.elements[1].position, cr.elements[1].color = 0.2, (*srgb(ZENITH), 1)
# Between the horizon and the zenith a pale band, not their grey mix.
for pos, c in ((0.035, (1.0, 0.82, 0.62)), (0.09, (0.56, 0.72, 0.93))) if not NIGHT else ((0.04, lerp(HORIZON, ZENITH, 0.4)),):
    e = cr.elements.new(pos)
    e.color = (*srgb(c), 1)
nt.links.new(tc.outputs["Generated"], sep.inputs[0])
nt.links.new(sep.outputs["Z"], ramp.inputs["Fac"])
# A glow toward the sun (day) or the moon (night): the dot of the view direction with that direction.
# The camera's frame, worked out here so the sun or the moon can be put on a point of the picture.
CAM_LOC, CAM_TARGET, LENS, SHIFT_X = Vector((13.5, 20.0, 2.0)), Vector((0, 0, 1.55)), 50, -0.16
_q = (CAM_TARGET - CAM_LOC).to_track_quat("-Z", "Y")
_f, _r, _u = _q @ Vector((0, 0, -1)), _q @ Vector((1, 0, 0)), _q @ Vector((0, 1, 0))


def frame_dir(fx, fy):
    """The world direction through the picture's point fx, fy (each -0.5..0.5, from the centre, y up)."""
    return (_f + _r * ((fx + SHIFT_X) * 36 / LENS) + _u * (fy * 36 / ASPECT / LENS)).normalized()


glow_dir = frame_dir(-0.27, 0.085) if not NIGHT else frame_dir(-0.33, 0.33)
dot = nt.nodes.new("ShaderNodeVectorMath")
dot.operation = "DOT_PRODUCT"
dot.inputs[1].default_value = glow_dir
pw = nt.nodes.new("ShaderNodeMath")
pw.operation = "POWER"
pw.use_clamp = True
pw.inputs[1].default_value = 16
mixc = nt.nodes.new("ShaderNodeMix")
mixc.data_type = "RGBA"
mixc.blend_type = "SCREEN"
mixc.inputs["B"].default_value = (*srgb(GLOW), 1)
nt.links.new(tc.outputs["Generated"], dot.inputs[0])
nt.links.new(dot.outputs["Value"], pw.inputs[0])
nt.links.new(pw.outputs[0], mixc.inputs["Factor"])
nt.links.new(ramp.outputs["Color"], mixc.inputs["A"])
out = mixc.outputs["Result"]
if NIGHT:
    # Stars: sparse bright points from a fine Voronoi, only above the horizon.
    vo = nt.nodes.new("ShaderNodeTexVoronoi")
    vo.inputs["Scale"].default_value = 260
    vo.feature = "F1"
    lt = nt.nodes.new("ShaderNodeMath")
    lt.operation = "LESS_THAN"
    lt.inputs[1].default_value = 0.08
    rnd = nt.nodes.new("ShaderNodeMath")
    rnd.operation = "GREATER_THAN"
    rnd.inputs[1].default_value = 0.82
    mul = nt.nodes.new("ShaderNodeMath")
    mul.operation = "MULTIPLY"
    up = nt.nodes.new("ShaderNodeMapRange")
    up.inputs["From Min"].default_value = 0.02
    up.inputs["From Max"].default_value = 0.2
    mul2 = nt.nodes.new("ShaderNodeMath")
    mul2.operation = "MULTIPLY"
    nt.links.new(tc.outputs["Generated"], vo.inputs["Vector"])
    nt.links.new(vo.outputs["Distance"], lt.inputs[0])
    nt.links.new(vo.outputs["Color"], rnd.inputs[0])
    nt.links.new(lt.outputs[0], mul.inputs[0])
    nt.links.new(rnd.outputs[0], mul.inputs[1])
    nt.links.new(sep.outputs["Z"], up.inputs["Value"])
    nt.links.new(mul.outputs[0], mul2.inputs[0])
    nt.links.new(up.outputs["Result"], mul2.inputs[1])
    add = nt.nodes.new("ShaderNodeMix")
    add.data_type = "RGBA"
    add.blend_type = "ADD"
    add.inputs["B"].default_value = (0.9, 0.92, 1.0, 1)
    nt.links.new(mul2.outputs[0], add.inputs["Factor"])
    nt.links.new(out, add.inputs["A"])
    out = add.outputs["Result"]
nt.links.new(out, bg.inputs["Color"])
bg.inputs["Strength"].default_value = 1.0

# --- Light: a low warm sun (day) or a cool moon (night). ---------------------------------------------------------------
bpy.ops.object.light_add(type="SUN")
sun = bpy.context.object
sun.rotation_euler = (-glow_dir).to_track_quat("-Z", "Y").to_euler()
sun.visible_glossy = False  # the sea reflects the disc and the sky, not a wide light
if NIGHT:
    sun.data.energy, sun.data.color, sun.data.angle = 0.6, srgb((0.7, 0.8, 1.0)), math.radians(1)
else:
    sun.data.energy, sun.data.color, sun.data.angle = 3.2, srgb((1.0, 0.86, 0.7)), math.radians(2)

if NIGHT:
    bpy.ops.object.light_add(type="AREA", location=(10, 6, 6))
    fl = bpy.context.object
    fl.data.energy, fl.data.size, fl.data.color = 260, 6, srgb((0.55, 0.68, 1.0))
    fl.rotation_euler = (Vector((0, 0, 1.5)) - fl.location).to_track_quat("-Z", "Y").to_euler()

# The moon (night) or the low sun's disc (day) as a visible emitter far away, in the glow's direction.
far = 380
bpy.ops.mesh.primitive_uv_sphere_add(radius=3.2 if NIGHT else 4.5, location=glow_dir * far)
disc = bpy.context.object
md = bpy.data.materials.new("disc")
md.use_nodes = True
dn = md.node_tree
for n in list(dn.nodes):
    dn.nodes.remove(n)
em = dn.nodes.new("ShaderNodeEmission")
em.inputs["Color"].default_value = (*srgb((0.92, 0.94, 1.0) if NIGHT else (1.0, 0.66, 0.36)), 1)
em.inputs["Strength"].default_value = 5.0 if NIGHT else 4.0
o = dn.nodes.new("ShaderNodeOutputMaterial")
dn.links.new(em.outputs[0], o.inputs["Surface"])
disc.data.materials.append(md)
disc.visible_shadow = False

# --- Beams: long amber cones from the lamp, fading outward; they cast no shadow. ---------------------------------------
beam_len = 9.0 if NIGHT else 6.0
for heading, strength in ((math.radians(200), 1.0), (math.radians(20), 0.7)):
    bm = bpy.data.materials.new("beam")
    bm.use_nodes = True
    nt = bm.node_tree
    for n in list(nt.nodes):
        nt.nodes.remove(n)
    out = nt.nodes.new("ShaderNodeOutputMaterial")
    mix = nt.nodes.new("ShaderNodeMixShader")
    tr = nt.nodes.new("ShaderNodeBsdfTransparent")
    emb = nt.nodes.new("ShaderNodeEmission")
    emb.inputs["Color"].default_value = (*srgb((1.0, 0.62, 0.22)), 1)
    emb.inputs["Strength"].default_value = (1.6 if NIGHT else 0.9) * strength
    tcb = nt.nodes.new("ShaderNodeTexCoord")
    sepb = nt.nodes.new("ShaderNodeSeparateXYZ")
    mr = nt.nodes.new("ShaderNodeMapRange")
    mr.inputs["From Min"].default_value = -beam_len / 2
    mr.inputs["From Max"].default_value = beam_len / 2
    mr.inputs["To Min"].default_value = 0.0
    mr.inputs["To Max"].default_value = 0.42 if NIGHT else 0.28
    pwb = nt.nodes.new("ShaderNodeMath")
    pwb.operation = "POWER"
    pwb.inputs[1].default_value = 2.2
    nt.links.new(tcb.outputs["Object"], sepb.inputs[0])
    nt.links.new(sepb.outputs["Z"], mr.inputs["Value"])
    nt.links.new(mr.outputs["Result"], pwb.inputs[0])
    nt.links.new(pwb.outputs[0], mix.inputs["Fac"])
    nt.links.new(tr.outputs[0], mix.inputs[1])
    nt.links.new(emb.outputs[0], mix.inputs[2])
    nt.links.new(mix.outputs[0], out.inputs["Surface"])
    d = Vector((math.cos(heading), math.sin(heading), -0.02)).normalized()
    centre = Vector((0, 0, LAMP_Z)) + d * (beam_len / 2 + 0.38)
    bpy.ops.mesh.primitive_cone_add(vertices=48, radius1=0.9, radius2=0.12, depth=beam_len, location=centre)
    beam = bpy.context.object
    beam.rotation_euler = (-d).to_track_quat("Z", "Y").to_euler()
    beam.data.materials.append(bm)
    beam.visible_shadow = False
    for p in beam.data.polygons:
        p.use_smooth = True

# --- Camera: low over the water, the lighthouse right of centre, the sky and its glow on the left. ---------------------
bpy.ops.object.camera_add(location=CAM_LOC)
cam = bpy.context.object
scene.camera = cam
cam.data.lens = LENS
cam.data.sensor_width = 36
cam.data.shift_x = SHIFT_X
cam.rotation_euler = _q.to_euler()
cam.data.clip_end = 1000

# --- Render. -------------------------------------------------------------------------------------------------------------
r = scene.render
r.engine = "CYCLES"
scene.cycles.samples = SAMPLES
scene.cycles.use_denoising = True
scene.cycles.device = "CPU"
r.resolution_x = WIDTH
r.resolution_y = round(WIDTH / ASPECT)
r.resolution_percentage = 100
r.image_settings.file_format = "PNG"
r.image_settings.color_mode = "RGB"
scene.view_settings.view_transform = "AgX"
scene.view_settings.look = "AgX - Punchy" if not NIGHT else "AgX - Medium High Contrast"
scene.view_settings.exposure = -0.25 if not NIGHT else 0.3
r.filepath = f"{OUT}/harbour-{MODE}-{WIDTH}.png"
bpy.ops.render.render(write_still=True)
bpy.ops.wm.save_as_mainfile(filepath=f"{OUT}/harbour-{MODE}.blend", compress=True)
print("WROTE", r.filepath)
