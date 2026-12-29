#!/usr/bin/env python3
"""Friction signals from a Fyr host's event log, for the fyr-improve skill.

Reads <data>/fyr.db read-only and prints, for a time window, what made threads
noisy, stuck or unclear: Fyr notices by template, notices that only woke an
agent for a short turn, the owner nudging a thread, unasked-question nudges,
merge refusals and failed effects, holds and freezes, run failures, titles and
sprawl. The output holds private data (titles, texts, paths): keep it in the
scratchpad, never in the repository.

Usage: signals.py [--since 24h|2026-11-25T08:00] [--db PATH] [--json]
"""
import argparse
import collections
import datetime as dt
import json
import os
import re
import sqlite3
import sys

# The owner asking a thread what goes on: the clearest sign that the state on screen did not say it.
PROD = re.compile(
    r"(are you (still )?(waiting|stuck|working|done)|what('s| is) (going on|happening|the status)|"
    r"what('?s| is| are) .{0,30}\bin[- ]?flight\b|"
    r"\bstatus\b\??$|is (it|this) (stuck|running|done)|why (did|does|is)n?'?t? .{0,40}(stop|wait|hang|move)|"
    r"(show|give) me (some )?progress|any progress|how far|"
    r"väntar du|hänger (den|det|du)|vad händer|vad gör du|är du klar|kör (den|du)|status\?|"
    # A done-check: the row did not say the work was done ("done?", "doen?", "settle here?", "klar?").
    r"^(is it |are you )?(done|doen|klar|finished)\?+$|settle (here|this)\?)",
    re.I,
)
NOTICE = re.compile(r"^\[Fyr\] ?(.*)$", re.M)
# Strip the parts of a notice that change from one to the next, so notices group by template.
VARY = re.compile(r"(#\d+|\b[0-9a-f]{7,40}\b|\bt_[0-9a-f]+|\bc_[0-9a-f]+|\bd_[0-9a-f]+|\d+([.,]\d+)?( ?(%|s|min|GB|MB|h))?|\"[^\"]*\"|`[^`]*`)")
SHORT_WAKE_MS = 45_000


def since_arg(s):
    m = re.fullmatch(r"(\d+)([hd])", s)
    now = dt.datetime.now(dt.timezone.utc)
    if m:
        n = int(m.group(1))
        return now - (dt.timedelta(hours=n) if m.group(2) == "h" else dt.timedelta(days=n))
    t = dt.datetime.fromisoformat(s)
    if t.tzinfo is None:
        t = t.astimezone()
    return t.astimezone(dt.timezone.utc)


def template(line):
    t = VARY.sub("·", line.strip())
    return t[:110]


def family(dec):
    """What a decision was about, coarse enough to group: an approval by its command's program
    (a Norban helper by its subcommand), an effect by its action, an ask as ask."""
    if dec.get("kind") == "effect":
        return (dec.get("effect") or {}).get("action", "")
    if dec.get("kind") != "approval":
        return dec.get("kind", "")
    inp = dec.get("input") or {}
    cmd = inp.get("CommandLine") or inp.get("command") or ""
    if not cmd:
        return dec.get("tool", "")
    words = [w for w in re.split(r"\s+", re.sub(r"^(cd \S+ (&&|;) *)+", "", cmd.strip())) if w]
    if not words:
        return dec.get("tool", "")
    prog = os.path.basename(words[0])
    sub = words[1] if len(words) > 1 and re.fullmatch(r"[a-z][a-z-]*", words[1]) else ""
    return f"{prog} {sub}".strip()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--since", default="24h")
    ap.add_argument("--db", default=os.path.join(os.environ.get("FYR_DATA", os.path.expanduser("~/.local/share/fyr")), "fyr.db"))
    ap.add_argument("--json", action="store_true")
    a = ap.parse_args()
    since = since_arg(a.since)
    db = sqlite3.connect(f"file:{a.db}?mode=ro", uri=True)

    threads = {}
    for tid, data in db.execute("select id, data from threads"):
        d = json.loads(data)
        threads[tid] = d
    changes = {}
    for cid, data in db.execute("select id, data from changes"):
        changes[cid] = json.loads(data)

    # Events are stored with UTC RFC 3339 strings on some hosts and local offsets on others: compare parsed times.
    # at has no index, and a scan of a log of some GB takes minutes. Events are appended in time order, so
    # find the first seq a day before the window by halving, and read from there.
    day = (since - dt.timedelta(days=1)).strftime("%Y-%m-%d")
    lo, hi = db.execute("select coalesce(min(seq), 0), coalesce(max(seq), 0) + 1 from events").fetchone()
    while lo < hi:
        mid = (lo + hi) // 2
        r = db.execute("select at from events where seq >= ? order by seq limit 1", (mid,)).fetchone()
        if r and r[0] < day:
            lo = mid + 1
        else:
            hi = mid
    rows = db.execute("select seq, at, subject, type, data from events where seq >= ? and at >= ? order by seq", (lo, day))
    per = collections.defaultdict(lambda: collections.Counter())
    notices = collections.Counter()
    notice_example = {}
    wake_notice = collections.Counter()  # notice template -> short runs it started alone
    wake_batch = collections.Counter()  # several templates delivered together -> short runs
    prods, asks, merges, effects, holds, failures = [], [], [], [], [], []
    # V0.foreground-command-quiet: every red task line the owner saw, so a red line for something
    # that did not fail (a command's exit code, a stopped wait) stands out by its type and summary.
    red_tasks = []
    last_user = {}  # thread -> (template list, at) of the last user event
    run_start = {}
    active = set()
    opened = {}  # decision id -> (opened at, action)
    waits = collections.defaultdict(list)  # (action, who closed) -> minutes open
    runs = wasted = 0
    # Owner attention: what each press was for, and whether it carried a choice.
    dec_info = {}  # decision id -> (kind, family, assignee)
    owner_msgs = collections.Counter()  # thread -> the owner's own messages
    presses = collections.Counter()  # (kind, family, answer) -> count
    ask_times = collections.defaultdict(list)  # thread -> times of ask cards the owner answered
    last_seen = {}  # thread -> time of its last event that was not a stream message (what moved the row)
    running = set()  # threads with a run going
    mid_sends = {}  # thread -> time of the owner's last message sent while a run was going
    interrupts = []  # (at, thread, minutes since the owner's mid-run message, or None)
    for seq, at, subj, typ, data in rows:
        try:
            t = dt.datetime.fromisoformat(at.replace("Z", "+00:00"))
        except ValueError:
            continue
        if t < since:
            continue
        try:
            d = json.loads(data)
        except ValueError:
            d = {}
        if subj.startswith("t_"):
            active.add(subj)
        quiet_before = None
        if typ not in ("msg", "message.state", "command"):
            quiet_before = (t - last_seen[subj]).total_seconds() / 60 if subj in last_seen else None
            last_seen[subj] = t
        if typ == "command" and d.get("action") == "thread.interrupt" and str(d.get("actor", "")).startswith("device"):
            m = mid_sends.pop(subj, None)
            interrupts.append((at, subj, round((t - m).total_seconds() / 60, 1) if m else None))
        per[subj][typ] += 1
        if typ == "user":
            text = d.get("text", "") or ""
            lines = NOTICE.findall(text)
            if lines:
                tps = [template(l) for l in lines]
                for tp, l in zip(tps, lines):
                    notices[tp] += 1
                    notice_example.setdefault(tp, (subj, l[:200]))
                last_user[subj] = (tps, t)
            else:
                last_user[subj] = (None, t)
                # Only the owner's own short message: a brief from another thread (from) or a long
                # first message that quotes "status?" as evidence is not a prod.
                if not d.get("from"):
                    owner_msgs[subj] += 1
                    if subj in running:
                        mid_sends[subj] = t
                if not d.get("from") and len(text.strip()) <= 300 and PROD.search(text.strip()):
                    # How long the thread had been still before it: a long silence is a hidden wait.
                    prods.append((at, subj, text.strip()[:160], round(quiet_before) if quiet_before is not None else None))
        elif typ == "run.started":
            running.add(subj)
            run_start[subj] = (t, d.get("by", ""), last_user.get(subj))
        elif typ == "run.ended":
            running.discard(subj)
            st = run_start.pop(subj, None)
            runs += 1
            f = d.get("failure")
            if f:
                failures.append((at, subj, f.get("class", ""), (f.get("message") or "")[:120]))
            if st and st[2] and st[2][0] and (d.get("durationMs") or 10**9) < SHORT_WAKE_MS and (t - st[2][1]).total_seconds() < 120:
                wasted += 1
                # A turn starts on one waking notice; Next lines (CI passed, a deploy ok) only ride
                # along with it and never start a turn by themselves (V0.cond-ok-quiet). Blame a
                # template only when it came alone; a batch is counted as one, by its templates.
                tps = sorted(set(st[2][0]))
                if len(tps) == 1:
                    wake_notice[tps[0]] += 1
                else:
                    wake_batch[" + ".join(tps)] += 1
        elif typ == "decision.opened":
            dd = d.get("decision") or {}
            opened[dd.get("id")] = (t, (dd.get("effect") or {}).get("action") or dd.get("kind", ""))
            dec_info[dd.get("id")] = (dd.get("kind", ""), family(dd), dd.get("assignee", ""))
        elif typ == "decision.closed" and d.get("id") in opened:
            o, kind = opened.pop(d["id"])
            who = "auto" if d.get("auto") else ("not asked" if str(d.get("answer", "")).startswith("Not asked") else "owner")
            k, fam, assignee = dec_info.get(d["id"], ("", "", ""))
            if who == "owner" and assignee == "owner" and not d.get("gate") and not d.get("void") and k in ("approval", "ask", "effect"):
                ans = "allowed" if d.get("answer") == "allowed" else ("denied" if k == "approval" else "answered")
                presses[(k, fam, ans)] += 1
                if k == "ask":
                    ask_times[subj].append(t)
            waits[(kind, who)].append((t - o).total_seconds() / 60)
        elif typ == "task" and d.get("kind") == "ended" and d.get("status") == "failed":
            red_tasks.append((at, subj, d.get("type") or "?", (d.get("summary") or d.get("description") or "")[:120]))
        elif typ == "textAsk.nudged":
            asks.append((at, subj, (d.get("question") or "")[:140]))
        elif typ == "merge.refused":
            merges.append((at, subj, d.get("pr", ""), (d.get("reason") or "")[:140]))
        elif typ == "effect.result" and not d.get("ok", True):
            effects.append((at, subj, d.get("action", ""), (d.get("text") or "")[:140]))
        elif typ == "decision.closed" and str(d.get("answer", "")).startswith("Not asked"):
            merges.append((at, subj, (d.get("args") or {}).get("pr", ""), d.get("answer", "")[:140]))
        elif typ in ("agent.gateHold", "slot") and (d.get("why") or d.get("frozen")):
            holds.append((at, subj, d.get("why") or ("frozen " + str(d.get("frozen")))))

    # Sprawl: changes and repos per thread active in the window.
    sprawl = []
    for tid in active:
        th = threads.get(tid)
        if not th:
            continue
        # A thread holds its changes inline; only those with a PR count, since Fyr also observes plain branches.
        cs = [c if isinstance(c, dict) else changes.get(c, {}) for c in (th.get("changes") or [])]
        prs = [c for c in cs if c.get("pr")]
        repos = {c["pr"].get("repo", "") for c in prs} - {""}
        if len(prs) >= 3 or len(repos) >= 2:
            sprawl.append((tid, len(prs), len(repos), th.get("title", "")))
    sprawl.sort(key=lambda r: (-r[1], -r[2]))

    titles = []
    for tid in active:
        th = threads.get(tid)
        if not th:
            continue
        ti = th.get("title", "") or ""
        why = []
        if ti.endswith("…"):
            why.append("cut")
        if len(ti.split()) <= 1:
            why.append("one word")
        if len(ti) > 70:
            why.append("long")
        if why:
            titles.append((tid, ",".join(why), th.get("titleBy", ""), ti))

    # Throughput: PRs merged in the window and how long each took from its change's start.
    lead = []
    for th in threads.values():
        for c in th.get("changes") or []:
            if not isinstance(c, dict) or not (c.get("pr") or {}).get("mergedAt"):
                continue
            try:
                m = dt.datetime.fromisoformat(c["pr"]["mergedAt"].replace("Z", "+00:00"))
                s = dt.datetime.fromisoformat(c["createdAt"].replace("Z", "+00:00"))
            except (KeyError, ValueError):
                continue
            if m >= since:
                lead.append((m - s).total_seconds() / 3600)

    def med(xs):
        xs = sorted(xs)
        return round(xs[len(xs) // 2], 1) if xs else None

    asked = sum(n for (k, _, _), n in presses.items() if k == "approval")
    allowed = sum(n for (k, _, a), n in presses.items() if k == "approval" and a == "allowed")
    # A run of ask cards in one thread within an hour: one choice the agent could not frame at once.
    repeat_asks = []
    for tid, ts in ask_times.items():
        ts.sort()
        run = 1
        for i in range(1, len(ts)):
            run = run + 1 if (ts[i] - ts[i - 1]).total_seconds() < 3600 else 1
            if run == 3:
                repeat_asks.append(tid)
                break
    score = {
        "threads_active": len(active),
        "owner_prods": len(prods),
        "runs": runs,
        "short_wakes_by_notice": wasted,
        "unasked_question_nudges": len(asks),
        "merge_refusals_or_not_asked": len(merges),
        "holds_and_freezes": len(holds),
        "red_task_lines": len(red_tasks),
        "prs_merged": len(lead),
        "pr_lead_hours_median": med(lead),
        "owner_messages": sum(owner_msgs.values()),
        "owner_presses": sum(presses.values()),
        "approvals_owner_allowed": f"{allowed}/{asked}",
        "threads_with_3plus_asks_in_an_hour": len(repeat_asks),
        "owner_interrupts": len(interrupts),
        "prods_after_30min_silence": sum(1 for p in prods if (p[3] or 0) >= 30),
        "decision_wait_minutes_median": {f"{k[0]}/{k[1]}": (len(v), med(v)) for k, v in sorted(waits.items())},
    }
    out = {
        "since": since.isoformat(),
        "score": score,
        "threads_active": len(active),
        "notices_top": [(n, tp, notice_example[tp][0]) for tp, n in notices.most_common(25)],
        "notices_that_only_woke": [(n, tp) for tp, n in wake_notice.most_common(15)],
        "short_wakes_on_a_batch": [(n, tp) for tp, n in wake_batch.most_common(8)],
        "owner_prods": prods,
        "unasked_question_nudges": asks,
        "merge_refusals": merges,
        "failed_effects": effects,
        "red_task_lines": red_tasks,
        "red_task_lines_by_type": collections.Counter(r[2] for r in red_tasks).most_common(),
        "holds": collections.Counter(h[1] for h in holds).most_common(15),
        "hold_reasons": collections.Counter(re.sub(r"\d+", "·", h[2])[:90] for h in holds).most_common(10),
        "run_failures": collections.Counter((f[2], f[3][:60]) for f in failures).most_common(10),
        "sprawl": sprawl[:15],
        "titles": titles[:30],
        "owner_messages_by_thread": owner_msgs.most_common(15),
        "presses": [(k, fam, ans, n) for (k, fam, ans), n in presses.most_common(20)],
        "repeat_asks": repeat_asks,
        "interrupts": interrupts,
    }
    if a.json:
        json.dump(out, sys.stdout, indent=1, ensure_ascii=False, default=str)
        return

    def title(tid):
        return (threads.get(tid, {}).get("title", "") or "")[:60]

    p = print
    p(f"# Fyr friction since {out['since']} · {out['threads_active']} threads active\n")
    p("## Scorecard (compare with the last run's)")
    for k, v in score.items():
        p(f"- {k}: {v}")
    p("")
    p("## Notices by template (count · template · example thread)")
    for n, tp, tid in out["notices_top"]:
        p(f"- {n} · {tp} · {tid}")
    p("\n## Notices that alone woke the agent for a short turn (likely noise)")
    for n, tp in out["notices_that_only_woke"]:
        p(f"- {n} · {tp}")
    p("\n## Short turns on a batch of notices (which one woke it: the one that is not Next)")
    for n, tp in out["short_wakes_on_a_batch"]:
        p(f"- {n} · {tp[:240]}")
    p(f"\n## The owner asked what goes on ({len(prods)})")
    for at, tid, text, quiet in prods:
        p(f"- {at[:16]} {tid} [{title(tid)}]: {text} (still for {quiet} min before)")
    p(f"\n## The owner's interrupts ({len(interrupts)}): one soon after a mid-run message is a message the agent did not act on")
    for at, tid, since_msg in interrupts:
        p(f"- {at[:16]} {tid} [{title(tid)}]" + (f": {since_msg} min after their mid-run message" if since_msg is not None else ""))
    p(f"\n## Unasked-question nudges ({len(asks)}): judge each, real or false")
    for at, tid, q in asks:
        p(f"- {at[:16]} {tid} [{title(tid)}]: {q}")
    p(f"\n## Merge refusals and asks not shown ({len(merges)})")
    for at, tid, pr, why in merges:
        p(f"- {at[:16]} {tid} {pr}: {why}")
    p(f"\n## Failed effects ({len(effects)})")
    for at, tid, act, why in effects:
        p(f"- {at[:16]} {tid} {act}: {why}")
    p(f"\n## Red task lines ({len(red_tasks)}): judge each, a real failure or a false-failure")
    for ty, n in out["red_task_lines_by_type"]:
        p(f"- {n} · type {ty}")
    for at, tid, ty, what in red_tasks[:40]:
        p(f"  - {at[:16]} {tid} [{title(tid)}] {ty}: {what}")
    p("\n## Holds and freezes by thread")
    for tid, n in out["holds"]:
        p(f"- {n} · {tid} [{title(tid)}]")
    for r, n in out["hold_reasons"]:
        p(f"  - {n} · {r}")
    p("\n## Run failures (class · message)")
    for (c, m), n in out["run_failures"]:
        p(f"- {n} · {c} · {m}")
    p("\n## Sprawl (changes · repos · thread)")
    for tid, n, r, ti in out["sprawl"]:
        p(f"- {n} · {r} · {tid} [{ti[:60]}]")
    p("\n## Owner attention: presses by kind (kind · what · answer); a family always allowed is a press without a decision")
    for k, fam, ans, n in out["presses"]:
        p(f"- {n} · {k} · {fam} · {ans}")
    p("\n## Owner messages by thread (many short ones: read what the row showed before each)")
    for tid, n in out["owner_messages_by_thread"]:
        p(f"- {n} · {tid} [{title(tid)}]")
    p(f"\n## Threads with 3+ ask cards within an hour ({len(repeat_asks)}): one choice asked several times?")
    for tid in repeat_asks:
        p(f"- {tid} [{title(tid)}]")
    p("\n## Titles to judge (why · set by · title)")
    for tid, why, by, ti in out["titles"]:
        p(f"- {tid} · {why} · {by or '?'} · {ti}")


if __name__ == "__main__":
    main()
