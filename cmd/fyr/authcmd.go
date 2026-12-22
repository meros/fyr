package main

// fyr auth … and fyr device … (SPEC V0.157, decision 0030 3.8): the local
// channel to the owner socket, which nothing gates. It is how the owner signs
// in, adds and approves a device, and revokes one, from any shell, whatever
// state the browsers are in. Sign-in is always required (V0.observe-gone).

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/meros/fyr/internal/session"
)

var errPrintedHelp = errors.New("help")

func unwrapOwnerErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

func ownerCall(data, method, path string, body any) (map[string]any, error) {
	sock := session.SocketPath(data, session.OwnerSocket)
	c := session.OwnerClient(sock, 10*time.Second)
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, "http://owner"+path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Fyr does not answer on %s (is it running, as this user?): %w", sock, unwrapOwnerErr(err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out map[string]any
	json.Unmarshal(b, &out)
	if resp.StatusCode != 200 {
		// V0.180 (#261): the error field says why; the status line adds nothing.
		if e, _ := out["error"].(string); e != "" {
			return out, errors.New(e)
		}
		return out, fmt.Errorf("Fyr refused: %s %s", resp.Status, strings.TrimSpace(string(b)))
	}
	return out, nil
}

var subcommandUsage = map[string]string{
	"auth":       "status | owner [LOGIN]",
	"device":     "add [-name N] | approve CODE | revoke ID | allow ID | readonly ID on|off | unlock-setup ID | unlock-remove ID | list",
	"host":       "list | busy | remove ID | drive ID on|off",
	"pair":       "[CODE [-addr host:port]]",
	"rotate-key": "[-data DIR]",
}

// authCommand runs `fyr auth …` or `fyr device …`; args come after the word.
func authCommand(word string, args []string) error {
	fl := flag.NewFlagSet("fyr "+word, flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	home, _ := os.UserHomeDir()
	data := fl.String("data", filepath.Join(home, ".local", "share", "fyr"), "data directory")
	name := fl.String("name", "", "device add: what to call the device")
	addr := fl.String("addr", "", "pair: host:port of the install that made the invite")
	// flags may come before or after the verb
	var rest []string
	for len(args) > 0 {
		if strings.HasPrefix(args[0], "-") {
			if err := fl.Parse(args); err != nil {
				if errors.Is(err, flag.ErrHelp) {
					fmt.Printf("usage: fyr %s %s\n", word, subcommandUsage[word])
					return errPrintedHelp
				}
				return err
			}
			args = fl.Args()
			continue
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
	if word == "pair" {
		return pairCommand(*data, *addr, rest)
	}
	if word == "rotate-key" {
		out, err := ownerCall(*data, "POST", session.OwnerPathHostRotate, nil)
		if err != nil {
			return err
		}
		fmt.Printf("The install key moves from %v to %v. Fyr restarts on the new key now; installs that were offline follow it by the rotation statement the old key signed.\nA key that may be stolen is removed (fyr host remove ID on another install) and paired again, not rotated.\n", out["from"], out["to"])
		return nil
	}
	if len(rest) == 0 && word != "rotate-key" {
		return fmt.Errorf("usage: fyr %s %s", word, subcommandUsage[word])
	}
	verb, more := rest[0], rest[1:]
	switch word + " " + verb {
	case "auth status":
		out, err := ownerCall(*data, "GET", session.OwnerPathAuthStatus, nil)
		if err != nil {
			return err
		}
		printStatus(out)
	case "auth owner":
		if len(more) > 1 {
			return fmt.Errorf("usage: fyr auth owner [LOGIN]")
		}
		if len(more) == 0 {
			out, err := ownerCall(*data, "GET", session.OwnerPathAuthOwner, nil)
			if err != nil {
				return err
			}
			if owner, _ := out["ownerLogin"].(string); owner != "" {
				fmt.Printf("%s (%v)\n", owner, out["source"])
			} else {
				fmt.Println("No Tailscale owner login is set (loopback and LAN work without one; set one with: fyr auth owner <login>, or ownerLogin in config.json).")
			}
			return nil
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathAuthOwner, map[string]string{"login": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("Tailscale owner login set to %v (stored in the roster; paired installs learn it by sync).\n", out["rosterOwner"])
		if cfg, _ := out["configOwner"].(string); cfg != "" && cfg != out["rosterOwner"] {
			fmt.Printf("Note: config ownerLogin (%s) overrides the roster until you change or remove it.\n", cfg)
		}
	case "auth observe":
		// V0.observe-gone: there is no mode to go back to; the owner socket is the way in.
		return errors.New("observe mode was removed: Fyr always asks for sign-in. To sign in on this machine run `fyr open`; to add another device run `fyr device add`")
	case "auth enforce":
		fmt.Println("Fyr always asks for sign-in; there is nothing to switch on.")
	case "device add":
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceAdd, map[string]string{"name": *name})
		if err != nil {
			return err
		}
		// V0.device-add-origin: a link on this computer's loopback name opens on no phone;
		// say so instead of printing it.
		if r, ok := out["reachable"].(bool); ok && !r {
			note, _ := out["note"].(string)
			return errors.New(note)
		}
		if q, _ := out["qr"].(string); q != "" {
			fmt.Print(q)
		}
		fmt.Printf("%v\nThe link works once, for 10 minutes. Open it on the device (scan the code or type the link).\n", out["url"])
	case "device approve":
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr device approve CODE")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceApprove, map[string]string{"code": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("Approved %v.\n", out["device"])
	case "device revoke":
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr device revoke ID")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceRevoke, map[string]string{"id": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("Revoked %v.\n", out["revoked"])
	case "device allow":
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr device allow ID")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceAllow, map[string]string{"id": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("%v may sign in again.\n", out["device"])
	case "device readonly": // V0.readonly-client (decision 0042 1)
		if len(more) != 2 || (more[1] != "on" && more[1] != "off") {
			return fmt.Errorf("usage: fyr device readonly ID on|off")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceReadOnly, map[string]any{"id": more[0], "on": more[1] == "on"})
		if err != nil {
			return err
		}
		if more[1] == "on" {
			fmt.Printf("%v is read-only on every host: it reads and changes its own view.\n", out["device"])
			if out["unlockSetupUntil"] != nil {
				fmt.Printf("It may set up its passkey unlock until %s: open Fyr on it and press the lock mark.\n", formatTimestamp(out["unlockSetupUntil"]))
			}
		} else {
			fmt.Printf("%v is a full device again.\n", out["device"])
		}
	case "device unlock-setup": // V0.passkey-unlock (decision 0042 4)
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr device unlock-setup ID")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceUnlockSetup, map[string]string{"id": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("%v may set up its passkey unlock for 10 minutes: open Fyr on it and press the lock mark.\n", out["device"])
	case "device unlock-remove":
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr device unlock-remove ID")
		}
		out, err := ownerCall(*data, "POST", session.OwnerPathDeviceUnlockRemove, map[string]string{"id": more[0]})
		if err != nil {
			return err
		}
		fmt.Printf("%v can no longer unlock: its passkeys are removed.\n", out["device"])
	case "host list":
		out, err := ownerCall(*data, "GET", session.OwnerPathHostList, nil)
		if err != nil {
			return err
		}
		ms, _ := out["members"].([]any)
		for _, x := range ms {
			m, _ := x.(map[string]any)
			note := ""
			if self, _ := m["self"].(bool); self {
				note = "  (this install)"
			} else if v, _ := m["via"].(string); v == "vouched" {
				note = fmt.Sprintf("  vouched for by %v", m["by"])
			}
			if d, _ := m["drive"].(bool); !d {
				note += "  may not drive this host"
			}
			if l, _ := m["link"].(map[string]any); l != nil {
				note += "  " + linkWords(l)
			}
			fmt.Printf("%-21v %-24v%s\n", m["id"], m["name"], note)
		}
		cs, _ := out["candidates"].([]any)
		for _, x := range cs {
			c, _ := x.(map[string]any)
			if c["kind"] == "lan" {
				fmt.Printf("not paired: %-21v at %v: heard on the LAN; pair it with an invite (fyr pair)\n", c["id"], c["addr"])
				continue
			}
			fmt.Printf("not paired: %-40v %v\n", c["name"], map[string]string{"tagged": "tagged: pair it with an invite (fyr pair)", "other-user": "another tailnet user's", "shared": "shared in from another tailnet", "expired": "its key has expired", "waiting": "the same user's: pairs by itself once its Serve and peer port are up"}[fmt.Sprint(c["kind"])])
		}
		if c, _ := out["configChanged"].(string); c != "" { // V0.180
			fmt.Println(formatConfigChanged(c, runtime.GOOS))
		}
	case "host busy": // V0.owner-host-busy: exits 1 when this host runs anything
		out, err := ownerCall(*data, "GET", session.OwnerPathHostBusy, nil)
		if err != nil {
			return err
		}
		runs, _ := out["runs"].(float64)
		tasks, _ := out["tasks"].(float64)
		dep, _ := out["deploy"].(bool)
		fmt.Printf("runs %d, tasks %d, deploy %v\n", int(runs), int(tasks), dep)
		if runs > 0 || tasks > 0 || dep {
			os.Exit(1)
		}
	case "host remove":
		if len(more) != 1 {
			return fmt.Errorf("usage: fyr host remove ID")
		}
		if _, err := ownerCall(*data, "POST", session.OwnerPathHostRemove, map[string]string{"id": more[0]}); err != nil {
			return err
		}
		fmt.Printf("%s is removed from the roster, for ever: its link closed, what it signed counts for nothing. The next sync tells the other installs.\n", more[0])
	case "host drive":
		if len(more) != 2 || (more[1] != "on" && more[1] != "off") {
			return fmt.Errorf("usage: fyr host drive ID on|off")
		}
		if _, err := ownerCall(*data, "POST", session.OwnerPathHostDrive, map[string]any{"id": more[0], "on": more[1] == "on"}); err != nil {
			return err
		}
		fmt.Printf("%s %s drive this host.\n", more[0], map[string]string{"on": "may", "off": "may not"}[more[1]])
	case "device list":
		out, err := ownerCall(*data, "GET", session.OwnerPathDeviceList, nil)
		if err != nil {
			return err
		}
		printDevices(os.Stdout, out)
	default:
		return fmt.Errorf("fyr %s: unknown %q", word, verb)
	}
	return nil
}

func formatConfigChanged(note, goos string) string {
	if goos == "linux" {
		return fmt.Sprintf("%s (systemctl reload fyr keeps the agents).", note)
	}
	return note + "."
}

func formatTimestamp(v any) string {
	s, _ := v.(string)
	if s == "" {
		return "never"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			if t.IsZero() {
				return "never"
			}
			return t.Local().Format("2006-01-02 15:04")
		}
	}
	return s
}

func printDevices(w io.Writer, out map[string]any) {
	devs, _ := out["devices"].([]any)
	if len(devs) == 0 {
		fmt.Fprintln(w, "No signed-in devices.")
	}
	for _, d := range devs {
		m, _ := d.(map[string]any)
		state := ""
		if p, _ := m["pending"].(bool); p {
			state = fmt.Sprintf("  WAITING, code %v", m["code"])
		}
		if n, _ := m["count"].(float64); n > 1 {
			state += fmt.Sprintf("  %d sessions", int(n))
		}
		if ro, _ := m["readOnly"].(bool); ro {
			state += "  read-only"
		}
		if hs, _ := m["hosts"].([]any); len(hs) > 0 {
			var names []string
			for _, h := range hs {
				names = append(names, fmt.Sprint(h))
			}
			state += "  on " + strings.Join(names, ", ")
		}
		used := "last used " + formatTimestamp(m["lastSeen"])
		if n, counted := m["count"].(float64); counted && n == 0 {
			used = "not signed in here"
		}
		fmt.Fprintf(w, "%-22v %-8v %-40v %s%s\n", m["id"], m["how"], m["name"], used, state)
	}
	blocked, _ := out["blocked"].([]any)
	for _, b := range blocked {
		m, _ := b.(map[string]any)
		fmt.Fprintf(w, "%-22v signed out %s: %v may not sign in (fyr device allow %v)\n", m["id"], formatTimestamp(m["at"]), m["name"], m["id"])
	}
}

func printStatus(out map[string]any) {
	writeStatus(os.Stdout, out)
}

func writeStatus(w io.Writer, out map[string]any) {
	fmt.Fprintf(w, "%-8s always required (fyr open signs in this machine)\n", "sign-in")
	if owner, _ := out["ownerLogin"].(string); owner != "" {
		fmt.Fprintf(w, "%-8s %s (%v)\n", "owner", owner, out["ownerSource"])
	} else {
		fmt.Fprintf(w, "%-8s not set (Tailscale Serve sign-in is off; loopback and LAN work without one)\n", "owner")
	}
}

// pairCommand is `fyr pair` (open an invite here: text, QR, a code to type on the
// other install) and `fyr pair CODE [-addr host:port]` (join with one).
func pairCommand(data, addr string, args []string) error {
	if len(args) == 0 {
		out, err := ownerCall(data, "POST", session.OwnerPathPairInvite, nil)
		if err != nil {
			return err
		}
		if q, _ := out["qr"].(string); q != "" {
			fmt.Print(q)
		}
		code := out["code"]
		fmt.Printf("%v\nThe invite works once, for 10 minutes. On the other install run: fyr pair %v\n(add -addr host:port when it cannot find this install by itself)\n", code, code)
		return nil
	}
	out, err := ownerCall(data, "POST", session.OwnerPathPairJoin, map[string]string{"code": args[0], "addr": addr})
	if err != nil {
		return err
	}
	fmt.Printf("Paired with %v (%v).\n", out["name"], out["addr"])
	return nil
}

// linkWords says a link in a few words: up (which side opened it) or down (why).
func linkWords(l map[string]any) string {
	switch l["state"] {
	case "up":
		who := map[string]string{"here": "opened from here", "them": "opened by it"}[fmt.Sprint(l["opened"])]
		return strings.TrimSpace("link up " + who)
	case "connecting":
		return "link connecting"
	}
	if e, _ := l["error"].(map[string]any); e != nil {
		return fmt.Sprintf("link down: %v (%v)", e["kind"], e["text"])
	}
	return "link down"
}
