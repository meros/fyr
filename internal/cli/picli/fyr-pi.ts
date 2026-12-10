// Fyr's extension for pi (V0.pi-adapter). Fyr loads it into every pi session
// it starts (`pi --mode rpc -e <this file>`). It is the part of Fyr's adapter
// that must run inside pi: pi asks no permission of its own and has no hooks a
// client can answer, so this extension asks Fyr over pi's RPC extension-UI
// channel (an `input` dialog titled "fyr", its JSON in the placeholder) and
// does what Fyr answers:
//
//   - tool:      before a tool call runs (Fyr's gates and the owner's approval);
//                Fyr allows it, blocks it with a reason, or adds a note.
//   - after:     after a tool call ended; Fyr's notes for the agent go with its result.
//   - stop:      before the run settles; Fyr may give a reason to go on.
//   - compacted: after pi compacted the conversation; Fyr's context goes in.
//
// Its config (Fyr's MCP server with its token, the appended system prompt)
// comes in a 0600 file named by FYR_PI_CONFIG, which it reads once and removes,
// so the token is never on a command line or in a child's environment.

import { readFileSync, unlinkSync } from "node:fs";

type Answer = { allow?: boolean; reason?: string; input?: Record<string, unknown>; note?: string };

export default function (pi: any) {
	let cfg: { mcpServers?: Record<string, any>; systemPrompt?: string; disallowed?: string[] } = {};
	const path = process.env.FYR_PI_CONFIG;
	if (path) {
		try {
			cfg = JSON.parse(readFileSync(path, "utf8"));
		} catch {}
		try {
			unlinkSync(path);
		} catch {}
		delete process.env.FYR_PI_CONFIG;
	}
	for (const [name, server] of Object.entries(cfg.mcpServers ?? {})) {
		pi.registerMcpServer(name, { exposure: "direct", ...server });
	}
	const disallowed = new Set(cfg.disallowed ?? []);
	const notes = new Map<string, string>();
	let blocked = false;

	async function ask(ctx: any, msg: Record<string, unknown>): Promise<Answer> {
		const v = await ctx.ui.input("fyr", JSON.stringify(msg));
		if (typeof v !== "string" || v === "") return {};
		try {
			return JSON.parse(v);
		} catch {
			return {};
		}
	}

	pi.on("before_agent_start", async (event: any) => {
		if (event.messageType === "user") blocked = false;
		if (cfg.systemPrompt && event.systemPromptOptions?.sections) {
			event.systemPromptOptions.sections.fyr = cfg.systemPrompt;
		}
	});

	pi.on("tool_call", async (event: any, ctx: any) => {
		if (disallowed.has(event.toolName)) {
			return { block: true, reason: "This tool is off in Fyr: use Fyr's watch tool for a timer." };
		}
		const a = await ask(ctx, {
			kind: "tool",
			id: event.toolCallId,
			tool: event.toolName,
			input: event.input,
			parent: event.parentToolCallId ?? "",
		});
		if (!a.allow) return { block: true, reason: a.reason || "Fyr refused this tool call." };
		if (a.input && typeof a.input === "object") Object.assign(event.input, a.input);
		if (a.note) notes.set(event.toolCallId, a.note);
	});

	pi.on("tool_result", async (event: any, ctx: any) => {
		const parts: string[] = [];
		const before = notes.get(event.toolCallId);
		notes.delete(event.toolCallId);
		if (before) parts.push(before);
		const a = await ask(ctx, { kind: "after", id: event.toolCallId, parent: event.parentToolCallId ?? "" });
		if (a.note) parts.push(a.note);
		if (parts.length === 0) return;
		return { content: [...(event.content ?? []), { type: "text", text: "\n\n" + parts.join("\n\n") }] };
	});

	let last = "";
	pi.on("message_end", async (event: any) => {
		const m = event.message;
		if (m?.role !== "assistant" || !Array.isArray(m.content)) return;
		const t = m.content.filter((b: any) => b?.type === "text").map((b: any) => b.text).join("");
		if (t) last = t;
	});

	pi.on("agent_before_settle", async (event: any, ctx: any) => {
		const a = await ask(ctx, { kind: "stop", again: blocked, lastText: last });
		if (!a.reason) {
			blocked = false;
			return;
		}
		blocked = true;
		return {
			entries: [...(event.entries ?? []), { type: "custom_message", customType: "fyr", content: a.reason, display: false }],
			continue: true,
		};
	});

	pi.on("session_compact", async (_event: any, ctx: any) => {
		const a = await ask(ctx, { kind: "compacted" });
		if (a.note) pi.sendMessage({ customType: "fyr", content: a.note, display: false }, { deliverAs: "steer" });
	});
}
