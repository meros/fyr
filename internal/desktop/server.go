package desktop

import (
	"slices"
	"strings"
)

// Action is one thing a notification offers (decision 0057, V0.native-offers).
type Action struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Role  string `json:"role"` // answer, merge, decline, settle, snooze or open
}

// ReplyOffer: the owner may answer in their own words.
type ReplyOffer struct {
	Placeholder string `json:"placeholder"`
}

// Server is what the desktop's notification server is and can do
// (GetServerInformation, GetCapabilities).
type Server struct {
	Name string
	Caps []string
}

func (s Server) can(c string) bool { return slices.Contains(s.Caps, c) }

// draws: mako and dunst say they do actions, and draw no button for them.
func (s Server) draws() bool {
	return s.can("actions") && !strings.EqualFold(s.Name, "mako") && !strings.EqualFold(s.Name, "dunst")
}

// room is how many buttons the server shows. GNOME drops the rest in silence.
func (s Server) room() int {
	if strings.EqualFold(s.Name, "gnome-shell") {
		return 3
	}
	return 1 << 10
}

// replyMayBeOff: swaync says it takes replies also when its config turned them
// off.
func (s Server) replyMayBeOff() bool {
	n := strings.ToLower(s.Name)
	return n == "swaync" || n == "swaynotificationcenter"
}

// Button is one action of a notification as the server gets it.
type Button struct{ Key, Label string }

// The keys that are the app's own. keyReply is KDE's extension: the server
// draws a text field and answers with NotificationReplied.
const (
	keyDefault   = "default" // a click on the notification itself
	keyOpen      = "open"
	keyReplyOpen = "reply-open"
	keyReply     = "inline-reply"
)

// Buttons is what n shows on this server, a click first. The choices show all
// or not at all: a part of them would read as if it were all there is, so
// where they do not fit the owner opens the card instead.
func (s Server) Buttons(n Notice) []Button {
	if !s.can("actions") {
		return nil
	}
	click := Button{keyDefault, "Open"}
	if n.ID == "" || !s.draws() {
		return []Button{click}
	}
	choice := func(a Action) bool { return a.Role == "answer" || a.Role == "merge" || a.Role == "decline" }
	choices := 0
	for _, a := range n.Actions {
		if choice(a) {
			choices++
		}
	}
	whole := n.Complete && choices <= s.room()
	opens := slices.ContainsFunc(n.Actions, func(a Action) bool { return a.Role == "open" })
	type entry struct {
		Button
		keep bool
	}
	var list []entry
	if !whole && !opens {
		opens = true
		list = append(list, entry{Button{keyOpen, "Open"}, true})
	}
	var reply []entry
	if n.Reply != nil {
		inline := s.can(keyReply)
		if inline {
			reply = append(reply, entry{Button{keyReply, "Reply"}, false})
		}
		if (!inline || s.replyMayBeOff()) && !opens {
			label := "Reply"
			if inline {
				label = "Reply in Fyr"
			}
			reply = append(reply, entry{Button{keyReplyOpen, label}, false})
		}
	}
	for _, a := range n.Actions {
		if choice(a) && !whole {
			continue
		}
		if a.Role == "snooze" {
			list, reply = append(list, reply...), nil
		}
		key := a.ID
		if a.Role == "open" {
			key = keyOpen
		}
		list = append(list, entry{Button{key, a.Label}, choice(a)})
	}
	list = append(list, reply...)
	for i := len(list) - 1; i >= 0 && len(list) > s.room(); i-- {
		if !list[i].keep {
			list = slices.Delete(list, i, i+1)
		}
	}
	out := []Button{click}
	for _, e := range list {
		out = append(out, e.Button)
	}
	return out
}
