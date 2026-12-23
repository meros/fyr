# V0.web-shared-containers: one overlay, one inbox head and one thread view for both fronts

No rule change.

**Why.** The desktop's dialogs (`Modal` in `dialogs.tsx`) and the phone's sheets (`MSheet` in `phone-sheets.tsx`) drew the same snooze, project, handover and goal pickers twice. The desktop rail and the phone's inbox header each computed the connection's words, the Changes count and the merge train. And `ThreadPane` and `MThread` each worked out the waiting decision, the docked Run card, the tabs and which PR the PR tab shows.

1. `ui/Overlay.tsx` is the overlay of both fronts: a dialog on the desktop, a bottom sheet on the phone, built on `AnchoredOverlay`. It opens only from the owner's own press. `Modal` and `MSheet`'s pickers are gone: `SnoozeOverlay` (`dialogs.tsx`), `ProjectOverlay` (`project-picker.tsx`), `HandoverOverlay` (`handover-ui.tsx`) and `GoalOverlay` (`goal-ui.tsx`) are each one component that the desktop's modal stack and the phone's sheets both draw. The folder picker is one `AnchoredOverlay` too.
2. `inbox-head.ts` `useInboxHead()` reads what the inbox's head says on both fronts: the connection, the lit lighthouse, Changes' count and the train. The rail and the phone's header draw it in their own layout.
3. `thread-view.ts` `useThreadView()` gives both thread screens the decision, the docked Run card, the tabs and the PR the PR tab shows, resolved in one effect. Where the tab lives stays with the front: the desktop's pane (and its URL), the phone's history entry.

Each difference left between the fronts says why next to its code: the phone's 52 px rows and no key hints (no keyboard), the folder sheet's Cancel (it stands 88 % high), the actions as a sheet (no pointer for a menu), the phone sheets' shorter accessible names. Nothing a person sees changes.
