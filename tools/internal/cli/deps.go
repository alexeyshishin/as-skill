package cli

import (
	"claude-harness/tools/internal/harness"
	"claude-harness/tools/internal/iostreams"
	"claude-harness/tools/internal/prompt"
	"claude-harness/tools/internal/prompt/tui"
)

type Deps struct {
	IO          *iostreams.IOStreams
	Prompter    func() prompt.Prompter
	Interactive func() bool
	Locator     harness.Locator
}

func (d Deps) newPrompter() prompt.Prompter {
	if d.Prompter == nil {
		return tui.New()
	}
	return d.Prompter()
}

func (d Deps) interactive() bool {
	if d.Interactive == nil {
		return prompt.IsInteractive()
	}
	return d.Interactive()
}
