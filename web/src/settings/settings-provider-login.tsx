// A provider's sign-in (V0.web-file-splits): the Login group, the API key row and the sign-in panels, for the provider page
// (settings-providers.tsx).

import { useEffect, useState } from "preact/hooks";
import { Group, Row, SaveField, useSet } from "./settings-rows.tsx";
import { keySetLine, loginActive, loginButton, loginLine, whereText, type LoginDTO, type ProviderDTO } from "../providers.ts";
import { type Run } from "./settings-load.ts";
import { clockTime } from "../format.ts";

/** A Claude account's login: the login panel while one runs or is needed, else who is logged in; then its token. */
export function LoginGroup({ p, run }: { p: ProviderDTO; run: Run }) {
  const env = useSet();
  const [err, setErr] = useState<string | null>(null);
  const lb = loginButton(p);
  const start = async () => setErr(await run("provider.login", { id: p.id }));
  const panel = p.login && (loginActive(p.login) || p.status === "needs-login");
  return (
    <Group title="Sign-in">
      {panel ? (
        <>
          {/* V0.settings-ia: the state shows while the login panel is open too. Not the host's sentence: that one says
              "Press Sign in", and here the sign-in is already open and there is no such button. */}
          {p.status === "needs-login" && <Row class="need" title="Not signed in" desc="Sign in below: open the sign-in page and paste the code it shows." />}
          <Row col>
            <LoginPanel p={p} l={p.login!} run={run} />
          </Row>
        </>
      ) : p.status === "needs-login" ? (
        <Row title="Not signed in" desc={p.need} error={err} end={lb && <button type="button" class="btn p" disabled={env.readOnly} onClick={() => void start()}>{lb}</button>} />
      ) : (
        <Row
          title="Signed in"
          desc={<span class="mono">{whereText(p)}</span>}
          error={err}
          end={lb && (
            <button type="button" class="btn" disabled={env.readOnly} onClick={() => void start()}>
              {lb}
            </button>
          )}
        />
      )}
      {p.auth !== "none" && p.kind !== "agy-account" && p.kind !== "pi-account" && <KeyRow p={p} run={run} />}
    </Group>
  );
}

/** The API key (an endpoint) or the login token (a Claude account): "Set" or "Not set" with Replace… / Set…, which
 *  shows the field in place. A missing key comes first, open and focused, with the page's primary Save key. */
export function KeyRow({ p, run }: { p: ProviderDTO; run: Run }) {
  const missing = p.kind === "endpoint" && !p.keySet;
  const [open, setOpen] = useState(missing);
  const [err, setErr] = useState<string | null>(null);
  const env = useSet();
  const what = p.kind === "endpoint" ? "API key" : "Login token";
  useEffect(() => setOpen(missing), [missing]);
  if (open)
    return (
      <Row col error={null} class={`keyrow${missing ? " bad" : ""}`}>
        <span class="sr-b">
          <span class="sr-t">{what}</span>
          <span class={`sr-d${err || missing ? " err" : ""}`} role={err ? "alert" : undefined}>
            {err ?? (missing ? "The key is missing. Paste it to use this provider." : p.kind === "endpoint" ? "Paste the new key." : <>Paste a token from <code>claude setup-token</code>.</>)}
          </span>
        </span>
        <span class="keyf">
          <SaveField
            value=""
            label={what}
            type="password"
            placeholder={p.kind === "endpoint" ? "Paste the key" : "Paste the token"}
            button={p.kind === "endpoint" ? "Save key" : "Save token"}
            primary={missing}
            alwaysButton
            clears
            autoFocus={missing}
            onError={setErr}
            onSave={async (v) => {
              const e = await run("provider.setKey", { id: p.id, key: v });
              if (!e) setOpen(false);
              return e;
            }}
          />
          {!missing && (
            <button type="button" class="btn" onClick={() => (setOpen(false), setErr(null))}>
              Cancel
            </button>
          )}
        </span>
        <span class="sr-d">Kept in a private file on this host. It is never shown again.</span>
      </Row>
    );
  return (
    <Row
      title={what}
      desc={p.keySet ? keySetLine(p) : p.kind === "endpoint" ? "Not set." : "Not set. Optional: with a token this account needs no browser sign-in."}
      end={
        <button type="button" class="btn" disabled={env.readOnly} onClick={() => setOpen(true)}>
          {p.keySet ? "Replace…" : "Set…"}
        </button>
      }
    />
  );
}


// V0.53: a login Fyr runs with the CLI: the sign-in link, the code field, Cancel. The code goes to the CLI only.
function LoginPanel({ p, l, run }: { p: ProviderDTO; l: LoginDTO; run: Run }) {
  return (
    <SignInPanel
      l={l}
      line={loginLine(l, p.cli)}
      field="Code from the sign-in page"
      placeholder="Paste the code"
      button="Send code"
      send={(code) => run("provider.loginCode", { id: p.id, code })}
      cancel={() => void run("provider.loginCancel", { id: p.id })}
      retry={() => void run("provider.login", { id: p.id })}
    />
  );
}

/** A sign-in the CLI runs on the host (V0.53, V0.provider-mcp): the link, the field for what the browser shows, Cancel
 *  and Try again. What is pasted goes to the CLI only. Shared by the account's login and an MCP server's sign-in. */
export function SignInPanel({ l, line, field, placeholder, button, send, cancel, retry }: { l: LoginDTO; line: string; field: string; placeholder: string; button: string; send(code: string): Promise<string | null>; cancel(): void; retry(): void }) {
  const [code, setCode] = useState("");
  const [err, setErr] = useState<string | null>(null);
  const env = useSet();
  const active = loginActive(l);
  const go = () => void send(code).then((e) => (setErr(e), !e && setCode("")));
  return (
    <div class={`login ${l.state}`} aria-live="polite">
      <div class="setd">{line}</div>
      {((active && l.message) || err) && (
        <div class="seterr" role="alert">
          {err ?? l.message}
        </div>
      )}
      {active && l.url && (
        <>
          <a class="btn p loginlink" href={l.url} target="_blank" rel="noopener noreferrer">
            Open the sign-in page
          </a>
          <label class="fld">
            <span>{field}</span>
            <div class="setkey">
              <input
                autocomplete="off"
                autocapitalize="off"
                spellcheck={false}
                value={code}
                placeholder={placeholder}
                disabled={l.state === "checking" || env.readOnly}
                onInput={(e) => setCode((e.target as HTMLInputElement).value)}
                onKeyDown={(e) => e.key === "Enter" && code.trim() && go()}
              />
              <button type="button" class="btn" disabled={!code.trim() || l.state === "checking" || env.readOnly} onClick={go}>
                {button}
              </button>
            </div>
          </label>
        </>
      )}
      <div class="setbar">
        {active ? (
          <>
            <span class="setd">The sign-in ends at {clockTime(l.expires)}</span>
            <button type="button" class="btn" disabled={env.readOnly} onClick={cancel}>
              Cancel
            </button>
          </>
        ) : (
          (l.state === "failed" || l.state === "timeout" || l.state === "cancelled") && (
            <button type="button" class="btn" disabled={env.readOnly} onClick={retry}>
              Try again
            </button>
          )
        )}
      </div>
    </div>
  );
}
