package front

import (
	"encoding/json"
)

const subsKey = "auth.pushsubs"

// noteSub remembers which client subscribed an endpoint (a session, in a record
// from before V0.one-client-per-device).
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
