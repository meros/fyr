# Status screen harbour

The all-clear picture on the status screen (V0.harbour-render): the logo's lighthouse (`../logo/lighthouse.blend`) on its islet in a calm sea, rendered with Blender Cycles.

| File | What |
|---|---|
| `harbour.py` | Builds the scene around the logo's model and renders it. The only source of truth. |
| `harbour-day-1440.png`, `harbour-night-1440.png` | The masters: a golden evening (light theme) and a night with the beams lit (dark theme). |
| `../../web/assets/harbour/{day,night}.webp` | The shipped pictures, 960 × 360 (2× the 480 × 180 display). |

Render again (Blender 5.2, CPU; about a minute each at 192 samples):

```sh
nix shell nixpkgs#blender --command blender -b -P design/harbour/harbour.py -- day OUT 1440 192
nix shell nixpkgs#blender --command blender -b -P design/harbour/harbour.py -- night OUT 1440 192
for m in day night; do ffmpeg -y -i OUT/harbour-$m-1440.png -vf scale=960:360:flags=lanczos -c:v libwebp -quality 84 -compression_level 6 web/assets/harbour/$m.webp; done
```

A change to the logo's model shows here on the next render.

## Iterations

| Pass | Review |
|---|---|
| 1 | The camera was too close (it cut the tower off), the sky was flat beige, the sun was huge and the beams were heavy. |
| 2 | Framed, but the sky was a grey mix of its two ends and the islet was a raft of pebbles. |
| 3–4 | A pale band between the horizon and the zenith, a cool fill on the tower at night and a wider islet; the sun and the moon were out of the frame. |
| 5–6 | The sun and the moon are placed on a point of the picture (`frame_dir`). The sea reflected the wide sun lamp, so the lamp is hidden from glossy rays and only the disc leaves a path. |
| 7–10 | A warmer evening, a sun half under the horizon and a rock shelf under the boulders. Shipped. |
