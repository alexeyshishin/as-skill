package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/aymanbagabas/go-udiff"

	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	maxDiffLines = 5000
	diffHeader   = 2
)

func sanitize(s string) string {
	s = strings.ReplaceAll(s, "\t", "    ")

	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}

		return r
	}, s)
}

func (t *doctorTUI) diffLines(changes []install.Change) []prompt.PageLine {
	var out []prompt.PageLine

	for i := range changes {
		out = append(out, t.changeLines(&changes[i])...)

		if len(out) > maxDiffLines {
			return append(out[:maxDiffLines], prompt.PageLine{Text: "… diff truncated", Tone: prompt.ToneWarn})
		}
	}

	return out
}

func (t *doctorTUI) harnessRel(path string) string {
	rel, err := filepath.Rel(t.setup.harnessRoot, path)
	if err != nil {
		return path
	}

	return rel
}

func summary(c *install.Change) string {
	switch {
	case c.Symlink:
		return "symlink or special file in the project, not followed"
	case c.TooLarge:
		return fmt.Sprintf("too large to diff: project %d bytes, harness %d bytes", c.OldSize, c.NewSize)
	case c.Binary:
		return fmt.Sprintf("binary files differ: project %d bytes, harness %d bytes", c.OldSize, c.NewSize)
	}

	return ""
}

func (t *doctorTUI) changeLines(c *install.Change) []prompt.PageLine {
	from := sanitize("project/" + filepath.ToSlash(t.rel(c.Path)))
	to := sanitize("harness/" + filepath.ToSlash(t.harnessRel(c.Source)))
	title := []prompt.PageLine{{Text: fmt.Sprintf("%s %s", c.Kind, from), Tone: prompt.ToneWarn}}

	if note := summary(c); note != "" {
		return append(title, prompt.PageLine{Text: note}, prompt.PageLine{})
	}

	text := udiff.Unified(from, to, string(c.Old), string(c.New))
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		title = append(title, prompt.PageLine{Text: sanitize(line), Tone: diffTone(i, line)})
	}

	return append(title, prompt.PageLine{})
}

func diffTone(i int, line string) prompt.Tone {
	switch {
	case i < diffHeader:
		return prompt.ToneNone
	case strings.HasPrefix(line, "+"):
		return prompt.ToneGood
	case strings.HasPrefix(line, "-"):
		return prompt.ToneBad
	case strings.HasPrefix(line, "@@"):
		return prompt.ToneWarn
	}

	return prompt.ToneNone
}
