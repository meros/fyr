package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Regenerate title (V0.108): Fyr asks a small model for a new thread title
// from the conversation so far. The owner's press replaces any title; the
// agent's request (thread_rename {regenerate: true}) keeps a name the owner
// gave. The engine makes the call; its result comes back as KindTitleMade.

// Automatic titles (V0.auto-title): a thread whose title came from its first
// message gets a made title twice, by itself: once early in its first run
// (TitleAutoStart: StartTitleAfter into it, or at its end if that is
// sooner), so a vague or image-only first message is named from what the
// agent did, and once when its goal is clear (TitleAutoGoal): its
// first change appears, or it settles. A name the owner or the agent gave
// stops both; a thread named at its start (thread_new's title) has none.
const (
	// TitleAutoFirst: the title is the first message's line; the start
	// title is due.
	TitleAutoFirst = "first"
	// TitleAutoStart: the start title was asked; the goal title is due.
	TitleAutoStart = "start"
	// TitleAutoDone: both were asked (or the goal came first).
	TitleAutoDone = "done"
	// TitleAutoAgain: the goal title found no conversation to read; it is
	// asked again at the end of the next run (V0.press-thread-title (3)).
	TitleAutoAgain = "again"
	// TitleAutoEmpty: the thread started with no message
	// (V0.empty-thread-start); its first message names it, as
	// TitleAutoFirst.
	TitleAutoEmpty = "empty"
)

// EmptyTitle is the title of a thread started with no message, until its
// first message names it.
const EmptyTitle = "New thread"

// pressPrefix starts the message a press sends its agent (PressNotice).
const pressPrefix = "[Fyr] The owner pressed "

// PressNotice is the message an agent's press sends: Fyr's frame (what was
// pressed, on what) and the press's prompt on the lines after it.
func PressNotice(label, on, prompt string) string {
	return fmt.Sprintf("%s%q on %s.\n%s", pressPrefix, label, on, prompt)
}

// PressBrief reads a PressNotice back: the press's label and its prompt,
// without the frame. ok is false for any other message.
func PressBrief(text string) (label, prompt string, ok bool) {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	q, found := strings.CutPrefix(first, pressPrefix)
	if !found {
		return "", "", false
	}
	quoted, err := strconv.QuotedPrefix(q)
	if err != nil {
		return "", "", false
	}
	if label, err = strconv.Unquote(quoted); err != nil {
		return "", "", false
	}
	return strings.TrimSpace(label), strings.TrimSpace(rest), true
}

// PlaceholderTitle is a thread's title until a model makes one: the first
// message's line (TitleFrom), or the press's label when a press started
// the thread (V0.press-thread-title (2)).
func PlaceholderTitle(text string) string {
	if label, _, ok := PressBrief(text); ok && label != "" {
		return TitleFrom(label)
	}
	return TitleFrom(text)
}

// ByFyr is the made title Fyr asked for by itself (V0.auto-title).
const ByFyr = "fyr"

// KindTitleMade is the result of a title call the owner or Fyr started.
const KindTitleMade = "title.made"

// ObsTitle is the observer that reports a made title.
const ObsTitle = "title"

// EffectTitle asks the engine to make a title from the conversation.
const EffectTitle EffectKind = "title"

// TitleMade is a title call's result: the title, or the reason it failed.
// By is who asked: the owner's press, or Fyr itself (ByFyr).
type TitleMade struct {
	Title string `json:"title,omitempty"`
	By    string `json:"by"`
	Error string `json:"error,omitempty"`
	// Auto is the moment of an automatic title: TitleAutoStart or TitleAutoGoal.
	Auto string `json:"auto,omitempty"`
	// Again: the call failed because the thread had no conversation yet,
	// so a goal title stays due (V0.press-thread-title (3)).
	Again bool `json:"again,omitempty"`
}

func init() {
	register(&OwnerCommand{Name: "thread.regenerateTitle", Label: "Regenerate title",
		Apply: func(_ *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			return Result{Effects: []Effect{{Kind: EffectTitle, ByOwner: true}}}, nil
		}})
	RegisterKind(&InputKind{Name: KindTitleMade, From: observed, Reduce: reduceTitleMade})
}

func reduceTitleMade(r Rec, in Input, _ time.Time) (Result, error) {
	x, err := argsOf[TitleMade](in)
	if err != nil {
		return Result{}, err
	}
	title := CleanTitle(x.Title)
	if x.Error != "" || title == "" {
		why := x.Error
		if why == "" {
			why = "the model gave no title"
		}
		if x.By == ByFyr {
			if x.Again && x.Auto == TitleAutoGoal && r.T.TitleBy == "" && r.T.TitleAuto == TitleAutoDone {
				r.T.TitleAuto = TitleAutoAgain // V0.press-thread-title (3): asked again at the next run's end
			}
			return Result{}, nil // V0.auto-title (4): nobody asked, so a failure is quiet; the title stays
		}
		return Result{Events: []Event{{"effect.error", map[string]any{"kind": "title", "error": TitleFailed(why)}}}}, nil
	}
	if x.By == ByFyr {
		return autoTitleMade(r.T, x, title), nil
	}
	if x.By != ByOwner {
		return Result{}, &Rejection{Code: RejectBadArgs, Reason: "only the owner's regenerate or Fyr's own lands as a made title"}
	}
	r.T.Title, r.T.TitleBy = title, ByOwner
	return Result{Events: []Event{{"thread.renamed", map[string]any{"title": title, "by": ByOwner, "regenerated": true}}}}, nil
}

// autoTitleMade lands an automatic title (V0.auto-title (3)): only while
// nobody has named the thread, also when they did while the call ran. The
// title stays Fyr's (titleBy ""), so the agent's and the owner's rename and
// the next automatic title may still replace it.
func autoTitleMade(t *Thread, x TitleMade, title string) Result {
	if t.TitleBy != "" || t.TitleAuto == "" || t.Title == title {
		return Result{}
	}
	t.Title = title
	return Result{Events: []Event{{"thread.renamed", map[string]any{"title": title, "by": ByFyr, "auto": x.Auto}}}}
}

// StartTitleAfter is how far into the first run the start title is asked
// (V0.auto-title-timely (1)): long enough for the agent to have read and
// said something, short of the minutes a first run often takes.
const StartTitleAfter = 45 * time.Second

// titleAutoAfter asks for the automatic titles (V0.auto-title (1), (2)):
// StartTitleAfter into the thread's first run (on the agent's next message)
// or at its end, and when its first change appears or it settles. Each is
// asked once; the goal's makes the start's moot.
func titleAutoAfter(before, t *Thread, in Input, now time.Time) []Effect {
	if t.TitleBy != "" || t.TitleAuto == "" || t.TitleAuto == TitleAutoDone {
		return nil
	}
	goal := len(before.Changes) == 0 && len(t.Changes) > 0 || before.Settle.At == nil && t.Settle.At != nil
	switch {
	case goal:
		t.TitleAuto = TitleAutoDone
		return []Effect{{Kind: EffectTitle, TitleFx: &TitleFx{TitleAuto: TitleAutoGoal}}}
	case t.TitleAuto == TitleAutoAgain && in.Kind == KindRunEnded && before.Running && !t.Running:
		t.TitleAuto = TitleAutoDone // V0.press-thread-title (3)
		return []Effect{{Kind: EffectTitle, TitleFx: &TitleFx{TitleAuto: TitleAutoGoal}}}
	case t.TitleAuto == TitleAutoFirst && in.Kind == KindRunEnded && before.Running && !t.Running,
		t.TitleAuto == TitleAutoFirst && in.Kind == KindDigest && t.Running && t.RunStartedAt != nil && now.Sub(*t.RunStartedAt) >= StartTitleAfter:
		t.TitleAuto = TitleAutoStart
		return []Effect{{Kind: EffectTitle, TitleFx: &TitleFx{TitleAuto: TitleAutoStart}}}
	}
	return nil
}

// TitleAutoGoal names the goal title in an Effect's TitleAuto.
const TitleAutoGoal = "goal"

// TitleFailed is the line the thread and the agent get when a title call
// fails.
func TitleFailed(why string) string {
	return fmt.Sprintf("Fyr could not regenerate the title: %s. The title stays.", strings.TrimSuffix(strings.TrimSpace(why), "."))
}

// thinkBlock is a reasoning block a model may write before its answer, over
// several lines; thinkTag is a think tag left anywhere (V0.title-think).
var (
	thinkBlock = regexp.MustCompile(`(?is)^\s*<think>.*?</think>`)
	thinkTag   = regexp.MustCompile(`(?i)</?think>`)
)

// CleanTitle makes a title of what a model wrote: the first line that is not
// empty, after a leading <think>…</think> block and any stray think tag are
// dropped, without quotes, Markdown emphasis, a "Title:" prefix or a final
// full stop, with its spaces collapsed, cut to MaxTitle characters. An answer
// that is only reasoning gives "".
func CleanTitle(s string) string {
	s = thinkTag.ReplaceAllString(thinkBlock.ReplaceAllString(s, ""), "")
	line := ""
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			line = l
			break
		}
	}
	line = strings.Join(strings.Fields(line), " ")
	for {
		before := line
		for _, p := range []string{"Title:", "title:", "TITLE:"} {
			line = strings.TrimSpace(strings.TrimPrefix(line, p))
		}
		line = strings.Trim(line, "\"'`*_«»“”‘’ ")
		line = strings.TrimSuffix(line, ".")
		if line == before {
			break
		}
	}
	if utf8.RuneCountInString(line) > MaxTitle {
		return string([]rune(line)[:MaxTitle-1]) + "…"
	}
	return line
}

// placeholderChars is the longest first title before the made one
// (V0.auto-title (6)).
const placeholderChars = 60

// TitleFrom makes a first title from the first line of a prompt: the line,
// or its first sentence when the line is long, else the line cut at a word
// to placeholderChars. It stands until the start title (V0.auto-title).
func TitleFrom(text string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	if line == "" {
		return "Image"
	}
	if utf8.RuneCountInString(line) <= placeholderChars {
		return line
	}
	if i := strings.IndexAny(line, ".?!"); i > 0 && i+1 < len(line) && line[i+1] == ' ' {
		if s := line[:i+1]; utf8.RuneCountInString(s) <= placeholderChars && len(strings.Fields(s)) >= 3 {
			return strings.TrimSuffix(s, ".")
		}
	}
	r := []rune(line)[:placeholderChars]
	cut := string(r)
	if i := strings.LastIndexByte(cut, ' '); i >= placeholderChars/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-") + "…"
}

func init() {
	register(&OwnerCommand{Name: "thread.rename", Label: "Rename",
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			s := strings.TrimSpace(a.Str("title"))
			if s == "" {
				return Result{}, fmt.Errorf("%w: empty title", ErrBadArgs)
			}
			t.Title, t.TitleBy = s, ByOwner
			return Result{}, nil
		}})
}

// MaxTitle is the longest thread title in characters (V0.69).
const MaxTitle = 80

// reduceRetitle is the agent's thread_rename (V0.69): one trimmed line of at
// most MaxTitle characters; a name the owner gave is kept.
func reduceRetitle(r Rec, in Input, _ time.Time) (Result, error) {
	a, _ := in.Args.(map[string]any)
	title, _ := a["title"].(string)
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return Result{}, &Rejection{Code: RejectBadArgs, Reason: "the title is empty"}
	}
	if utf8.RuneCountInString(title) > MaxTitle {
		return Result{}, &Rejection{Code: RejectBadArgs, Reason: fmt.Sprintf("a title has at most %d characters", MaxTitle)}
	}
	if err := CanWrite(FieldThreadTitle, ByAgent, r.T.TitleBy, "this thread"); err != nil {
		return Result{}, err
	}
	if r.T.Title == title && r.T.TitleBy == ByAgent {
		return Result{}, nil
	}
	// V0.auto-title (1): the agent's rename to the title Fyr made still
	// makes it the agent's, so Fyr's goal title keeps it.
	r.T.Title, r.T.TitleBy = title, ByAgent
	return Result{Events: []Event{{"thread.renamed", map[string]any{"title": title, "by": ByAgent}}}}, nil
}

const (
	KindThreadRetitle = "thread.retitle"
)

func init() {
	RegisterKind(&InputKind{Name: KindThreadRetitle, From: agentOnly, Reduce: reduceRetitle})
}
