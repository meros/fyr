package tools

import (
	"context"
	"errors"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// The ask tool (SPEC V0.ask-tool): the agent asks the owner a question on a
// card instead of writing it in its message. The call returns at once; the
// answer arrives in the agent feed.

// AskDesc is the ask tool's description.
const AskDesc = "Ask the owner a question on a card. Use it whenever the owner must answer or choose before the work can go on, instead of writing the question in your message: a question in text is easy to miss, because the thread looks finished. Fyr shows a question card in this thread on desktop and phone, puts the thread in the owner's Your move and notifies them. The call returns at once: the answer arrives as a message starting with [Fyr], also after a restart. Give each question 2 to 4 options when you can name them, the one you recommend first and marked recommended; the owner can always answer in their own words, and a question without options is answered that way. The owner may answer only some of the questions (the rest come back as (skipped)) or cancel the card without answering it: both arrive as a [Fyr] message that says so, and you go on from it instead of asking the same question again. Ask up to 4 questions that belong together in one call. Each question says what is already live or tried, so the owner does not offer it again; for a visual or layout choice, show the alternatives with show before the card. Do not ask for permission to go on, and do not ask what you can find out yourself."

// askOption and askQuestion are ask's arguments, as core.Option and
// core.Question with the words the schema shows.
type askOption struct {
	Label       string `json:"label" desc:"The choice in 1 to 5 words." mcp:"required"`
	Description string `json:"description" desc:"What choosing it means."`
	Recommended bool   `json:"recommended" desc:"true on the one option you suggest; the card marks it \"suggested\". At most one per question."`
}

type askQuestion struct {
	Question    string      `json:"question" desc:"The question itself first, as one sentence that stands on its own and ends with a question mark; then at most two short sentences of background. The inbox and the lock screen show only the start, and the owner may read only the card." mcp:"required"`
	Header      string      `json:"header" desc:"A label of one or two words."`
	Options     []askOption `json:"options" maxItems:"4" desc:"The choices, at most 4, the recommended one first and marked recommended. Leave it out for a question the owner answers in their own words."`
	MultiSelect bool        `json:"multiSelect" desc:"The owner may choose several options."`
}

type askArgs struct {
	Questions []askQuestion `json:"questions" minItems:"1" maxItems:"4" mcp:"required"`
}

func askTool(h Host) mcp.Tool {
	return mcp.Typed(toolname.Ask, AskDesc, func(_ context.Context, th string, a askArgs) (string, error) {
		if len(a.Questions) == 0 {
			return "", errors.New("questions must be a list of {question, options?}")
		}
		qs := make([]core.Question, len(a.Questions))
		for i, q := range a.Questions {
			qs[i] = core.Question{Question: q.Question, Header: q.Header, MultiSelect: q.MultiSelect}
			if q.Options != nil { // [] stays [] in the record, absent stays null
				qs[i].Options = make([]core.Option, len(q.Options))
				for j, o := range q.Options {
					qs[i].Options[j] = core.Option(o)
				}
			}
		}
		if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindAsk, Thread: th, Args: core.AskArgs{ID: newID("d_"), Questions: qs}}); err != nil {
			return "", err
		}
		return "The owner sees the question card. The answer arrives as a message starting with [Fyr]. Go on with work that does not depend on the answer, or end your turn; do not decide it yourself meanwhile, and do not repeat the question in your message.", nil
	})
}
