# 0051 Root by passkey: a signed-in client approves one root script, and a small root-owned helper checks it

Date: 2026-12-20 · Status: **accepted** (the owner chose it, to be built after 0042's passkey unlock); slice 1, the helper, is built (V0.root-helper) · Builds on 0042 (the passkey, the classes), 0030 (the principal on every hop), V0.149 (the Run card, pkexec) · Spec: 5.4 and 11.2 (`verified`), 5.13, with a change file per slice

## Context

A Run card with `root: true` runs through `pkexec`, whose password prompt shows on the host's own screen. From a phone, or on a host with no screen, the card cannot be used. The owner wants to approve it from the phone, without making Fyr's session cookie worth root.

Three things must not become true:

- a stolen session, or a phone picked up unlocked, gets root;
- an agent, which runs as the owner's user, can approve its own script;
- the owner's password passes through Fyr.

## Options weighed

| Option | Verdict | Why |
|---|---|---|
| A polkit rule that says yes to fyrd's user | rejected | every process of that user, agents included, gets root |
| fyrd checks the passkey, then runs the script as root | rejected | fyrd, its database and its binary belong to the owner's user, so a process of that user can skip the check |
| fyrd as a polkit agent that asks the phone | rejected | the agent answers through PAM, so the password would travel through Fyr |
| A long-lived key in the browser's storage | rejected | any script on the page can use it, with nobody present |
| **A passkey, checked by a root-owned helper** | **chosen** | the check and the list of keys are out of the user's reach; each use needs the person and the device |

## Decision

### 1. The helper

- `fyr-root` is a small program started by a systemd socket. It runs as root; its socket accepts only the configured owner's user, by the peer's credentials.
- Its binary, unit, keys and state are owned by root. It is installed by the NixOS module or the install script. **Fyr's updater never installs or replaces it**: a root service that runs a file the user can write would give that user root.
- It speaks a versioned protocol. A fyrd that finds none, or a version it does not know, keeps today's `pkexec` way.
- It does one thing: run a script it was given, once, after a valid proof. It has no network and reads no Fyr data.

### 2. One proof for one script

1. The owner presses Run as root. fyrd sends the helper the exact request: the script, the folder and the time limit.
2. The helper keeps the request and answers with a challenge: a SHA-256 over a fixed label, the helper's own random id, a nonce, the expiry (2 minutes) and the digest of the request.
3. The client shows the script and asks for the passkey, with `userVerification: "required"`.
4. fyrd passes the assertion on. The helper checks the type, the challenge, the origin, the RP ID, the user-present and user-verified flags, the signature and the counter, all against its own list of keys.
5. It drops the challenge, then runs **the request it kept in step 1**, not one sent again, with a fixed environment and the system's `PATH`. It writes the key, the digest and the exit code to the journal. When fyrd closes the connection (Stop), it ends the script.

**0042's 5-minute unlock never covers root.** In return, a root proof is enough for its one press: a locked read-only client needs no unlock first. This press is the only `write` a locked client may send, and only with a root challenge attached.

### 3. Adding a key

- A key is added at the machine with root's own proof: `pkexec` or `sudo` with the password, over SSH for a host with no screen, or in the NixOS configuration. No Fyr page or session can add one.
- A key is stored with the RP ID and the origins it is valid for. A phone that reaches Fyr by two names has two keys.
- It is a separate credential from the 0042 unlock, so removing one leaves the other.
- Removing a key takes less trust than adding one: the owner's user may do it, and signing the client out of Fyr does it on every host that can be reached.

### 4. What the owner sees

- The Run as root card works from a client that has a key. Elsewhere it says why not and how to add one.
- `pkexec` stays the way on the host's own screen. macOS stays as it is.

## Threats

| Threat | What stops it |
|---|---|
| A stolen cookie; a phone picked up unlocked | the passkey's user verification |
| An agent approves its own script | it cannot make an assertion, and the helper's keys are root's |
| A replayed assertion, or one for another script or host | the challenge is single use and covers the request and the helper's id |
| The script changes after the press | the helper runs the copy it made the challenge from |
| A changed fyrd or a bad Fyr release | neither can replace the helper or its keys |

**What it does not do, stated plainly.**

- **The helper cannot see what the phone showed.** fyrd serves the page and runs as the owner's user. Code running as that user could show one script and have the owner sign another. The proof shows that the owner approved something, with this key, now.
- **The signature covers the script's text, not the files it calls.** A script that runs a file the user can write runs whatever is there. The card should warn when it can tell.
- **It is no stronger than the host around it.** Where the owner's user is in the `docker` group, or is a trusted Nix user, code of that user can already become root.
- **User verification may be the device's PIN.** A passkey may also be synced by the platform's account, which then is part of what guards root. Adding a key says whether it is synced.

## Slices

| Slice | What |
|---|---|
| 1 | the helper, its protocol, `fyr root key add`, `list` and `remove`, the NixOS module and the install script; tests with the assertion vectors of 0042 slice 2 |
| 2 | the Run card on desktop and phone, the one exception for a locked client, removal at sign-out |

Each slice starts with red tests. Slice 1 is reviewed on its own for security before it merges.

## Amendment 1 (2026-12-22, V0.root-any-host): any host

- The front may hand a client's public key to a host as an offer. An offer approves nothing; section 3 stands: only root's own proof on that host adds the key.
- That proof may start from the client: its press shows the password prompt on the host's own screen, with the key's fingerprint in it. The password is typed there and never passes through Fyr.
- A removal is owed until every host has made it.
- A client that is set up on a host trusts the machine that serves its page to show the true script, for root on that host too.
