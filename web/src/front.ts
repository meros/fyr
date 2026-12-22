// The front a component is drawn on: the phone or the desktop. app.tsx picks one and provides it around that front's
// tree (FrontContext); a component reads it with useFront(). Each field is a difference between the fronts, with its
// reason (CLAUDE.md: desktop and phone stay in sync, and a difference states why).

import { createContext } from "preact";
import { useContext } from "preact/hooks";

export interface FrontLook {
  /** the phone front (design/mobile, V0.14 breakpoint): its own layout of the same content */
  phone: boolean;
  /** a touch screen: targets are 44 px and a press is a tap */
  touch: boolean;
  /** a pointer that hovers: a touch screen has no hover, so nothing there waits for one */
  hover: boolean;
  /** the phone has no keyboard, so it names no keys */
  keys: boolean;
  /** a tap on the phone opens the row, so "started by" is not a link there */
  link: boolean;
  /** the project icon before a row's title: the phone's title is 15 px, so its icon is 16 (V0.135) */
  icon: number;
  /** V0.thread-load-chip: the CPU bar in the use chip; the phone's row has no room for it beside the chips (360 px) */
  bar: boolean;
}

export const DESKTOP: FrontLook = { phone: false, touch: false, hover: true, keys: true, link: true, icon: 14, bar: true };
export const PHONE: FrontLook = { phone: true, touch: true, hover: false, keys: false, link: false, icon: 16, bar: false };

/** The front of the tree below it; DESKTOP when no provider is above. */
export const FrontContext = createContext<FrontLook>(DESKTOP);

/** The front this component is drawn on. */
export function useFront(): FrontLook {
  return useContext(FrontContext);
}
