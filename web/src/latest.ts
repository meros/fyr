// V0.app-state-renders: a callback whose identity never changes but that always runs the latest function it was given,
// so a memoized child (an inbox row) is not re-rendered by a parent's new closure.

import { useCallback, useRef } from "preact/hooks";

export function useLatest<A extends unknown[], R>(f: (...a: A) => R): (...a: A) => R {
  const ref = useRef(f);
  ref.current = f;
  return useCallback((...a: A) => ref.current(...a), []);
}

/** A ref that always holds the latest value it was given; for a memoized child whose handlers read the parent's props
 *  when they run, not when the child last rendered. */
export function useLive<T>(v: T): { readonly current: T } {
  const ref = useRef(v);
  ref.current = v;
  return ref;
}
