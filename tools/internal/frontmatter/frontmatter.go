package frontmatter

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type Kind int

const (
	Scalar Kind = iota
	List
	Map
)

type Value struct {
	Kind   Kind
	Str    string
	List   []string
	Map    map[string]string
	Line   int
	Quoted bool
}

type Doc struct {
	Keys   []string
	Fields map[string]Value
	Body   string
}

type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

func errf(line int, format string, args ...any) error {
	return &Error{Line: line, Msg: fmt.Sprintf(format, args...)}
}

var keyRe = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*) *:(?: +(.*))?$`)

func (d *Doc) Has(key string) bool {
	_, ok := d.Fields[key]

	return ok
}

func (d *Doc) String(key string) (string, bool) {
	v, ok := d.Fields[key]
	if !ok || v.Kind != Scalar {
		return "", false
	}

	return v.Str, true
}

func Parse(data []byte) (*Doc, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")

	lines := strings.Split(text, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		return nil, errf(1, "missing frontmatter (file does not start with \"---\")")
	}

	end, err := closingFence(lines)
	if err != nil {
		return nil, err
	}

	return parseDoc(lines, end)
}

func parseDoc(lines []string, end int) (*Doc, error) {
	doc := &Doc{Fields: map[string]Value{}, Body: strings.Join(lines[end+1:], "\n")}

	i := 1
	for i < end {
		raw := lines[i]
		lineNo := i + 1

		if isSkippable(strings.TrimSpace(raw)) {
			i++

			continue
		}

		if raw[0] == ' ' || raw[0] == '\t' {
			return nil, errf(lineNo, "unexpected indented line")
		}

		m := keyRe.FindStringSubmatch(strings.TrimRight(raw, " \t"))
		if m == nil {
			return nil, errf(lineNo, "expected \"key: value\", got %q", raw)
		}

		key, rest := m[1], strings.TrimSpace(m[2])
		if _, dup := doc.Fields[key]; dup {
			return nil, errf(lineNo, "duplicate key %q", key)
		}

		val, next, err := parseValue(lines, i, end, rest)
		if err != nil {
			return nil, err
		}

		val.Line = lineNo

		doc.Keys = append(doc.Keys, key)
		doc.Fields[key] = val
		i = next
	}

	return doc, nil
}

func closingFence(lines []string) (int, error) {
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			return i, nil
		}
	}

	return -1, errf(1, "frontmatter not terminated with a closing \"---\"")
}

func parseValue(lines []string, i, end int, rest string) (Value, int, error) {
	lineNo := i + 1

	switch {
	case rest == "" || strings.HasPrefix(rest, "#"):
		return parseNested(lines, i, end)
	case rest[0] == '>' || rest[0] == '|':
		return parseBlock(lines, i, end, rest)
	case rest[0] == '"' || rest[0] == '\'':
		return parseQuotedValue(lines, i, end, rest, lineNo)
	case rest[0] == '[':
		items, err := parseFlowList(rest, lineNo)
		if err != nil {
			return Value{}, 0, err
		}

		return Value{Kind: List, List: items}, i + 1, nil
	case rest[0] == '{':
		return Value{}, 0, errf(lineNo, "flow maps are not supported")
	}

	return parsePlainValue(lines, i, end, rest, lineNo)
}

func parseQuotedValue(lines []string, i, end int, rest string, lineNo int) (Value, int, error) {
	s, err := unquote(rest, lineNo)
	if err != nil {
		return Value{}, 0, err
	}

	if err := noIndentedFollow(lines, i+1, end); err != nil {
		return Value{}, 0, err
	}

	return Value{Kind: Scalar, Str: s, Quoted: true}, i + 1, nil
}

func parsePlainValue(lines []string, i, end int, rest string, lineNo int) (Value, int, error) {
	if strings.Contains(rest, ": ") || strings.HasSuffix(rest, ":") {
		return Value{}, 0, errf(lineNo, "plain scalar contains \": \" — quote it")
	}

	if idx := strings.Index(rest, " #"); idx >= 0 {
		rest = strings.TrimSpace(rest[:idx])
	}

	if err := noIndentedFollow(lines, i+1, end); err != nil {
		return Value{}, 0, err
	}

	return Value{Kind: Scalar, Str: rest}, i + 1, nil
}

func noIndentedFollow(lines []string, from, end int) error {
	if from < end && lines[from] != "" && (lines[from][0] == ' ' || lines[from][0] == '\t') &&
		strings.TrimSpace(lines[from]) != "" {
		return errf(from+1, "unexpected indented line after a single-line value")
	}

	return nil
}

func indentOf(s string) (int, error) {
	n := 0

	for _, c := range s {
		switch c {
		case ' ':
			n++
		case '\t':
			return 0, errors.New("tab in indentation")
		default:
			return n, nil
		}
	}

	return n, nil
}

func parseNested(lines []string, i, end int) (Value, int, error) {
	j := i + 1
	for j < end && strings.TrimSpace(lines[j]) == "" {
		j++
	}

	if j >= end {
		return Value{Kind: Scalar}, i + 1, nil
	}

	first := lines[j]

	ind, err := indentOf(first)
	if err != nil {
		return Value{}, 0, errf(j+1, "%v", err)
	}

	ft := strings.TrimSpace(first)
	if strings.HasPrefix(ft, "#") {
		return Value{Kind: Scalar}, i + 1, nil
	}

	if ind == 0 && !isListItem(ft) {
		return Value{Kind: Scalar}, i + 1, nil
	}

	if isListItem(ft) {
		return parseNestedList(lines, j, end, ind)
	}

	return parseNestedMap(lines, j, end, ind)
}

func lineIndent(line string, lineNo int) (int, error) {
	ind, err := indentOf(line)
	if err != nil {
		return 0, errf(lineNo, "%v", err)
	}

	return ind, nil
}

type mapEntry struct {
	key, val string
}

func parseMapEntry(t string, lineNo int) (mapEntry, error) {
	mm := keyRe.FindStringSubmatch(t)
	if mm == nil {
		return mapEntry{}, errf(lineNo, "expected \"key: value\", got %q", t)
	}

	v := strings.TrimSpace(mm[2])
	if v == "" {
		return mapEntry{}, errf(lineNo, "nested structures below one level are not supported")
	}

	val, err := mapValue(v, lineNo)
	if err != nil {
		return mapEntry{}, err
	}

	return mapEntry{key: mm[1], val: val}, nil
}

func isSkippable(t string) bool {
	return t == "" || strings.HasPrefix(t, "#")
}

func isListItem(t string) bool {
	return t == "-" || strings.HasPrefix(t, "- ")
}

func parseNestedList(lines []string, j, end, ind int) (Value, int, error) {
	var items []string

	k := j
	for k < end {
		t := strings.TrimSpace(lines[k])
		if isSkippable(t) {
			k++

			continue
		}

		ki, err := lineIndent(lines[k], k+1)
		if err != nil {
			return Value{}, 0, err
		}

		stop, err := checkListLine(t, ki, ind, k+1)
		if err != nil {
			return Value{}, 0, err
		}

		if stop {
			break
		}

		item, err := listItem(t, k+1)
		if err != nil {
			return Value{}, 0, err
		}

		items = append(items, item)
		k++
	}

	return Value{Kind: List, List: items}, k, nil
}

func checkListLine(t string, ki, ind, line int) (bool, error) {
	if ki != ind {
		if ki < ind {
			return true, nil
		}

		return false, errf(line, "inconsistent list indentation")
	}

	if !isListItem(t) {
		if ind == 0 {
			return true, nil
		}

		return false, errf(line, "expected list item \"- value\"")
	}

	return false, nil
}

func listItem(t string, line int) (string, error) {
	item := strings.TrimSpace(strings.TrimPrefix(t, "-"))
	if item == "" {
		return "", errf(line, "empty list item")
	}

	return listItemValue(item, line)
}

func listItemValue(item string, line int) (string, error) {
	if item[0] == '"' || item[0] == '\'' {
		return unquote(item, line)
	}

	if idx := strings.Index(item, " #"); idx >= 0 {
		item = strings.TrimSpace(item[:idx])
	}

	if strings.Contains(item, ": ") {
		return "", errf(line, "nested maps in lists are not supported")
	}

	return item, nil
}

func parseNestedMap(lines []string, j, end, ind int) (Value, int, error) {
	m := map[string]string{}

	k := j
	for k < end {
		t := strings.TrimSpace(lines[k])
		if isSkippable(t) {
			k++

			continue
		}

		ki, err := lineIndent(lines[k], k+1)
		if err != nil {
			return Value{}, 0, err
		}

		if ki == 0 {
			break
		}

		if ki != ind {
			return Value{}, 0, errf(k+1, "inconsistent map indentation (only one nesting level is supported)")
		}

		entry, err := parseMapEntry(t, k+1)
		if err != nil {
			return Value{}, 0, err
		}

		if _, dup := m[entry.key]; dup {
			return Value{}, 0, errf(k+1, "duplicate key %q", entry.key)
		}

		m[entry.key] = entry.val
		k++
	}

	return Value{Kind: Map, Map: m}, k, nil
}

func mapValue(v string, line int) (string, error) {
	if v[0] == '"' || v[0] == '\'' {
		return unquote(v, line)
	}

	if idx := strings.Index(v, " #"); idx >= 0 {
		return strings.TrimSpace(v[:idx]), nil
	}

	return v, nil
}

func parseBlock(lines []string, i, end int, header string) (Value, int, error) {
	lineNo := i + 1
	folded := header[0] == '>'

	chomp, err := blockHeader(header, lineNo)
	if err != nil {
		return Value{}, 0, err
	}

	blk, err := blockBody(lines, i+1, end)
	if err != nil {
		return Value{}, 0, err
	}

	j := blk.next
	tb := trimTrailingEmpty(blk.body)
	body, trailing := tb.body, tb.trailing

	var s string
	if folded {
		s = foldLines(body)
	} else {
		s = strings.Join(body, "\n")
	}

	if len(body) > 0 {
		switch chomp {
		case 0:
			s += "\n"
		case '+':
			s += strings.Repeat("\n", trailing+1)
		}
	}

	return Value{Kind: Scalar, Str: s}, j, nil
}

func blockHeader(header string, lineNo int) (byte, error) {
	chomp := byte(0)

	for _, c := range []byte(header[1:]) {
		switch c {
		case '-', '+':
			chomp = c
		case ' ', '#':
		default:
			if c >= '0' && c <= '9' {
				return 0, errf(lineNo, "explicit block indentation indicators are not supported")
			}

			if c != ' ' {
				return 0, errf(lineNo, "bad block scalar header %q", header)
			}
		}

		if c == '#' {
			break
		}
	}

	return chomp, nil
}

type blockLines struct {
	body []string
	next int
}

func blockBody(lines []string, start, end int) (blockLines, error) {
	j := start

	var body []string

	ind := -1

	for j < end {
		l := lines[j]
		if strings.TrimSpace(l) == "" {
			body = append(body, "")
			j++

			continue
		}

		li, err := indentOf(l)
		if err != nil {
			return blockLines{}, errf(j+1, "%v", err)
		}

		if li == 0 {
			break
		}

		if ind < 0 {
			ind = li
		}

		if li < ind {
			return blockLines{}, errf(j+1, "block scalar line indented less than its first line")
		}

		body = append(body, l[ind:])
		j++
	}

	return blockLines{body: body, next: j}, nil
}

type trimmedBody struct {
	body     []string
	trailing int
}

func trimTrailingEmpty(body []string) trimmedBody {
	trailing := 0

	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
		trailing++
	}

	return trimmedBody{body: body, trailing: trailing}
}

func foldLines(body []string) string {
	var sb strings.Builder

	for k, l := range body {
		if k > 0 {
			prev := body[k-1]
			switch {
			case l == "":
				sb.WriteString("\n")
			case prev == "":
			case strings.HasPrefix(l, " ") || strings.HasPrefix(prev, " "):
				sb.WriteString("\n")
			default:
				sb.WriteString(" ")
			}
		}

		sb.WriteString(l)
	}

	return sb.String()
}

func unquote(s string, line int) (string, error) {
	if s[0] == '\'' {
		return unquoteSingle(s, line)
	}

	return unquoteDouble(s, line)
}

func unquoteSingle(s string, line int) (string, error) {
	var sb strings.Builder

	i := 1
	for i < len(s) {
		c := s[i]
		if c != '\'' {
			sb.WriteByte(c)

			i++

			continue
		}

		if i+1 < len(s) && s[i+1] == '\'' {
			sb.WriteByte('\'')

			i += 2

			continue
		}

		return finishQuoted(sb.String(), s[i+1:], line)
	}

	return "", errf(line, "unterminated quoted string")
}

func unquoteDouble(s string, line int) (string, error) {
	var sb strings.Builder

	i := 1
	for i < len(s) {
		c := s[i]
		switch c {
		case '"':
			return finishQuoted(sb.String(), s[i+1:], line)
		case '\\':
			b, err := unescape(s, i, line)
			if err != nil {
				return "", err
			}

			sb.WriteByte(b)

			i += 2
		default:
			sb.WriteByte(c)

			i++
		}
	}

	return "", errf(line, "unterminated quoted string")
}

func unescape(s string, i, line int) (byte, error) {
	if i+1 >= len(s) {
		return 0, errf(line, "dangling backslash in quoted string")
	}

	switch s[i+1] {
	case '"', '\\', '/':
		return s[i+1], nil
	case 'n':
		return '\n', nil
	case 't':
		return '\t', nil
	default:
		return 0, errf(line, "unsupported escape \\%c", s[i+1])
	}
}

func finishQuoted(val, tail string, line int) (string, error) {
	tail = strings.TrimSpace(tail)
	if tail != "" && !strings.HasPrefix(tail, "#") {
		return "", errf(line, "unexpected text after closing quote: %q", tail)
	}

	return val, nil
}

func parseFlowList(s string, line int) ([]string, error) {
	if !strings.HasSuffix(strings.TrimSpace(s), "]") {
		return nil, errf(line, "flow list must close with \"]\" on the same line")
	}

	inner := strings.TrimSpace(s)

	inner = strings.TrimSpace(inner[1 : len(inner)-1])
	if inner == "" {
		return nil, nil
	}

	var out []string

	for _, part := range strings.Split(inner, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errf(line, "empty item in flow list")
		}

		if part[0] == '"' || part[0] == '\'' {
			v, err := unquote(part, line)
			if err != nil {
				return nil, err
			}

			part = v
		}

		out = append(out, part)
	}

	return out, nil
}
