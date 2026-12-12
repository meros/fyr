// V0.stl-preview: an STL drawn with WebGL in the viewer. One finger or the mouse turns it, a pinch or the wheel
// zooms, a double press puts it back. Z is up, as in CAD. No library: one shaded mesh needs none.

import { useEffect, useRef, useState } from "preact/hooks";
import { formatSize } from "./attach.ts";
import { MAX_STL_BYTES, parseStl, type Mesh } from "./stl.ts";

const VS = `attribute vec3 p;attribute vec3 n;uniform mat4 mvp;uniform mat3 nm;varying vec3 vn;
void main(){vn=nm*n;gl_Position=mvp*vec4(p,1.0);}`;
// Two lights from the camera's side and a little ambient; a back face (an open mesh seen from inside) is darker.
const FS = `precision mediump float;varying vec3 vn;
void main(){vec3 n=normalize(vn);if(!gl_FrontFacing)n=-n;
float d=max(dot(n,normalize(vec3(0.4,0.6,1.0))),0.0)*0.75+max(dot(n,normalize(vec3(-0.6,-0.2,0.5))),0.0)*0.25;
vec3 c=vec3(0.62,0.70,0.78)*(0.22+d);if(!gl_FrontFacing)c*=0.55;gl_FragColor=vec4(c,1.0);}`;

type Body = { state: "loading" } | { state: "note"; note: string } | { state: "mesh"; mesh: Mesh };

interface View {
  yaw: number;
  pitch: number;
  dist: number;
}
/** dist is a share of the distance that fits the model's bounding sphere in the box, whatever its shape. */
const HOME: View = { yaw: -0.6, pitch: 0.45, dist: 1 };
const FOVY = 0.7;

/** The STL at `src`, drawn to fill its box. `size` is the file's size when known, to refuse one too large to read. */
export function StlView({ src, size }: { src: string; size?: number }) {
  const [body, setBody] = useState<Body>({ state: "loading" });
  useEffect(() => {
    if (size !== undefined && size > MAX_STL_BYTES) return setBody({ state: "note", note: `This model is ${formatSize(size)}, too large to show here. Download it to open it.` });
    setBody({ state: "loading" });
    const stop = new AbortController();
    fetch(src, { signal: stop.signal, credentials: "same-origin" })
      .then((r) => (r.ok ? r.arrayBuffer() : Promise.reject(new Error(String(r.status)))))
      .then((buf) => {
        if (stop.signal.aborted) return;
        if (buf.byteLength > MAX_STL_BYTES) return setBody({ state: "note", note: `This model is ${formatSize(buf.byteLength)}, too large to show here. Download it to open it.` });
        const mesh = parseStl(buf);
        setBody(mesh ? { state: "mesh", mesh } : { state: "note", note: "This file holds no triangles the viewer can read. Download it to open it." });
      })
      .catch(() => {
        if (!stop.signal.aborted) setBody({ state: "note", note: "The model could not be read: it is gone, or its host does not answer." });
      });
    return () => stop.abort();
  }, [src, size]);
  if (body.state === "mesh") return <MeshCanvas mesh={body.mesh} />;
  return <div class="stl-note">{body.state === "loading" ? "Loading…" : body.note}</div>;
}

function MeshCanvas({ mesh }: { mesh: Mesh }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const cv = canvas.current;
    const gl = cv?.getContext("webgl", { antialias: true });
    if (!cv || !gl) return setFailed(true);
    const prog = program(gl);
    if (!prog) return setFailed(true);
    gl.useProgram(prog);
    // Centred on its bounds and scaled to a unit radius, so the camera needs no knowledge of the model's units.
    const c = [0, 1, 2].map((a) => (mesh.min[a] + mesh.max[a]) / 2);
    const r = Math.hypot(mesh.max[0] - mesh.min[0], mesh.max[1] - mesh.min[1], mesh.max[2] - mesh.min[2]) / 2 || 1;
    const buf = (data: Float32Array, name: string) => {
      const b = gl.createBuffer();
      gl.bindBuffer(gl.ARRAY_BUFFER, b);
      gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
      const loc = gl.getAttribLocation(prog, name);
      gl.enableVertexAttribArray(loc);
      gl.vertexAttribPointer(loc, 3, gl.FLOAT, false, 0, 0);
      return b;
    };
    const bp = buf(mesh.positions, "p");
    const bn = buf(mesh.normals, "n");
    const uMvp = gl.getUniformLocation(prog, "mvp");
    const uNm = gl.getUniformLocation(prog, "nm");
    gl.enable(gl.DEPTH_TEST);
    gl.clearColor(0.02, 0.03, 0.045, 1);

    let view = { ...HOME };
    let frame = 0;
    const draw = () => {
      frame = 0;
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = Math.max(1, Math.round(cv.clientWidth * dpr));
      const h = Math.max(1, Math.round(cv.clientHeight * dpr));
      if (cv.width !== w || cv.height !== h) {
        cv.width = w;
        cv.height = h;
      }
      gl.viewport(0, 0, w, h);
      gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT);
      // model: centre, unit scale; view: turn by yaw around Z, then pitch, then back off by dist
      const rot = mul3(rotX(-Math.PI / 2 + view.pitch), rotZ(view.yaw));
      const model = mat4(rot, 1 / r, c);
      const half = Math.min(FOVY / 2, Math.atan(Math.tan(FOVY / 2) * (w / h)));
      const fit = 1.05 / Math.sin(half);
      const proj = perspective(FOVY, w / h, 0.02, 200);
      const mv = model;
      mv[14] -= view.dist * fit;
      gl.uniformMatrix4fv(uMvp, false, mul4(proj, mv));
      gl.uniformMatrix3fv(uNm, false, rot);
      gl.drawArrays(gl.TRIANGLES, 0, mesh.triangles * 3);
    };
    const redraw = () => {
      if (!frame) frame = requestAnimationFrame(draw);
    };
    redraw();
    const ro = new ResizeObserver(redraw);
    ro.observe(cv);

    const pts = new Map<number, { x: number; y: number }>();
    let pinch = 0;
    let lastTap = 0;
    const zoom = (f: number) => {
      view.dist = Math.min(8, Math.max(0.15, view.dist * f));
      redraw();
    };
    const down = (e: PointerEvent) => {
      if (e.pointerType === "mouse" && e.button !== 0) return;
      cv.setPointerCapture?.(e.pointerId);
      pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (pts.size === 2) {
        const [a, b] = [...pts.values()];
        pinch = Math.hypot(a.x - b.x, a.y - b.y);
      }
      // a double tap puts the model back (touch sends no dependable dblclick with touch-action: none)
      if (e.pointerType !== "mouse" && pts.size === 1) {
        if (e.timeStamp - lastTap < 300) {
          view = { ...HOME };
          redraw();
        }
        lastTap = e.timeStamp;
      }
    };
    const move = (e: PointerEvent) => {
      const was = pts.get(e.pointerId);
      if (!was) return;
      const now = { x: e.clientX, y: e.clientY };
      pts.set(e.pointerId, now);
      if (pts.size === 1) {
        view.yaw += (now.x - was.x) * 0.01;
        view.pitch = Math.min(Math.PI / 2, Math.max(-Math.PI / 2, view.pitch + (now.y - was.y) * 0.01));
        redraw();
      } else if (pts.size === 2) {
        const [a, b] = [...pts.values()];
        const d = Math.hypot(a.x - b.x, a.y - b.y);
        if (pinch > 0 && d > 0) zoom(pinch / d);
        pinch = d;
      }
    };
    const up = (e: PointerEvent) => {
      pts.delete(e.pointerId);
      pinch = 0;
    };
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      zoom(Math.exp((e.deltaMode === 1 ? e.deltaY * 16 : e.deltaY) * 0.0015));
    };
    const dbl = () => {
      view = { ...HOME };
      redraw();
    };
    cv.addEventListener("pointerdown", down);
    cv.addEventListener("pointermove", move);
    cv.addEventListener("pointerup", up);
    cv.addEventListener("pointercancel", up);
    cv.addEventListener("wheel", wheel, { passive: false });
    cv.addEventListener("dblclick", dbl);
    return () => {
      if (frame) cancelAnimationFrame(frame);
      ro.disconnect();
      cv.removeEventListener("pointerdown", down);
      cv.removeEventListener("pointermove", move);
      cv.removeEventListener("pointerup", up);
      cv.removeEventListener("pointercancel", up);
      cv.removeEventListener("wheel", wheel);
      cv.removeEventListener("dblclick", dbl);
      gl.deleteBuffer(bp);
      gl.deleteBuffer(bn);
      gl.deleteProgram(prog);
    };
  }, [mesh]);
  if (failed) return <div class="stl-note">This browser cannot draw 3D here (no WebGL). Download the model to open it.</div>;
  return <canvas ref={canvas} class="stl-cv" data-triangles={String(mesh.triangles)} aria-label={`3D model, ${mesh.triangles} triangles`} role="img" />;
}

function program(gl: WebGLRenderingContext): WebGLProgram | null {
  const sh = (type: number, src: string) => {
    const s = gl.createShader(type)!;
    gl.shaderSource(s, src);
    gl.compileShader(s);
    return s;
  };
  const p = gl.createProgram()!;
  gl.attachShader(p, sh(gl.VERTEX_SHADER, VS));
  gl.attachShader(p, sh(gl.FRAGMENT_SHADER, FS));
  gl.linkProgram(p);
  return gl.getProgramParameter(p, gl.LINK_STATUS) ? p : null;
}

// Column-major 3x3 and 4x4 matrices, as WebGL takes them.
function rotZ(a: number): number[] {
  const c = Math.cos(a), s = Math.sin(a);
  return [c, s, 0, -s, c, 0, 0, 0, 1];
}
function rotX(a: number): number[] {
  const c = Math.cos(a), s = Math.sin(a);
  return [1, 0, 0, 0, c, s, 0, -s, c];
}
function mul3(a: number[], b: number[]): number[] {
  const o = new Array<number>(9);
  for (let i = 0; i < 3; i++) for (let j = 0; j < 3; j++) o[j * 3 + i] = a[i] * b[j * 3] + a[3 + i] * b[j * 3 + 1] + a[6 + i] * b[j * 3 + 2];
  return o;
}
/** rot · scale · translate(-centre), as a 4x4. */
function mat4(rot: number[], s: number, c: number[]): Float32Array {
  const m = new Float32Array(16);
  for (let j = 0; j < 3; j++) for (let i = 0; i < 3; i++) m[j * 4 + i] = rot[j * 3 + i] * s;
  for (let i = 0; i < 3; i++) m[12 + i] = -(m[i] * c[0] + m[4 + i] * c[1] + m[8 + i] * c[2]);
  m[15] = 1;
  return m;
}
function perspective(fovy: number, aspect: number, near: number, far: number): Float32Array {
  const f = 1 / Math.tan(fovy / 2);
  const m = new Float32Array(16);
  m[0] = f / aspect;
  m[5] = f;
  m[10] = (far + near) / (near - far);
  m[11] = -1;
  m[14] = (2 * far * near) / (near - far);
  return m;
}
function mul4(a: Float32Array, b: Float32Array): Float32Array {
  const o = new Float32Array(16);
  for (let i = 0; i < 4; i++) for (let j = 0; j < 4; j++) o[j * 4 + i] = a[i] * b[j * 4] + a[4 + i] * b[j * 4 + 1] + a[8 + i] * b[j * 4 + 2] + a[12 + i] * b[j * 4 + 3];
  return o;
}
