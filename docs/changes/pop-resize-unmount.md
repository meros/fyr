# V0.pop-resize-unmount: guard `Pop` placement when a `resize` event arrives after unmount

→ V0.toast-spot. *Fixes a flaky page error in `Pop` (`web/src/motion-ui.tsx`); amends no rule.*

**The flake.** During CI's `web-layout` run (`layout.e2e.mjs`) on a CSS-only PR, one check failed with:

```
page error: TypeError: Cannot read properties of null (reading 'offsetParent')
  at placeToast (web/src/toast-spot.ts:32)
  at Pop resize listener (web/src/motion-ui.tsx:327)
```

In Preact 11 (`preact/hooks`), unmounting a component clears `ref.current = null` synchronously during commit, while passive `useEffect` cleanups are deferred to the after-paint flush (`unmountCleanups`, scheduled via `requestAnimationFrame` / a 35 ms fallback timer). When a window `resize` event fires in that window after a toast unmounts (for example when the layout test resizes viewports after a toast dismisses), `Pop`'s `resize` listener was still attached and invoked `placeRef.current?.(ref.current!)` with `null`, throwing inside `placeToast`.

**How it was confirmed.** A unit test (`web/test/pop-resize.test.ts`) mounts `Pop` with `placeToast` using Preact's real hooks lifecycle, unmounts it while holding back the after-paint cleanup flush, and dispatches `resize`. Before the fix, it reproduces the exact `TypeError: Cannot read properties of null (reading 'offsetParent')` deterministically on every run.

1. Both `useLayoutEffect` and the `resize` listener in `Pop` (`web/src/motion-ui.tsx`) check `if (ref.current)` before invoking `placeRef.current?.(ref.current)`.
2. `web/test/pop-resize.test.ts` guards against regressions by verifying `resize` in the unmount-to-cleanup gap neither throws nor calls `place`, and that the deferred cleanup still removes the listener.
