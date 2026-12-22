package tui

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

type pathParts struct {
	dir, base string
}

func splitPath(value string) pathParts {
	cut := strings.LastIndexAny(value, "/"+string(os.PathSeparator))

	return pathParts{dir: value[:cut+1], base: value[cut+1:]}
}

type completion struct {
	result  string
	matches []string
}

const (
	rankExact = iota
	rankPrefix
	rankOther
)

type ranked struct {
	path string
	rank int
}

func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return home
}

func resolveReadDir(dirPart, home string) (string, bool) {
	if dirPart == "" {
		return ".", true
	}

	if !strings.HasPrefix(dirPart, "~/") {
		return dirPart, true
	}

	if home == "" {
		return "", false
	}

	return home + dirPart[1:], true
}

func rankEntry(e os.DirEntry, readDir, base, lowBase string) (int, bool) {
	name := e.Name()
	if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
		return 0, false
	}

	lowName := strings.ToLower(name)
	if !strings.Contains(lowName, lowBase) {
		return 0, false
	}

	if !e.IsDir() {
		if e.Type()&os.ModeSymlink == 0 {
			return 0, false
		}

		info, err := os.Stat(fmt.Sprintf("%s%c%s", readDir, os.PathSeparator, name))
		if err != nil || !info.IsDir() {
			return 0, false
		}
	}

	switch {
	case lowName == lowBase:
		return rankExact, true
	case strings.HasPrefix(lowName, lowBase):
		return rankPrefix, true
	}

	return rankOther, true
}

func dirMatches(value string) []string {
	return dirMatchesIn(value, userHome())
}

func dirMatchesIn(value, home string) []string {
	if value == "" {
		return nil
	}

	if value == "~" {
		return []string{"~/"}
	}

	parts := splitPath(value)
	dirPart, base := parts.dir, parts.base

	readDir, ok := resolveReadDir(dirPart, home)
	if !ok {
		return nil
	}

	entries, err := os.ReadDir(readDir)
	if err != nil {
		return nil
	}

	lowBase := strings.ToLower(base)

	var found []ranked

	for _, e := range entries {
		rank, ok := rankEntry(e, readDir, base, lowBase)
		if !ok {
			continue
		}

		found = append(found, ranked{dirPart + e.Name() + "/", rank})
	}

	return sortRanked(found)
}

func sortRanked(found []ranked) []string {
	sort.SliceStable(found, func(i, j int) bool {
		if found[i].rank != found[j].rank {
			return found[i].rank < found[j].rank
		}

		return found[i].path < found[j].path
	})

	if len(found) == 0 {
		return nil
	}

	out := make([]string, len(found))
	for i, f := range found {
		out[i] = f.path
	}

	return out
}

func commonPrefix(items []string) string {
	if len(items) == 0 {
		return ""
	}

	prefix := []rune(items[0])
	for _, it := range items[1:] {
		r := []rune(it)

		n := 0
		for n < len(prefix) && n < len(r) && prefix[n] == r[n] {
			n++
		}

		prefix = prefix[:n]
	}

	return string(prefix)
}

func tabResult(value string) completion {
	return tabResultIn(value, userHome())
}

func tabResultIn(value, home string) completion {
	matches := dirMatchesIn(value, home)

	switch len(matches) {
	case 0:
		return completion{result: value}
	case 1:
		return completion{result: matches[0], matches: matches}
	}

	parts := splitPath(value)
	dirPart, base := parts.dir, parts.base
	lowBase := strings.ToLower(base)

	names := make([]string, len(matches))
	for i, m := range matches {
		name := splitPath(strings.TrimSuffix(m, "/")).base
		if !strings.HasPrefix(strings.ToLower(name), lowBase) {
			return completion{result: value, matches: matches}
		}

		names[i] = name
	}

	lcp := commonPrefix(names)
	if len([]rune(lcp)) > len([]rune(base)) {
		return completion{result: dirPart + lcp, matches: matches}
	}

	return completion{result: value, matches: matches}
}

func wrapSel(sel, delta, total int) int {
	if total <= 0 {
		return -1
	}

	if delta > 0 {
		if sel+1 >= total {
			return 0
		}

		return sel + 1
	}

	if sel <= 0 {
		return total - 1
	}

	return sel - 1
}

func scrollOff(off, sel, total, rows int) int {
	if total <= rows || rows < 2 {
		return 0
	}

	window := rows - 1

	if sel >= 0 {
		if sel < off {
			off = sel
		}

		if sel >= off+window {
			off = sel - window + 1
		}
	}

	return min(max(off, 0), total-window)
}
