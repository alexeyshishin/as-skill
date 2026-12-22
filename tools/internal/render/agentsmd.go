package render

import (
	"bytes"
	"strings"
)

const (
	BlockBegin = "<!-- as-skill:rules:begin -->"
	BlockEnd   = "<!-- as-skill:rules:end -->"
)

type blockSpan struct {
	start, end int
}

func findBlock(b []byte) blockSpan {
	s := bytes.Index(b, []byte(BlockBegin))
	if s < 0 {
		return blockSpan{start: -1, end: -1}
	}

	e := bytes.Index(b[s:], []byte(BlockEnd))
	if e < 0 {
		return blockSpan{start: -1, end: -1}
	}

	return blockSpan{start: s, end: s + e + len(BlockEnd)}
}

func UpsertBlock(existing []byte, body string) []byte {
	block := BlockBegin + "\n" + body
	if body != "" && body[len(body)-1] != '\n' {
		block += "\n"
	}

	block += BlockEnd

	span := findBlock(existing)

	s, e := span.start, span.end

	if s >= 0 {
		out := make([]byte, 0, len(existing)+len(block))
		out = append(out, existing[:s]...)
		out = append(out, block...)

		return append(out, existing[e:]...)
	}

	out := append([]byte(nil), existing...)
	if len(out) > 0 {
		if out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}

		out = append(out, '\n')
	}

	out = append(out, block...)

	return append(out, '\n')
}

func RemoveBlock(existing []byte) ([]byte, bool) {
	span := findBlock(existing)

	s, e := span.start, span.end

	if s < 0 {
		return existing, false
	}

	pre, post := existing[:s], existing[e:]
	if string(post) == "\n" {
		pre, post = trimAdded(pre), nil
	}

	out := make([]byte, 0, len(pre)+len(post))
	out = append(out, pre...)

	return append(out, post...), true
}

func trimAdded(pre []byte) []byte {
	if bytes.HasSuffix(pre, []byte("\n\n")) {
		return pre[:len(pre)-1]
	}

	return pre
}

func AgentsBlockBody(files []string) string {
	var b strings.Builder
	b.WriteString("Always follow these rules:\n")

	for _, f := range files {
		b.WriteString("- `" + f + "`\n")
	}

	return b.String()
}
