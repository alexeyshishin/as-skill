package tui

import (
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func bannerScreen() *screen {
	return &screen{
		kind: kindSelect, id: "hub", title: "Pick one",
		opts:   []prompt.Option{{Value: "a", Label: "Alpha"}, {Value: "b", Label: "Beta"}},
		banner: &prompt.Banner{Tagline: "the tagline", Commands: []string{"as-skill --help"}, Try: "as-skill add git"},
	}
}

func TestBannerShownWhenItFits(t *testing.T) {
	t.Parallel()

	a := newApp(bannerScreen())
	a.w, a.h = 80, 30

	out := a.render()
	for _, want := range []string{"███████", "the tagline", "$ ", "as-skill --help", "try: ", "Alpha", "Beta"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

func TestBannerDroppedOnSmallTerminal(t *testing.T) {
	t.Parallel()

	for _, size := range [][2]int{{80, 16}, {50, 40}} {
		a := newApp(bannerScreen())
		a.w, a.h = size[0], size[1]

		out := a.render()
		if strings.Contains(out, "███") || strings.Contains(out, "the tagline") {
			t.Errorf("%v: banner shown\n%s", size, out)
		}

		if !strings.Contains(out, "Alpha") || !strings.Contains(out, "Beta") {
			t.Errorf("%v: options lost\n%s", size, out)
		}
	}
}
