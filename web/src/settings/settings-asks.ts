// V0.settings-ia: what the confirmation dialog says before the presses in Settings that cannot be taken back and reach
// beyond this host's own small things (settings-rows.tsx ConfirmButton says which press asks where). Pure: the words;
// confirm-ui.tsx shows them. Delete project and Remove provider are in confirm.ts.
import type { Ask } from "../ui/confirm.ts";

/** Hosts: Remove a paired host. It ends trust for good, on another machine too, so it is never an inline press. */
export function removeHostAsk(name: string): Ask {
  return {
    title: `Remove ${name}?`,
    text: `Its pairing ends forever: the link to ${name} closes, and what it signed counts for nothing. To follow it again you pair it anew with an invite.`,
    confirm: "Remove host",
    danger: true,
  };
}

