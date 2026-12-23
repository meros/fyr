#!/usr/bin/env python3
"""Generates the Fyr design system files under ../system/."""
import json, os, datetime

ROOT = os.path.join(os.path.dirname(__file__), "..", "system")

def w(path, text):
    p = os.path.join(ROOT, path)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "w") as f:
        f.write(text)

# ---------------------------------------------------------------- tokens
C = [
 ("surface",        "#f9f6f1", "#161412", "The page: warm paper in light, warm charcoal in dark."),
 ("surface-raised", "#fffefc", "#211e1b", "Cards, the list pane, the thread header, the Decision card."),
 ("surface-sunken", "#f3eee7", "#100f0d", "Wells: the rail, the search field, code blocks."),
 ("surface-select", "#f8f1e7", "#2d2823", "The selected row: a warm tint, with a faint beam edge in light."),
 ("line",           "#ece7df", "#322e29", "Hairlines between panes and inside cards."),
 ("line-strong",    "#d6cdc0", "#4a443d", "Input borders and control outlines."),
 ("ink",            "#1e1b18", "#efeae4", "Primary text on every surface."),
 ("ink-muted",      "#645e57", "#aaa39a", "Metadata, row summaries, timestamps. 4.5:1 on every surface in both themes."),
 ("ink-faint",      "#6e6760", "#8e877e", "Quiet labels, icons and dividers. 4.5:1 on surface and surface-raised."),
 ("night",          "#292420", "#f1ebe3", "The primary button: espresso in light, cream in dark. Text on it uses on-night."),
 ("on-night",       "#fcfaf7", "#1f1b16", "Text and icons on night."),
 ("beam",           "#ee9512", "#f5a524", "THE accent: the lamp. Fills only things that need the user (asking, the attention count). Never decorative."),
 ("beam-mark",      "#c06a00", "#f5a524", "A beam mark on a raised surface."),
 ("beam-icon",      "#c47100", "#f5a524", "The asking icon. 3:1 on surface-raised in light."),
 ("beam-ink",       "#a05800", "#f5b54a", "Beam as text on a surface (asking reason, attention counts). 5:1 light, 9:1 dark."),
 ("on-beam",        "#1a1204", "#1a1204", "Text on a beam fill."),
 ("beam-wash",      "#fff5e6", "#2e251b", "The Decision card header and the tile of an asking row."),
 ("signal",         "#d93a2b", "#ff6b5b", "Failed state fill (small marks only)."),
 ("signal-ink",     "#b23a2a", "#ff8f7f", "Failed state text and icon on surface."),
 ("harbour",        "#3b6c9e", "#7eaee0", "Blocked state, links and the focus ring."),
 ("harbour-wash",   "#eaf0f6", "#1d2631", "The tile of a blocked row, a chosen option, link hover ground."),
 ("calm",           "#3b7a58", "#6cc39a", "Settled state and passing checks. Used with a check icon, never by hue alone."),
]
tokens = {
  "name": "Fyr", "version": 1,
  "color": {
    "themes": [{"id": "light", "name": "Light"}, {"id": "dark", "name": "Dark"}],
    "tokens": [{"name": n, "value": {"light": l, "dark": d}, "usage": u} for n, l, d, u in C],
  },
  "type": {
    "fonts": [],
    "families": {
      "sans": "\"Geist\", ui-sans-serif, system-ui, -apple-system, \"Segoe UI\", sans-serif",
      "mono": "\"Geist Mono\", ui-monospace, \"SF Mono\", Menlo, Consolas, monospace",
    },
    "ramp": [9, 10, 11, 12, 13, 14, 15, 16, 17, 20],
    "groups": [
      {"name": "Interface", "family": "sans", "prefix": "t", "styles": [
        {"name": "title", "fontSize": "20px", "lineHeight": "26px", "fontWeight": 600, "letterSpacing": "-0.01em", "sample": "Fix map lasso on mobile", "usage": "The view's one title: a thread, a pane, the day on Home."},
        {"name": "heading", "fontSize": "15px", "lineHeight": "22px", "fontWeight": 600, "sample": "Hosts and providers", "usage": "A pane, dialog or sheet heading under the title."},
        {"name": "subheading", "fontSize": "14px", "lineHeight": "20px", "fontWeight": 600, "sample": "Merge pull request #4182", "usage": "A card or step heading."},
        {"name": "prose", "fontSize": "14px", "lineHeight": "22px", "fontWeight": 400, "sample": "The agent merged the fix and CI is green.", "usage": "Conversation and Markdown: text read as paragraphs."},
        {"name": "body", "fontSize": "14px", "lineHeight": "20px", "fontWeight": 400, "sample": "Run the migration on host-a?", "usage": "Reading text inside a card, a field's value, the composer."},
        {"name": "strong", "fontSize": "13px", "lineHeight": "18px", "fontWeight": 600, "sample": "Checks failed", "usage": "A heading inside a card; an emphasised name in a row."},
        {"name": "label", "fontSize": "13px", "lineHeight": "18px", "fontWeight": 500, "sample": "Babysit PR #4182", "usage": "Row titles, buttons, tabs, menu items: one line, next to an icon."},
        {"name": "copy", "fontSize": "13px", "lineHeight": "18px", "fontWeight": 400, "sample": "Waiting for the build slot on host-a.", "usage": "Default interface text and short descriptions."},
        {"name": "meta-strong", "fontSize": "12px", "lineHeight": "16px", "fontWeight": 500, "sample": "2 questions", "usage": "Counts, chips and the strong part of a meta line."},
        {"name": "meta", "fontSize": "12px", "lineHeight": "16px", "fontWeight": 400, "sample": "waiting for build slot · 4 min", "usage": "Row summaries, reasons, timestamps: one line."},
        {"name": "note", "fontSize": "12px", "lineHeight": "18px", "fontWeight": 400, "sample": "Fyr keeps the worktree until it is pushed.", "usage": "Small text that wraps: hints, footnotes."},
        {"name": "caps", "fontSize": "11px", "lineHeight": "16px", "fontWeight": 600, "letterSpacing": "0.04em", "textTransform": "uppercase", "sample": "Needs you", "usage": "Section headers, uppercase with caps tracking."},
        {"name": "badge", "fontSize": "11px", "lineHeight": "16px", "fontWeight": 500, "sample": "main", "usage": "Badges, pills and keys."},
        {"name": "tiny", "fontSize": "11px", "lineHeight": "16px", "fontWeight": 400, "sample": "updated 2 min ago", "usage": "The smallest readable text: axis notes, fine print."},
        {"name": "micro", "fontSize": "10px", "lineHeight": "12px", "fontWeight": 500, "sample": "Inbox", "usage": "The rail and chart labels only."},
        {"name": "readout", "fontSize": "9px", "lineHeight": "11px", "fontWeight": 400, "sample": "42%", "usage": "Rail readouts in fixed cells only."},
      ]},
      {"name": "Code", "family": "mono", "prefix": "t", "styles": [
        {"name": "mono-l", "fontSize": "13px", "lineHeight": "20px", "fontWeight": 400, "sample": "web/src/app/app.tsx", "usage": "File views and path pickers."},
        {"name": "mono", "fontSize": "12px", "lineHeight": "18px", "fontWeight": 400, "sample": "gh pr merge 4182 --squash", "usage": "Commands, output, code blocks, paths."},
        {"name": "mono-s", "fontSize": "11px", "lineHeight": "16px", "fontWeight": 400, "sample": "host-a · 3f2a91c", "usage": "Hashes, host names and keys in a meta line."},
      ]},
      {"name": "Touch", "family": "sans", "prefix": "tm", "styles": [
        {"name": "title", "fontSize": "17px", "lineHeight": "22px", "fontWeight": 600, "letterSpacing": "-0.01em", "sample": "Fix map lasso on mobile", "usage": "The screen's title and sheet titles."},
        {"name": "lead", "fontSize": "17px", "lineHeight": "24px", "fontWeight": 500, "sample": "Merge the fix now?", "usage": "The question of a Decision card."},
        {"name": "heading", "fontSize": "16px", "lineHeight": "22px", "fontWeight": 600, "sample": "Hosts", "usage": "A section heading; large buttons."},
        {"name": "option", "fontSize": "16px", "lineHeight": "22px", "fontWeight": 500, "sample": "Merge now", "usage": "Menu items and options of a sheet."},
        {"name": "input", "fontSize": "16px", "lineHeight": "22px", "fontWeight": 400, "sample": "Ask the agent…", "usage": "Every field: under 16px iOS zooms the page on focus."},
        {"name": "prose", "fontSize": "16px", "lineHeight": "24px", "fontWeight": 400, "sample": "The agent merged the fix and CI is green.", "usage": "Conversation and Markdown."},
        {"name": "strong", "fontSize": "15px", "lineHeight": "20px", "fontWeight": 600, "sample": "New thread", "usage": "Primary and header text buttons."},
        {"name": "label", "fontSize": "15px", "lineHeight": "20px", "fontWeight": 500, "sample": "Babysit PR #4182", "usage": "Row titles, tabs, text buttons."},
        {"name": "copy", "fontSize": "15px", "lineHeight": "22px", "fontWeight": 400, "sample": "Nothing needs you.", "usage": "Empty states, own messages, card text."},
        {"name": "meta-strong", "fontSize": "13px", "lineHeight": "18px", "fontWeight": 500, "sample": "2 questions", "usage": "Section heads and chips."},
        {"name": "meta", "fontSize": "13px", "lineHeight": "18px", "fontWeight": 400, "sample": "waiting for build slot · 4 min", "usage": "Row lines and secondary text."},
        {"name": "badge", "fontSize": "12px", "lineHeight": "16px", "fontWeight": 500, "sample": "3", "usage": "Badges and counts."},
        {"name": "caption", "fontSize": "12px", "lineHeight": "16px", "fontWeight": 400, "sample": "updated 2 min ago", "usage": "Fine print."},
      ]},
    ],
  },
  "spacing": {"tokens": [
    {"name": "space-2", "value": "2px", "usage": "A title to its meta line; hairline offsets."},
    {"name": "space-4", "value": "4px", "usage": "Icon to label; inside a badge."},
    {"name": "space-6", "value": "6px", "usage": "Between chips; the vertical inset of a small control."},
    {"name": "space-8", "value": "8px", "usage": "Between related items in a row or group; a chip's inset."},
    {"name": "space-10", "value": "10px", "usage": "The vertical inset of a 13/18 control row."},
    {"name": "space-12", "value": "12px", "usage": "Between rows of a group; a button's inline padding; a compact card's inset."},
    {"name": "space-14", "value": "14px", "usage": "The vertical inset of a touch row."},
    {"name": "space-16", "value": "16px", "usage": "A card's inset, the phone's side margin, between groups inside a card."},
    {"name": "space-20", "value": "20px", "usage": "Between cards."},
    {"name": "space-24", "value": "24px", "usage": "Between sections."},
    {"name": "space-32", "value": "32px", "usage": "Between page regions."},
    {"name": "space-48", "value": "48px", "usage": "Around a page's empty state."},
  ]},
  "controls": {"tokens": [
    {"name": "control-20", "value": "20px", "usage": "Badges and PR pills."},
    {"name": "control-24", "value": "24px", "usage": "Chips and small icon buttons in a header row."},
    {"name": "control-28", "value": "28px", "usage": "Compact buttons, section headers, segmented controls."},
    {"name": "control-32", "value": "32px", "usage": "Buttons, fields, the search, tabs: the desktop default."},
    {"name": "control-36", "value": "36px", "usage": "Large desktop buttons and option rows."},
    {"name": "control-40", "value": "40px", "usage": "Desktop primary actions in a dialog."},
    {"name": "control-44", "value": "44px", "usage": "Every touch target: the floor on a phone."},
    {"name": "control-48", "value": "48px", "usage": "Touch fields and header bars."},
    {"name": "control-52", "value": "52px", "usage": "Touch list rows and large buttons."},
    {"name": "control-56", "value": "56px", "usage": "Touch option tiles and the tab bar."},
    {"name": "control-60", "value": "60px", "usage": "The phone's search header."},
  ]},
  "radius": {"tokens": [
    {"name": "radius-sm", "value": "5px", "usage": "Kbd keys and small marks. Badges and chips are pills."},
    {"name": "radius-md", "value": "10px", "usage": "Buttons, inputs, menu items."},
    {"name": "radius-lg", "value": "12px", "usage": "Rows, cards, option cards, the palette, toasts."},
    {"name": "radius-xl", "value": "16px", "usage": "The Decision card, the composer, dialogs."},
  ]},
  "shadow": {"tokens": [
    {"name": "shadow-overlay", "value": {"light": "0 0 0 1px rgba(70,45,15,0.08), 0 8px 16px -4px rgba(70,45,15,0.08), 0 28px 64px -12px rgba(70,45,15,0.32)", "dark": "inset 0 1px 0 rgba(255,255,255,0.07), 0 0 0 1px rgba(0,0,0,0.5), 0 28px 72px rgba(0,0,0,0.65)"}, "usage": "Dialogs, the palette, menus and toasts (the client's --lift-3)."},
    {"name": "lift-1", "value": {"light": "0 0 0 1px rgba(70,45,15,0.07), 0 1px 2px rgba(70,45,15,0.06), 0 3px 8px -3px rgba(70,45,15,0.10)", "dark": "inset 0 1px 0 rgba(255,255,255,0.05), 0 0 0 1px rgba(0,0,0,0.35), 0 1px 2px rgba(0,0,0,0.4)"}, "usage": "Cards, tiles and bubbles on the page: a ring, a contact shadow and an ambient one. The ring is the frame, so the card has no border."},
    {"name": "lift-2", "value": {"light": "0 0 0 1px rgba(70,45,15,0.05), 0 2px 4px rgba(70,45,15,0.05), 0 8px 18px -6px rgba(70,45,15,0.10), 0 22px 44px -14px rgba(70,45,15,0.14)", "dark": "inset 0 1px 0 rgba(255,255,255,0.06), 0 0 0 1px rgba(0,0,0,0.4), 0 2px 4px rgba(0,0,0,0.3), 0 12px 28px -6px rgba(0,0,0,0.5)"}, "usage": "The Decision card, the composer, a hovered card."},
    {"name": "edge-control", "value": {"light": "inset 0 1px 0 rgba(255,255,255,0.6), 0 1px 1px rgba(70,45,15,0.06)", "dark": "inset 0 1px 0 rgba(255,255,255,0.06), 0 1px 2px rgba(0,0,0,0.4)"}, "usage": "A secondary button: a top highlight and a contact shadow."},
    {"name": "edge-primary", "value": {"light": "inset 0 1px 0 rgba(252,250,247,0.18), 0 1px 2px rgba(70,45,15,0.3), 0 4px 10px -3px rgba(70,45,15,0.28)", "dark": "inset 0 1px 0 rgba(255,255,255,0.6), 0 1px 2px rgba(0,0,0,0.6)"}, "usage": "The primary button: a lit top and a deeper shadow."},
    {"name": "well", "value": {"light": "inset 0 1px 2px rgba(70,45,15,0.09)", "dark": "inset 0 1px 2px rgba(0,0,0,0.5)"}, "usage": "Fields that sit in: search, a disabled primary."},
  ]},
}
w("tokens.json", json.dumps(tokens, indent=2))

# tokens.css as compiled
def css_colors(theme):
    return "\n".join(f"  --{n}: {l if theme=='light' else d};" for n, l, d, _ in C)
def css_shadows(theme):
    return "\n".join(f"  --{s['name']}: {s['value'][theme]};" for s in tokens["shadow"]["tokens"])
lines = ["/* Fyr — generated from tokens.json */",
         ":root, [data-theme=\"light\"] {", css_colors("light"), css_shadows("light"), "}",
         "[data-theme=\"dark\"] {", css_colors("dark"), css_shadows("dark"), "}",
         ":root {"]
for fam in ("spacing", "controls", "radius"):
    for t in tokens[fam]["tokens"]:
        lines.append(f"  --{t['name']}: {t['value']};")
for k, v in tokens["type"]["families"].items():
    lines.append(f"  --font-{k}: {v};")
lines.append("}")
lines.insert(len(lines) - 1, "  " + "".join(f"--fs-{n}: {n}px; " for n in tokens["type"]["ramp"]).rstrip())
for g in tokens["type"]["groups"]:
    for s in g["styles"]:
        lines.insert(len(lines) - 1, f"  --{g['prefix']}-{s['name']}: {s['fontWeight']} {s['fontSize']}/{s['lineHeight']} var(--font-{g['family']});")
for g in tokens["type"]["groups"]:
    for s in g["styles"]:
        ls = f" letter-spacing: {s['letterSpacing']};" if "letterSpacing" in s else ""
        tt = f" text-transform: {s['textTransform']};" if "textTransform" in s else ""
        lines.append(f".{g['prefix']}-{s['name']} {{ font: var(--{g['prefix']}-{s['name']});{ls}{tt} }}")
w("tokens.css", "\n".join(lines) + "\n")

# ---------------------------------------------------------------- bundle.css
bundle_css = r"""@import url("https://fonts.googleapis.com/css2?family=Geist+Mono:wght@400;500&family=Geist:wght@400;500;600&display=swap");
body { margin: 0; background: var(--surface); color: var(--ink); font-family: var(--font-sans); font-size: 13px; line-height: 18px; -webkit-font-smoothing: antialiased; }
.fy-pad { padding: var(--space-16); display: flex; flex-direction: column; gap: var(--space-12); }
.fy-hstack { display: flex; align-items: center; gap: var(--space-8); flex-wrap: wrap; }
:focus-visible { outline: 2px solid var(--harbour); outline-offset: 2px; }
@media (prefers-reduced-motion: reduce) { * { transition: none !important; animation: none !important; } }

/* Button */
.fy-btn { font: 500 13px/18px var(--font-sans); display: inline-flex; align-items: center; gap: var(--space-8); height: var(--control-32); padding: 0 var(--space-12); border-radius: var(--radius-md); border: 1px solid var(--line-strong); background: linear-gradient(to bottom, var(--surface-raised), color-mix(in srgb, var(--surface) 60%, var(--surface-raised))); box-shadow: var(--edge-control); color: var(--ink); cursor: pointer; }
.fy-btn:hover { border-color: var(--ink-faint); }
.fy-btn-primary { background: linear-gradient(to bottom, color-mix(in srgb, var(--on-night) 12%, var(--night)), var(--night)); border-color: var(--night); box-shadow: var(--edge-primary); color: var(--on-night); }
.fy-btn-primary:hover { background: var(--night); filter: brightness(1.15); }
.fy-btn-ghost { border-color: transparent; background: transparent; box-shadow: none; color: var(--ink-muted); }
.fy-btn-ghost:hover { color: var(--ink); background: var(--surface-sunken); }
.fy-btn-danger { color: var(--signal-ink); }
.fy-btn[disabled] { background: var(--surface-sunken); border-color: transparent; box-shadow: var(--well); color: var(--ink-faint); cursor: not-allowed; }
.fy-btn .fy-kbd { margin-left: var(--space-4); }
.fy-btn-primary .fy-kbd { background: transparent; color: var(--on-night); border-color: color-mix(in srgb, var(--on-night) 30%, transparent); }

/* Kbd */
.fy-kbd { font: 500 11px/16px var(--font-mono); min-width: 16px; padding: 0 4px; text-align: center; border: 1px solid var(--line); box-shadow: 0 1px 0 var(--line); border-radius: var(--radius-sm); color: var(--ink-muted); background: var(--surface-raised); display: inline-block; }

/* Status */
.fy-status { display: inline-flex; align-items: center; gap: var(--space-4); font: 500 12px/16px var(--font-sans); color: var(--ink-muted); }
.fy-icon { width: 14px; height: 14px; flex: none; display: block; }
.fy-s-asking { color: var(--beam-ink); }
.fy-s-failed { color: var(--signal-ink); }
.fy-s-blocked { color: var(--harbour); }
.fy-s-done { color: var(--ink); }
.fy-s-settled { color: var(--calm); }
.fy-s-working, .fy-s-waiting, .fy-s-seen, .fy-s-snoozed { color: var(--ink-muted); }
.fy-s-asking .fy-icon { color: var(--beam-mark); }

/* PR badge */
.fy-pr { display: inline-flex; align-items: center; gap: 4px; height: 20px; padding: 0 8px; border-radius: 999px; border: 1px solid var(--line); font: 500 11px/16px var(--font-sans); font-variant-numeric: tabular-nums; color: var(--ink-muted); background: var(--surface-raised); white-space: nowrap; }
.fy-pr b { font-weight: 500; color: var(--ink); }
.fy-pr-failed { border-color: var(--signal-ink); color: var(--signal-ink); background: color-mix(in srgb, var(--signal-ink) 7%, var(--surface-raised)); }
.fy-pr-passing, .fy-pr-merged { color: var(--calm); background: color-mix(in srgb, var(--calm) 10%, var(--surface-raised)); border-color: color-mix(in srgb, var(--calm) 22%, transparent); }
.fy-pr-merged b, .fy-pr-closed b { color: var(--ink-muted); }

/* Host chip */
.fy-host { display: inline-flex; align-items: center; gap: 5px; font: 400 11px/16px var(--font-mono); color: var(--ink-muted); white-space: nowrap; }
.fy-host i { width: 6px; height: 6px; border-radius: 50%; background: var(--calm); display: block; }
.fy-host-off i { background: transparent; border: 1px solid var(--ink-faint); width: 4px; height: 4px; }
.fy-host-off { color: var(--ink-faint); }

/* Section header */
.fy-section { display: flex; align-items: center; gap: var(--space-8); height: var(--control-28); padding: 0 var(--space-16); background: transparent; color: var(--ink-muted); cursor: pointer; user-select: none; }
.fy-section .t-caps { color: var(--ink-muted); }
.fy-section .fy-count { font: 500 12px/16px var(--font-sans); font-variant-numeric: tabular-nums; color: var(--ink); background: var(--surface-sunken); border-radius: 8px; padding: 0 5px; }
.fy-section-attention .fy-count { color: var(--on-beam); background: var(--beam); }
.fy-section .fy-hint { margin-left: auto; font: 400 12px/16px var(--font-sans); color: var(--ink-faint); }
.fy-chev { width: 10px; height: 10px; color: var(--ink-faint); transition: transform .15s; }
.fy-section[aria-expanded="false"] .fy-chev { transform: rotate(-90deg); }

/* Thread row */
.fy-row { display: grid; grid-template-columns: 14px minmax(0,1fr) auto; column-gap: var(--space-12); row-gap: 2px; align-items: start; padding: var(--space-12) var(--space-16); background: var(--surface-raised); cursor: pointer; }
.fy-row:hover { background: var(--surface-sunken); }
.fy-row[aria-selected="true"] { background: var(--surface-select); box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--beam) 16%, transparent); }
.fy-row > .fy-icon { margin-top: 2px; grid-row: span 2; }
.fy-row-title { font: 500 13px/18px var(--font-sans); color: var(--ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fy-row-done .fy-row-title { font-weight: 600; }
.fy-row-side { display: flex; align-items: center; gap: var(--space-8); justify-self: end; }
.fy-row-time { font: 400 12px/16px var(--font-sans); color: var(--ink-muted); font-variant-numeric: tabular-nums; }
.fy-row-meta { grid-column: 2 / 4; font: 400 12px/16px var(--font-sans); color: var(--ink-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fy-row-meta .fy-reason { font-weight: 500; }
.fy-row-dim .fy-row-title { color: var(--ink-muted); font-weight: 500; }
.fy-reason.fy-s-asking { color: var(--beam-ink); }

/* Decision card */
.fy-decision { background: var(--surface-raised); border-radius: var(--radius-xl); box-shadow: var(--lift-2); overflow: hidden; max-width: 640px; }
.fy-decision-head { display: flex; align-items: center; gap: var(--space-8); padding: var(--space-12) var(--space-16); background: var(--beam-wash); border-bottom: 1px solid color-mix(in srgb, var(--beam) 26%, transparent); box-shadow: inset 0 1px 0 rgba(255,255,255,.4); font: 400 12px/16px var(--font-sans); color: var(--ink-muted); flex-wrap: wrap; }
.fy-decision-head strong { color: var(--beam-ink); font-weight: 600; }
.fy-decision-body { padding: var(--space-16); display: flex; flex-direction: column; gap: var(--space-24); }
.fy-q { display: flex; flex-direction: column; gap: var(--space-8); }
.fy-q-text { font: 500 15px/24px var(--font-sans); color: var(--ink); }
.fy-opt { display: grid; grid-template-columns: 20px minmax(0,1fr); gap: var(--space-12); align-items: start; padding: var(--space-8) var(--space-12); border: 1px solid var(--line-strong); border-radius: var(--radius-lg); box-shadow: 0 1px 0 var(--line); cursor: pointer; background: var(--surface-raised); text-align: left; font: inherit; color: inherit; }
.fy-opt:hover { box-shadow: var(--lift-1); }
.fy-opt[aria-checked="true"] { border-color: var(--harbour); background: var(--harbour-wash); box-shadow: 0 0 0 1px var(--harbour); }
.fy-opt .fy-kbd { margin-top: 1px; }
.fy-opt-label { font: 500 13px/18px var(--font-sans); color: var(--ink); }
.fy-opt-desc { font: 400 12px/16px var(--font-sans); color: var(--ink-muted); }
.fy-field { font: 400 13px/18px var(--font-sans); color: var(--ink); background: var(--surface); border: 1px solid var(--line-strong); border-radius: var(--radius-md); padding: 7px var(--space-12); width: 100%; box-sizing: border-box; }
.fy-decision-foot { display: flex; align-items: center; gap: var(--space-12); padding: var(--space-12) var(--space-16); border-top: 1px solid var(--line); flex-wrap: wrap; }
.fy-decision-foot .fy-default { font: 400 12px/16px var(--font-sans); color: var(--ink-muted); margin-right: auto; }

/* Toast */
.fy-toast { display: inline-flex; align-items: center; gap: var(--space-12); padding: var(--space-8) var(--space-8) var(--space-8) var(--space-16); background: var(--surface-raised); color: var(--ink); border: 1px solid var(--line-strong); border-radius: var(--radius-lg); box-shadow: var(--shadow-overlay); font: 500 13px/18px var(--font-sans); position: relative; overflow: hidden; }
.fy-toast span { color: var(--ink-muted); font-weight: 400; }
.fy-toast .fy-btn { height: 26px; }
.fy-toast-timer { position: absolute; left: 0; bottom: 0; height: 2px; background: var(--ink); opacity: .25; }

/* Palette */
.fy-palette { width: 100%; max-width: 560px; background: var(--surface-raised); border-radius: var(--radius-xl); box-shadow: var(--shadow-overlay); overflow: hidden; }
.fy-palette input { width: 100%; box-sizing: border-box; border: 0; border-bottom: 1px solid var(--line); padding: var(--space-12) var(--space-16); font: 400 15px/24px var(--font-sans); background: transparent; color: var(--ink); outline: none; }
.fy-palette-group { padding: var(--space-8) var(--space-16) 2px; font: 600 11px/16px var(--font-sans); letter-spacing: .04em; text-transform: uppercase; color: var(--ink-faint); }
.fy-palette-item { display: flex; align-items: center; gap: var(--space-12); padding: 7px var(--space-16); font: 500 13px/18px var(--font-sans); color: var(--ink); cursor: pointer; }
.fy-palette-item[aria-selected="true"] { background: var(--surface-select); }
.fy-palette-item .fy-sub { color: var(--ink-muted); font-weight: 400; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.fy-palette-item .fy-kbd, .fy-palette-item .fy-host { margin-left: auto; }
"""
w("components/bundle.css", bundle_css)

# ---------------------------------------------------------------- bundle.js
bundle_js = r"""/* @ds-bundle: {"format":4,"namespace":"Fyr","components":[{"name":"Button"},{"name":"Kbd"},{"name":"StatusBadge"},{"name":"PRBadge"},{"name":"HostChip"},{"name":"SectionHeader"},{"name":"ThreadRow"},{"name":"DecisionCard"},{"name":"Toast"},{"name":"Palette"}]} */
(function () {
  var React = window.React, h = React.createElement;
  function cx() { return Array.prototype.filter.call(arguments, Boolean).join(" "); }

  var LABELS = { asking: "Asking", failed: "Failed", blocked: "Blocked", done: "Done", working: "Working", waiting: "Waiting", seen: "Seen", snoozed: "Snoozed", settled: "Settled" };
  function svg(children) { return h("svg", { className: "fy-icon", viewBox: "0 0 16 16", "aria-hidden": "true" }, children); }
  var ICONS = {
    asking: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 6, fill: "currentColor" })]); },
    failed: function () { return svg([h("path", { key: 1, d: "M8 1.8 14.2 8 8 14.2 1.8 8Z", fill: "currentColor" })]); },
    blocked: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 5.25, fill: "none", stroke: "currentColor", strokeWidth: 1.6 }), h("circle", { key: 2, cx: 8, cy: 8, r: 2, fill: "currentColor" })]); },
    done: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 3.5, fill: "currentColor" })]); },
    working: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 5.25, fill: "none", stroke: "currentColor", strokeOpacity: 0.35, strokeWidth: 1.6 }), h("path", { key: 2, d: "M8 2.75a5.25 5.25 0 0 1 5.25 5.25", fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeLinecap: "round" })]); },
    waiting: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 5.25, fill: "none", stroke: "currentColor", strokeWidth: 1.6, strokeDasharray: "2.2 2.2" })]); },
    seen: function () { return svg([h("circle", { key: 1, cx: 8, cy: 8, r: 4.5, fill: "none", stroke: "currentColor", strokeWidth: 1.4 })]); },
    snoozed: function () { return svg([h("path", { key: 1, d: "M10.5 2.6a5.6 5.6 0 1 0 3 8.9A4.6 4.6 0 0 1 10.5 2.6Z", fill: "currentColor" })]); },
    settled: function () { return svg([h("path", { key: 1, d: "M3.2 8.4 6.5 11.6 12.8 4.6", fill: "none", stroke: "currentColor", strokeWidth: 1.8, strokeLinecap: "round", strokeLinejoin: "round" })]); }
  };
  function StatusIcon(state) { return (ICONS[state] || ICONS.seen)(); }

  function Kbd(p) { return h("kbd", { className: "fy-kbd" }, p.children); }

  function Button(p) {
    var v = p.variant || "default";
    return h("button", { type: "button", className: cx("fy-btn", v !== "default" && "fy-btn-" + v, p.className), disabled: p.disabled, title: p.disabled && p.reason ? p.reason : undefined, onClick: p.onClick },
      p.children, p.kbd ? h(Kbd, null, p.kbd) : null);
  }

  function StatusBadge(p) {
    var s = p.state || "seen";
    return h("span", { className: cx("fy-status", "fy-s-" + s) }, StatusIcon(s), h("span", null, p.label || LABELS[s]));
  }

  var PR_TEXT = { draft: "draft", open: "open", pending: "checks running", failed: "checks failed", passing: "passing", merged: "merged", closed: "closed" };
  function PRBadge(p) {
    var s = p.state || "open";
    return h("span", { className: cx("fy-pr", "fy-pr-" + s), title: "PR #" + p.number + " " + PR_TEXT[s] },
      h("svg", { className: "fy-icon", viewBox: "0 0 16 16", "aria-hidden": "true", style: { width: 12, height: 12 } },
        h("circle", { cx: 4.5, cy: 3.5, r: 1.6, fill: "none", stroke: "currentColor", strokeWidth: 1.3 }),
        h("circle", { cx: 4.5, cy: 12.5, r: 1.6, fill: "none", stroke: "currentColor", strokeWidth: 1.3 }),
        h("circle", { cx: 11.5, cy: 12.5, r: 1.6, fill: "none", stroke: "currentColor", strokeWidth: 1.3 }),
        h("path", { d: "M4.5 5.1v5.8M11.5 10.9V6.5a2 2 0 0 0-2-2H7.5", fill: "none", stroke: "currentColor", strokeWidth: 1.3 })),
      h("b", null, "#" + p.number), PR_TEXT[s]);
  }

  function HostChip(p) {
    return h("span", { className: cx("fy-host", p.offline && "fy-host-off"), title: p.offline ? p.name + " is offline" : p.name }, h("i"), p.name, p.offline ? " · offline" : null);
  }

  function SectionHeader(p) {
    var open = p.open !== false;
    return h("div", { className: cx("fy-section", "fy-section-" + (p.kind || "plain")), role: "button", tabIndex: 0, "aria-expanded": String(open), onClick: p.onToggle },
      h("svg", { className: "fy-chev", viewBox: "0 0 10 10", "aria-hidden": "true" }, h("path", { d: "M2 3.5 5 6.5 8 3.5", fill: "none", stroke: "currentColor", strokeWidth: 1.5, strokeLinecap: "round" })),
      h("span", { className: "t-caps" }, p.title),
      p.count != null ? h("span", { className: "fy-count" }, p.count) : null,
      p.hint ? h("span", { className: "fy-hint" }, p.hint) : null);
  }

  function ThreadRow(p) {
    var s = p.state || "seen";
    var dim = s === "working" || s === "waiting" || s === "seen" || s === "snoozed" || s === "settled";
    return h("div", { className: cx("fy-row", s === "done" && "fy-row-done", dim && "fy-row-dim"), role: "option", "aria-selected": p.selected ? "true" : "false", tabIndex: 0, onClick: p.onClick },
      h("span", { className: "fy-s-" + s, title: LABELS[s] }, StatusIcon(s)),
      h("div", { className: "fy-row-title" }, p.title),
      h("div", { className: "fy-row-side" },
        p.pr ? h(PRBadge, p.pr) : null,
        p.host ? h(HostChip, { name: p.host, offline: p.offline }) : null,
        p.time ? h("span", { className: "fy-row-time" }, p.time) : null),
      h("div", { className: "fy-row-meta" },
        p.reason ? h("span", { className: cx("fy-reason", "fy-s-" + s) }, p.reason) : null,
        p.reason && p.summary ? " · " : null,
        p.summary || null));
  }

  function DecisionCard(p) {
    var qs = p.questions || [];
    var st = React.useState({}), picked = st[0], setPicked = st[1];
    function toggle(qi, oi, multi) {
      var cur = picked[qi] || [];
      var next = multi ? (cur.indexOf(oi) >= 0 ? cur.filter(function (x) { return x !== oi; }) : cur.concat([oi])) : [oi];
      var o = Object.assign({}, picked); o[qi] = next; setPicked(o);
    }
    var answered = qs.every(function (_, i) { return (picked[i] || []).length > 0; });
    return h("section", { className: "fy-decision", "aria-label": "Decision" },
      h("header", { className: "fy-decision-head" },
        h(StatusBadge, { state: "asking", label: p.kind || "Question" }),
        h("span", null, "·"), h("span", null, p.from),
        p.unblocks ? h("span", null, "· unblocks ", h("strong", null, p.unblocks)) : null,
        p.price ? h("span", null, "· about " + p.price) : null),
      h("div", { className: "fy-decision-body" },
        qs.map(function (q, qi) {
          return h("div", { className: "fy-q", key: qi },
            h("div", { className: "fy-q-text" }, q.text),
            (q.options || []).map(function (o, oi) {
              var on = (picked[qi] || []).indexOf(oi) >= 0;
              return h("button", { key: oi, type: "button", className: "fy-opt", role: q.multi ? "checkbox" : "radio", "aria-checked": on ? "true" : "false", onClick: function () { toggle(qi, oi, q.multi); } },
                h(Kbd, null, String(oi + 1)),
                h("span", null, h("div", { className: "fy-opt-label" }, o.label), o.desc ? h("div", { className: "fy-opt-desc" }, o.desc) : null));
            }));
        }),
        p.freeText !== false ? h("input", { className: "fy-field", placeholder: "Or write your own answer", "aria-label": "Your own answer" }) : null),
      h("footer", { className: "fy-decision-foot" },
        h("span", { className: "fy-default" }, p.defaultText || "No default. Expires in 24 h."),
        h(Button, { variant: "ghost", kbd: "L" }, "Later"),
        h(Button, { variant: "primary", kbd: "⏎", disabled: !answered, reason: "Pick an answer to every question" }, "Answer")));
  }

  function Toast(p) {
    return h("div", { className: "fy-toast", role: "status" },
      h("div", null, p.title, p.detail ? h("span", null, " · " + p.detail) : null),
      p.action ? h(Button, { kbd: "Z" }, p.action) : null,
      h("div", { className: "fy-toast-timer", style: { width: (p.remaining == null ? 60 : p.remaining) + "%" } }));
  }

  function Palette(p) {
    var groups = p.groups || [];
    return h("div", { className: "fy-palette", role: "dialog", "aria-label": "Command palette" },
      h("input", { defaultValue: p.query || "", placeholder: "Go to a thread or run an action", "aria-label": "Search" }),
      h("div", { role: "listbox" }, groups.map(function (g, gi) {
        return h(React.Fragment, { key: gi },
          h("div", { className: "fy-palette-group" }, g.title),
          g.items.map(function (it, ii) {
            return h("div", { key: ii, className: "fy-palette-item", role: "option", "aria-selected": it.selected ? "true" : "false" },
              it.state ? h("span", { className: "fy-s-" + it.state }, StatusIcon(it.state)) : null,
              h("span", null, it.label), it.sub ? h("span", { className: "fy-sub" }, it.sub) : null,
              it.host ? h(HostChip, { name: it.host }) : it.kbd ? h(Kbd, null, it.kbd) : null);
          }));
      })));
  }

  window.Fyr = Object.assign(window.Fyr || {}, { Button: Button, Kbd: Kbd, StatusBadge: StatusBadge, PRBadge: PRBadge, HostChip: HostChip, SectionHeader: SectionHeader, ThreadRow: ThreadRow, DecisionCard: DecisionCard, Toast: Toast, Palette: Palette, LABELS: LABELS });
})();
"""
assert "</script" not in bundle_js and "<!--" not in bundle_js
w("components/bundle.js", bundle_js)

w("components/index.d.ts", """// Fyr components. Props are documentation; the bundle is plain JS on window.Fyr.
export type State = "asking" | "failed" | "blocked" | "done" | "working" | "waiting" | "seen" | "snoozed" | "settled";
export interface ButtonProps { variant?: "default" | "primary" | "ghost" | "danger"; kbd?: string; disabled?: boolean; reason?: string; onClick?: () => void; children: any }
export interface KbdProps { children: string }
export interface StatusBadgeProps { state: State; label?: string }
export interface PRBadgeProps { number: number; state: "draft" | "open" | "pending" | "failed" | "passing" | "merged" | "closed" }
export interface HostChipProps { name: string; offline?: boolean }
export interface SectionHeaderProps { title: string; count?: number; kind?: "attention" | "plain"; open?: boolean; hint?: string; onToggle?: () => void }
export interface ThreadRowProps { title: string; state: State; reason?: string; summary?: string; pr?: PRBadgeProps; host?: string; offline?: boolean; time?: string; selected?: boolean; onClick?: () => void }
export interface DecisionCardProps { kind?: string; from: string; unblocks?: string; price?: string; questions: { text: string; multi?: boolean; options: { label: string; desc?: string }[] }[]; freeText?: boolean; defaultText?: string }
export interface ToastProps { title: string; detail?: string; action?: string; remaining?: number }
export interface PaletteProps { query?: string; groups: { title: string; items: { label: string; sub?: string; state?: State; host?: string; kbd?: string; selected?: boolean }[] }[] }
""")

# ---------------------------------------------------------------- previews + READMEs
def preview(name, group, height, script, subtitle=None):
    sub = f' subtitle="{subtitle}"' if subtitle else ""
    return f"""<!-- @dsCard group="{group}" height={height}{sub} -->
<!doctype html>
<html>
<head><meta charset="utf-8"><title>{name} — preview</title></head>
<body>
<div id="root" class="fy-pad"></div>
<script>
  var F = window.Fyr, h = React.createElement;
  ReactDOM.createRoot(document.getElementById('root')).render({script});
</script>
</body>
</html>
"""

comps = {
 "Button": ("Actions", 72,
   "h('div', {className:'fy-hstack'}, h(F.Button,{variant:'primary',kbd:'\\u23ce'},'Answer'), h(F.Button,{kbd:'E'},'Settle'), h(F.Button,{variant:'ghost',kbd:'S'},'Snooze'), h(F.Button,{variant:'danger'},'Archive'), h(F.Button,{disabled:true,reason:'A run is in progress'},'Settle'))",
   "One action, one label, one shortcut. Use `primary` (night fill) once per view for the action that moves work forward; `default` for the rest; `ghost` in dense rows; `danger` only for destructive actions.",
   ["Show the shortcut with `kbd` on every action that has one; the label and key are the same on every surface.",
    "A disabled button always carries the `reason` the host gave (shown as its tooltip). Never disable silently.",
    "Never colour a button with `beam`: beam marks what needs the user, not what the user can do."]),
 "Kbd": ("Actions", 56,
   "h('div', {className:'fy-hstack'}, h(F.Kbd,null,'J'), h(F.Kbd,null,'K'), h(F.Kbd,null,'\\u2318K'), h(F.Kbd,null,'#'), h(F.Kbd,null,'1'))",
   "A key cap for shortcuts in buttons, menus, the palette and Decision options.",
   ["One key or chord per cap. Use the platform's symbols (⌘ on macOS, Ctrl elsewhere)."]),
 "StatusBadge": ("Status", 96,
   "h('div', {className:'fy-hstack', style:{gap:'16px'}}, ['asking','failed','blocked','done','working','waiting','seen','snoozed','settled'].map(function(s){return h(F.StatusBadge,{key:s,state:s});}))",
   "The one status vocabulary: an icon plus a word, for each of the nine states Attention computes.",
   ["Each state has exactly one icon and one label everywhere: row, thread header, notification, palette.",
    "Shape carries the state, colour only reinforces it: asking is a filled disc in `beam-mark`, failed a diamond in `signal-ink`, blocked a ring with a centre in `harbour`, done a small dot in `ink`.",
    "Working, waiting, seen and snoozed are deliberately grey (`ink-muted`): work in progress must not compete with what needs the user.",
    "Never invent a state in a module. Modules add Signals that map onto these nine."]),
 "PRBadge": ("Status", 72,
   "h('div', {className:'fy-hstack'}, h(F.PRBadge,{number:4182,state:'draft'}), h(F.PRBadge,{number:4182,state:'pending'}), h(F.PRBadge,{number:4182,state:'failed'}), h(F.PRBadge,{number:4182,state:'passing'}), h(F.PRBadge,{number:4182,state:'merged'}))",
   "The state of the pull request a thread serves, shown on every row that has one.",
   ["Show at most two PRs on a row; more collapse to `+n`.",
    "Failed checks get the `signal-ink` outline; everything else stays quiet."]),
 "HostChip": ("Status", 56,
   "h('div', {className:'fy-hstack', style:{gap:'16px'}}, h(F.HostChip,{name:'desk'}), h(F.HostChip,{name:'laptop'}), h(F.HostChip,{name:'build-01',offline:true}))",
   "Which machine a thread resides on, in mono. Offline hosts say so in words.",
   ["Hide the chip when the user has only one host."]),
 "SectionHeader": ("Inbox", 140,
   "h('div', null, h(F.SectionHeader,{title:'Your move',count:4,kind:'attention'}), h(F.SectionHeader,{title:'Moving without you',count:7,open:false,hint:'7 runs \\u00b7 2 waiting for a build slot'}), h(F.SectionHeader,{title:'Snoozed',count:3,open:false}))",
   "The fixed inbox sections: Your move, Finished unread, Finished seen, Moving without you, Waiting to run, Snoozed, Settled, in that order.",
   ["Only the Your move count uses a `beam` fill. Every other count is plain text.",
    "Moving without you is collapsed by default and says what is happening in its hint."]),
 "ThreadRow": ("Inbox", 300,
   "h('div', {role:'listbox', style:{border:'1px solid var(--line)', borderRadius:'10px', overflow:'hidden'}}, h(F.ThreadRow,{state:'asking',title:'Fix map lasso on mobile',reason:'2 questions',summary:'Which gesture should close the sheet?',pr:{number:4182,state:'open'},host:'desk',time:'2 min'}), h(F.ThreadRow,{state:'failed',title:'Speed up e2e suite',reason:'API error \\u00b7 retry',summary:'Run stopped after 14 min',host:'build-01',time:'9 min'}), h(F.ThreadRow,{state:'blocked',title:'Listing cards v2',reason:'CI failed',pr:{number:4177,state:'failed'},host:'desk',time:'21 min',selected:true}), h(F.ThreadRow,{state:'done',title:'Triage sprint issues',summary:'Filed 6 issues, closed 2 duplicates',time:'1 h'}), h(F.ThreadRow,{state:'working',title:'Babysit PR #4170',summary:'Rebasing on main',pr:{number:4170,state:'pending'},host:'laptop',time:'now'}))",
   "One thread in the inbox: state icon, title, the reason it is where it is, PR, host and time.",
   ["The reason is the first thing in the meta line and explains the row's position (\"2 questions\", \"checks failed on head\").",
    "Rows in Working, Seen, Snoozed and Settled are dimmed (title in `ink-muted`); rows that need the user keep full `ink`.",
    "Rows never move under the pointer or keyboard focus; the list reorders when the pointer leaves.",
    "Subagents never get rows; they live inside their parent's thread view."]),
 "DecisionCard": ("Decisions", 520,
   "h(F.DecisionCard,{from:'Fix map lasso on mobile',unblocks:'2 threads',price:'20 s',defaultText:'Default in 2 h: keep the current gesture',questions:[{text:'Which gesture should close the filter sheet?',options:[{label:'Swipe down',desc:'Matches the iOS sheet the app already uses.'},{label:'Tap outside',desc:'Simpler; conflicts with the lasso on small screens.'},{label:'Both',desc:'Most forgiving; two code paths to test.'}]},{text:'Which screens should get the new sheet?',multi:true,options:[{label:'Map'},{label:'List'},{label:'Saved searches'}]}]})",
   "Answers what an agent asks. Shows every question of one ask at once, with keys 1–4 per option and one Answer.",
   ["The header always says who asks, what the answer unblocks and about how long it takes (the Decision's price).",
    "Show the default and when it will be taken, or say that there is none.",
    "`beam-wash` marks the header; the body stays neutral so the options read clearly.",
    "Approvals use the same card: the body shows the exact command, working directory and host that the approval covers."]),
 "Toast": ("Feedback", 72,
   "h(F.Toast,{title:'Settled',detail:'Triage sprint issues',action:'Undo',remaining:62})",
   "Confirms a lifecycle action and offers Undo for 5 seconds.",
   ["Settle, snooze and archive show a toast instead of asking for confirmation.",
    "The `beam` bar shows the time left to undo; it is the only moving element."]),
 "Palette": ("Navigation", 300,
   "h(F.Palette,{query:'lasso',groups:[{title:'Threads',items:[{label:'Fix map lasso on mobile',sub:'2 questions',state:'asking',host:'desk',selected:true},{label:'Lasso polygon perf',sub:'settled yesterday',state:'settled',host:'laptop'}]},{title:'Actions',items:[{label:'Snooze until tomorrow 06:00',kbd:'S'},{label:'New thread with this as context',kbd:'N'}]}]})",
   "⌘K: go to any thread on any host, or run any Action on the selected thread.",
   ["The palette lists the same Actions, labels and keys as the row menu; nothing exists only here."]),
}
for name, (group, height, script, summary, rules) in comps.items():
    w(f"components/{name}/preview.html", preview(name, group, height, script))
    w(f"components/{name}/README.md", f"# {name}\n\n{summary}\n\n" + "\n".join(f"- {r}" for r in rules) + "\n")

# ---------------------------------------------------------------- README
readme = """Fyr is a calm control room for coding agents. Like a lighthouse, it watches everything and shines only when someone must act. The interface stays quiet, neutral and dense; one clear light, `beam`, marks what needs the user. Everything else is warm paper and espresso ink in light, warm charcoal and cream in dark: warm without a yellow cast.

## Voice

- Say what happened and what the user can do: "Checks failed on head", "2 questions", "Settled". No exclamation marks, no emoji, no "Oops".
- Name things by what the user recognises: thread, question, pull request, host. Never internal names (projection, Rule, eseq).
- Times are relative under a day ("9 min", "2 h"), absolute after ("Mon 06:00"), always Europe/Stockholm.
- Sentence case everywhere, except section headers (`caps`, uppercase).
- Swedish text keeps å, ä, ö. The name is always written Fyr.

## Colour

- `surface` is the page; `surface-raised` holds cards, the list pane and the thread header; `surface-sunken` is for wells (the rail, search, code). A row's tile takes the wash of its state (`beam-wash`, `harbour-wash`, a red wash).
- `ink` for text, `ink-muted` for metadata, `ink-faint` for icons and dividers only.
- `beam` is reserved. It fills the asking icon and the Needs you count, and `beam-wash` marks the Decision card header. Never use beam for buttons, links, brand decoration or charts. The one place it touches the logo is the halo below, and that halo is a signal, not decoration.
- State colours carry meaning only with their icon: `signal-ink` (failed), `harbour` (blocked, links, focus), `calm` (settled, passing). Working, waiting, seen and snoozed are `ink-muted` on purpose.
- `night` fills the one primary button per view; text on it is `on-night`.
- Every text pair is at least 4.5:1 in both themes; icons and borders at least 3:1. The focus ring is a 2px `harbour` outline with 2px offset.

### State colour

Colour is for the states that ask the owner to act or report an outcome; everything in progress stays neutral, so the inbox never becomes a rainbow. `web/test/state-colors.test.ts` keeps the row states, the tiers and the defined properties honest.

| Meaning | Hue | Shape | States |
|---|---|---|---|
| Needs you | `beam` (icon `beam-icon`, text `beam-ink`) | filled disc with ? | asking, the Needs you count, a Run card waiting for a press |
| Failed | `signal-ink` | filled diamond with ! | failed, CI failing, a refused or broken run |
| Blocked, information, links, focus, selection | `harbour` | rounded square with a bar | blocked, a link, the focus ring, the selected row's edge |
| Settled, passing, merged | `calm` | check | settled, CI passing, merged, a stage reached |
| Done | `ink` | dot | done: the strongest neutral, not a hue |
| In progress or at rest | `ink-muted` | quarter arc, dashed ring, open square, crescent, box | working, waiting, seen, snoozed, archived, pending, draft |

- **One hue, one meaning.** `beam` means needs you and nothing else: not a warning, not pending, not selection, not decoration. The only other use is `beam-mark` for the warm middle level of a meter (load, usage).
- **Never colour alone.** Every coloured state also has its shape or its word (WCAG 1.4.1). Red and green are never the only difference: the diamond and the check differ in shape.
- **Emphasis tiers.** Each hue has the same tiers, and a state uses the weakest one that is enough:

  | Tier | Token | For |
  |---|---|---|
  | text | `signal-ink`, `harbour`, `calm`, `beam-ink` | the default in dense lists: an icon, a word, a count |
  | wash | `<hue>-wash` | a row, banner or card that carries the state (about 10 %, alpha) |
  | tint | `<hue>-tint` | a selected or hovered thing in that state; a soft ring (about 20 %, alpha) |
  | border | `<hue>-border` | the edge of a washed box (the hue at 35–40 % into `line`) |
  | solid | the hue itself, text `on-*` | the one thing that must win: the Needs you count, a primary destructive press |

  Washes and tints are alpha, so they sit on any surface, and every tier is mixed from the theme's own hue, so dark mode and the skins follow. Write a tier, never a `color-mix` of a state hue.
- **Interaction is an overlay on the state**, not a new colour: hover `sunken` (or the tint on a stated thing), pressed `well`, focus the harbour ring.
- **Every custom property exists.** A `var(--x, #fallback)` whose `--x` is never set silently draws the fallback, often off the palette.

## Type

Text is set by **role**, never by size. A role is a whole `font` (weight, size, line height, family) named for what the text is: `font: var(--t-label)`. The roles come from `tokens.json`; `web/src/app/base.css` carries them and `web/test/type-scale.test.ts` fails on a raw size, a fourth weight or a role that is not defined.

- **Families.** Geist for the interface, numbers included; Geist Mono for commands, paths, branches, hashes, code and output. Mono sits a step below the sans beside it (12 next to 13), as Geist, Primer and Atlassian do.
- **The ramp.** 9 · 10 · 11 · 12 · 13 · 14 · 15 · 16 · 17 · 20 px (`--fs-N`), and nothing between: no half pixels. The desktop lives on 11–14 with 15 and 20 for headings; the phone on 12–17. 9 and 10 are for the rail and charts only. A lone `font-size` (one that keeps the weight it inherits) takes a step: `font-size: var(--fs-13)`. A character drawn as an icon (×, ‹, an emoji) may keep its own size, marked `/* glyph */`.
- **Three weights.** 400 for text, 500 for things you act on and read at a glance (labels, buttons, tabs, counts), 600 for headings and the one emphasised name. No 300, no 700.
- **Single line or wrapping.** A label is one line next to an icon: tight leading (13/18, 12/16). Text that wraps takes copy leading (`prose` 14/22, `note` 12/18). A role's line height is its box: change it only for a fixed-height control (`line-height: 44px`) or a title that is always two lines.
- **Hierarchy has three levers, used together and sparingly:** size (the role), weight, colour (`ink`, `ink-muted`; `ink-faint` only for marks). Step one lever at a time between neighbours: a row is `label` in `ink` over `meta` in `ink-muted`. Never make a level by size alone at 0.5 px, and never by colour alone.
- **Tracking.** `title` takes −0.01em (`--ls-title`); `caps` takes +0.04em (`--ls-caps`) and is always uppercase. Everything else is 0.
- **Numbers.** `font-variant-numeric: tabular-nums` for times, counts, sizes and anything that updates in place.
- **Touch.** The phone and every `.phone` / `.ui-touch` variant use the `tm-` roles, which are the same roles two steps larger. Every field on a touch screen is 16 px or more (`tm-input`): iOS zooms the page into a smaller one.

| Desktop role | Font | For |
|---|---|---|
| `title` | 600 20/26 | the view's one title |
| `heading` | 600 15/22 | a pane, dialog or sheet heading |
| `subheading` | 600 14/20 | a card or step heading |
| `prose` | 400 14/22 | conversation and Markdown |
| `body` | 400 14/20 | text in a card, a field's value, the composer |
| `strong` | 600 13/18 | a heading inside a card, an emphasised name |
| `label` | 500 13/18 | row titles, buttons, tabs, menu items |
| `copy` | 400 13/18 | default interface text |
| `meta-strong` | 500 12/16 | counts, chips, the strong part of a meta line |
| `meta` | 400 12/16 | summaries, reasons, times |
| `note` | 400 12/18 | small text that wraps |
| `caps` | 600 11/16 | section headers, uppercase |
| `badge` | 500 11/16 | badges, pills, keys |
| `tiny` | 400 11/16 | fine print |
| `micro`, `readout` | 500 10/12, 400 9/11 | the rail and charts only |
| `mono-l`, `mono`, `mono-s` | 400 13/20, 12/18, 11/16 mono | file views; commands and code; hashes and hosts |

| Touch role | Font | For |
|---|---|---|
| `tm-title` | 600 17/22 | the screen's title |
| `tm-lead` | 500 17/24 | a Decision's question |
| `tm-heading`, `tm-option` | 600 / 500 16/22 | section headings and large buttons; options of a sheet |
| `tm-input`, `tm-prose` | 400 16/22, 16/24 | every field; conversation |
| `tm-strong`, `tm-label`, `tm-copy` | 600 15/20, 500 15/20, 400 15/22 | buttons; row titles and tabs; text |
| `tm-meta-strong`, `tm-meta` | 500 / 400 13/18 | section heads and chips; row lines |
| `tm-badge`, `tm-caption` | 500 / 400 12/16 | counts; fine print |

## Space and shape

Space, like type, comes from one ramp, and each value has a job. `web/test/space-scale.test.ts` fails on a padding, margin or gap off the ramp and on a control height off the ladder.

- **The ramp.** 2 · 4 · 6 · 8 · 10 · 12 · 14 · 16 · 20 · 24 px (`space-N` is N px), then 32 and 48 for page regions. It is a 4px grid with 2px half-steps below 16, which a dense interface needs and Primer and Atlassian also keep. 1px is allowed only to make up for a border. An odd value is a mistake: it goes to the multiple of 4 one pixel away. A value over 24 is an alignment (an indent under an icon column, a box offset), not rhythm: derive it from the column it lines up with.
- **Grouping by proximity.** Space inside a group is smaller than space between groups, by at least half a step again (×1.5): about 4 inside a row (icon to label, title to meta), 8–12 between rows of a group, 16 between groups in a card, 20 between cards and 24 between sections. A heading has at least twice the space above it that it has below it.
- **Inset, stack, inline.** Inset is a box's padding: square (16 for cards, 12 for compact cards) or squish (vertical half to two thirds of the inline padding, for rows, buttons and chips). Stack is the vertical gap between blocks: use `gap` on the parent, not margins on the children. Inline is the gap between items on one line: 4 icon to text, 6 between chips, 8 between buttons.
- **Controls.** Heights come from a ladder: 20 (badges), 24 (chips), 28 (compact), 32 (the desktop default: buttons, fields, search, tabs), 36, 40; on touch 44 (the floor for anything pressed), 48, 52, 56, 60. A control's vertical padding is (height − line height) / 2, so the type role and the height decide it; its inline padding is 1.5 to 2 times that. A square control's width follows its height.
- **Touch.** A target is at least 44 px; it may be bigger than what it draws. The phone's side margin is 16.
- **Separation.** Space first, then one hairline (`line`) where space alone does not separate; a card only around something that is one thing (a Decision, a Run card), never around everything.
- **Radius follows space.** A box nested inside another with a gap g takes the outer radius minus g, never less than 0, so the corners stay concentric.
- `radius-sm` for keys, `radius-md` for controls, `radius-lg` for rows, cards, the palette and toasts, `radius-xl` for the Decision card, the composer and dialogs. Chips and badges are pills.
- Surfaces have an order: the rail lies under the list, the list over the page, cards over both. A card shows it with `lift-1` (a ring, a contact shadow, an ambient one) and no border; the Decision card and the composer with `lift-2`; dialogs, menus and toasts with `shadow-overlay`.
- Controls have an edge: a secondary button has `edge-control`, the primary `edge-primary`. What sits in (search, a disabled primary) has `well`. Rows in the list stay flat; only the selected one is tinted.
- Shadows are warm brown in light and black, with a faint light on the top edge, in dark. Never grey.

## Motion and calm

- Nothing moves under the pointer or the keyboard focus. The inbox reorders only when the pointer leaves the list, with a 150 ms move.
- Working shows one static icon per row; the only spinner is in the thread header of a running thread.
- Respect `prefers-reduced-motion`: no movement at all.
- Notifications only when something enters Needs you. Sound is off by default.
- **The lit lamp (V0.beam-halo).** While Your move is above zero, the logo in the rail and the phone's inbox header has a still halo: a radial glow of `beam-tint` fading through `beam-wash` to nothing, centred on the lamp. When nothing needs the user the lamp is dark: no halo. It is read from the corner of the eye, like a lit window (calm technology: the periphery informs without demanding the centre). It is never a count and it never moves: no pulse, no fade-in.
- **Lamp focus (V0.beam-halo (2)).** While the user's own focus is in a decision (a question, an approval or merge ask, a Run card), the rest of the conversation steps back: opacity .9 and saturate(.85), 180 ms, opacity and filter only, none under reduced motion. It follows the user's focus, never an arriving card. .9 is the floor: below it `ink-muted` drops under 4.5:1 in some skin; `web/test/lamp.test.ts` checks all six skins in both themes.

## Layout

- Desktop: the inbox (360–420px) on the left, the thread on the right, Decisions inline at the top of the thread.
- Phone (below 640px): one column; the inbox, then the thread; touch targets at least 44px; the Decision card works from a push notification.
- Every row explains its position in its reason text. Order is never a black box.

## Icons

- The nine state icons are part of the bundle (`StatusBadge`); they are geometric so they read at 14px: disc with ? (asking), diamond with ! (failed), rounded square with a bar (blocked), dot (done), quarter arc (working), dashed ring (waiting), open rounded square (seen), crescent (snoozed), check (settled); archived is a box.
- Chevrons, the × of a close button and the check of a chosen item are drawn, never typed: `Chevron`, `CloseIcon` and `CheckIcon` (`web/src/ui/Glyphs.tsx`), or the `--chev` mask in the summary of a `<details>`. A typed ▸ or × takes its size and height from whichever font has it (V0.ui-marks).
- The logo is an isometric lighthouse rendered with Blender: `design/logo/lighthouse.py` builds the scene, `design/logo/lighthouse-512.png` is the master, `web/assets/logo.png` (128 px) is what the desktop rail shows at 32 px and the phone's inbox header at 28 px, inside the lit-lamp halo (Motion and calm). Render again with `nix shell nixpkgs#blender --command blender -b -P design/logo/lighthouse.py -- OUT 128 256`. The app icons are cut from the same render by `design/logo/icons.sh` (V0.110). Where the name is set as text, use Geist 600.
"""
w("README.md", readme)

# ---------------------------------------------------------------- Cover
cover = """<!-- @dsCard height=300 -->
<!doctype html>
<html>
<head><meta charset="utf-8"><title>Cover</title>
<style>
  html, body { margin: 0; background: var(--surface); }
  .cv { position: relative; width: 960px; height: 300px; overflow: hidden; font-family: var(--font-sans); }
  .cv svg { position: absolute; left: 480px; top: 0; width: 480px; height: 300px; }
  .night { fill: var(--night); } .beam { fill: var(--beam); } .wash { fill: var(--beam-wash); }
  .harbour { fill: var(--harbour); } .sunk { fill: var(--surface-sunken); }
  .dot { fill: var(--ink-faint); } .dotl { fill: var(--beam); }
  .t { position: absolute; left: 40px; bottom: 40px; width: 420px; }
  .name { font: 600 120px/0.92 var(--font-sans); letter-spacing: -0.03em; color: var(--ink); margin: 0; }
  .tag { font: 400 14px/20px var(--font-sans); color: var(--ink-muted); margin: 16px 0 0; }
</style></head>
<body>
<div class="cv">
  <!-- blocks: night slab 288x300 (the tower), beam 96x96 (the lamp), beam-wash band 192x120, harbour 96x48, surface-sunken 192x72
       arrangement: one tall slab bleeding off top and bottom with the lamp set into its upper edge; satellites stepped to the right
       pattern: precise, mono, a 4px grid -> a dot grid at space-24 (24px) pitch; dots inside the beam-wash band light up in beam (the light falling on the water)
       steps and radii: blocks sized in multiples of space-24; corners radius-sm (3px) on satellites, square on the slab -->
  <svg viewBox="0 0 480 300" aria-hidden="true">
    <rect class="sunk" x="0" y="216" width="192" height="72" rx="3"/>
    <rect class="night" x="192" y="-12" width="168" height="324"/>
    <rect class="beam" x="228" y="36" width="96" height="96" rx="3"/>
    <rect class="wash" x="360" y="60" width="120" height="120" rx="3"/>
    <rect class="harbour" x="360" y="204" width="96" height="48" rx="3"/>
    <g>
      <circle class="dot" cx="24" cy="24" r="1.6"/><circle class="dot" cx="48" cy="24" r="1.6"/><circle class="dot" cx="72" cy="24" r="1.6"/><circle class="dot" cx="96" cy="24" r="1.6"/><circle class="dot" cx="120" cy="24" r="1.6"/><circle class="dot" cx="144" cy="24" r="1.6"/>
      <circle class="dot" cx="24" cy="48" r="1.6"/><circle class="dot" cx="48" cy="48" r="1.6"/><circle class="dot" cx="72" cy="48" r="1.6"/><circle class="dot" cx="96" cy="48" r="1.6"/><circle class="dot" cx="120" cy="48" r="1.6"/><circle class="dot" cx="144" cy="48" r="1.6"/>
      <circle class="dot" cx="24" cy="72" r="1.6"/><circle class="dot" cx="48" cy="72" r="1.6"/><circle class="dot" cx="72" cy="72" r="1.6"/><circle class="dot" cx="96" cy="72" r="1.6"/><circle class="dot" cx="120" cy="72" r="1.6"/><circle class="dot" cx="144" cy="72" r="1.6"/>
      <circle class="dotl" cx="384" cy="84" r="2"/><circle class="dotl" cx="408" cy="84" r="2"/><circle class="dotl" cx="432" cy="84" r="2"/><circle class="dotl" cx="456" cy="84" r="2"/>
      <circle class="dotl" cx="384" cy="108" r="2"/><circle class="dotl" cx="408" cy="108" r="2"/><circle class="dotl" cx="432" cy="108" r="2"/><circle class="dotl" cx="456" cy="108" r="2"/>
      <circle class="dotl" cx="384" cy="132" r="2"/><circle class="dotl" cx="408" cy="132" r="2"/><circle class="dotl" cx="432" cy="132" r="2"/><circle class="dotl" cx="456" cy="132" r="2"/>
      <circle class="dotl" cx="384" cy="156" r="2"/><circle class="dotl" cx="408" cy="156" r="2"/><circle class="dotl" cx="432" cy="156" r="2"/><circle class="dotl" cx="456" cy="156" r="2"/>
    </g>
  </svg>
  <div class="t"><h1 class="name">Fyr</h1><p class="tag">A calm control room for coding agents. It shines only when you must act.</p></div>
</div>
</body>
</html>
"""
w("components/Cover/preview.html", cover)

print("ok")
