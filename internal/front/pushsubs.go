package front

import (
	"encoding/json"
	"slices"
)

const subsKey = "auth.pushsubs"

// noteSub remembers which client subscribed an endpoint (or a session, in a
// legacy record).
func (n *notifier) noteSub(device, endpoint string) {
	if n.store == nil || device == "" || endpoint == "" {
		return
	}
	n.subMu.Lock()
	defer n.subMu.Unlock()
	m := n.loadSubs()
	for _, e := range m[device] {
		if e == endpoint {
			return
		}
	}
	m[device] = append(m[device], endpoint)
	b, _ := json.Marshal(m)
	n.store.SetKV(subsKey, string(b))
}

// tieSub makes client the one an endpoint belongs to: a native app keeps its
// endpoint when its window signs in as another client.
func (n *notifier) tieSub(client, endpoint string) {
	if n.store == nil || n.subClient(endpoint) == client {
		return
	}
	n.subMu.Lock()
	defer n.subMu.Unlock()
	m := n.loadSubs()
	for c, es := range m {
		if es = slices.DeleteFunc(es, func(e string) bool { return e == endpoint }); len(es) > 0 {
			m[c] = es
		} else {
			delete(m, c)
		}
	}
	m[client] = append(m[client], endpoint)
	b, _ := json.Marshal(m)
	n.store.SetKV(subsKey, string(b))
}

// subClient is the client an endpoint belongs to, "" for none.
func (n *notifier) subClient(endpoint string) string {
	if n.store == nil {
		return ""
	}
	n.subMu.Lock()
	defer n.subMu.Unlock()
	for c, es := range n.loadSubs() {
		if slices.Contains(es, endpoint) {
			return c
		}
	}
	return ""
}

// loadSubs reads the subscriptions by client. Called with n.subMu held.
func (n *notifier) loadSubs() map[string][]string {
	m := map[string][]string{}
	if raw, err := n.store.GetKV(subsKey); err == nil && raw != "" {
		json.Unmarshal([]byte(raw), &m)
	}
	return m
}

// dropSubs drops the push subscriptions a signed-out client, or a session of its, made.
func (n *notifier) dropSubs(device string) {
	if n.store == nil || n.push == nil {
		return
	}
	n.subMu.Lock()
	defer n.subMu.Unlock()
	m := n.loadSubs()
	for _, e := range m[device] {
		n.push.Unsubscribe(e)
	}
	delete(m, device)
	b, _ := json.Marshal(m)
	n.store.SetKV(subsKey, string(b))
}
