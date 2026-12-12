// V0.stl-preview: an STL file (binary or ASCII) read into the triangles the viewer draws. Pure.

/** A mesh ready to draw: three vertices per triangle, a face normal for each vertex, and its bounds. */
export interface Mesh {
  positions: Float32Array;
  normals: Float32Array;
  triangles: number;
  min: [number, number, number];
  max: [number, number, number];
}

/** The largest STL the viewer reads (a file over it is offered as a download). */
export const MAX_STL_BYTES = 64 * 1024 * 1024;

/**
 * Reads an STL. Binary when the size matches the count in its header (an ASCII file can start with "solid" too, and
 * a binary one's header often does); ASCII otherwise. null when it holds no triangle.
 */
export function parseStl(buf: ArrayBuffer): Mesh | null {
  const dv = new DataView(buf);
  if (buf.byteLength >= 84) {
    const n = dv.getUint32(80, true);
    if (84 + n * 50 === buf.byteLength) return binary(dv, n);
  }
  return ascii(new TextDecoder().decode(buf));
}

function binary(dv: DataView, n: number): Mesh | null {
  const pos = new Float32Array(n * 9);
  for (let t = 0; t < n; t++) {
    const o = 84 + t * 50 + 12; // past the stored normal: it is often zero, so the viewer computes its own
    for (let k = 0; k < 9; k++) pos[t * 9 + k] = dv.getFloat32(o + k * 4, true);
  }
  return finish(pos);
}

function ascii(text: string): Mesh | null {
  const nums: number[] = [];
  const re = /vertex\s+(\S+)\s+(\S+)\s+(\S+)/g;
  for (let m = re.exec(text); m; m = re.exec(text)) nums.push(Number(m[1]), Number(m[2]), Number(m[3]));
  const whole = nums.length - (nums.length % 9);
  return finish(new Float32Array(nums.slice(0, whole)));
}

function finish(pos: Float32Array): Mesh | null {
  const triangles = pos.length / 9;
  if (!triangles) return null;
  const nor = new Float32Array(pos.length);
  const min: [number, number, number] = [Infinity, Infinity, Infinity];
  const max: [number, number, number] = [-Infinity, -Infinity, -Infinity];
  for (let t = 0; t < triangles; t++) {
    const o = t * 9;
    const ux = pos[o + 3] - pos[o], uy = pos[o + 4] - pos[o + 1], uz = pos[o + 5] - pos[o + 2];
    const vx = pos[o + 6] - pos[o], vy = pos[o + 7] - pos[o + 1], vz = pos[o + 8] - pos[o + 2];
    let nx = uy * vz - uz * vy, ny = uz * vx - ux * vz, nz = ux * vy - uy * vx;
    const len = Math.hypot(nx, ny, nz) || 1;
    nx /= len;
    ny /= len;
    nz /= len;
    for (let v = 0; v < 3; v++) {
      nor[o + v * 3] = nx;
      nor[o + v * 3 + 1] = ny;
      nor[o + v * 3 + 2] = nz;
      for (let a = 0; a < 3; a++) {
        const x = pos[o + v * 3 + a];
        if (!Number.isFinite(x)) continue;
        if (x < min[a]) min[a] = x;
        if (x > max[a]) max[a] = x;
      }
    }
  }
  if (!Number.isFinite(min[0])) return null;
  return { positions: pos, normals: nor, triangles, min, max };
}

/** Whether a file is an STL, by its media type or its name. */
export function isStl(mediaType: string, name: string): boolean {
  return /^(model\/stl|model\/x\.stl-(binary|ascii)|application\/(sla|vnd\.ms-pki\.stl))$/i.test(mediaType) || /\.stl$/i.test(name);
}
