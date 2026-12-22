package hookcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type member struct {
	key string
	val json.RawMessage
}

type object []member

func parseObject(raw []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))

	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}

	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("not a JSON object")
	}

	var obj object

	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}

		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, err
		}

		key, ok := keyTok.(string)
		if !ok {
			return nil, errors.New("object key is not a string")
		}

		obj = append(obj, member{key: key, val: val})
	}

	if _, err := dec.Token(); err != nil {
		return nil, err
	}

	return obj, nil
}

func (o object) index(key string) int {
	for i, m := range o {
		if m.key == key {
			return i
		}
	}

	return -1
}

func (o object) marshal() []byte {
	var b bytes.Buffer
	b.WriteByte('{')

	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}

		b.Write(quote(m.key))
		b.WriteByte(':')
		b.Write(m.val)
	}

	b.WriteByte('}')

	return b.Bytes()
}

func quote(s string) []byte {
	var b bytes.Buffer

	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)

	return bytes.TrimRight(b.Bytes(), "\n")
}

func parseArray(raw []byte) ([]json.RawMessage, error) {
	var a []json.RawMessage

	err := json.Unmarshal(raw, &a)

	return a, err
}

func marshalArray(a []json.RawMessage) []byte {
	return append(append([]byte{'['}, bytes.Join(rawSlices(a), []byte{','})...), ']')
}

func rawSlices(a []json.RawMessage) [][]byte {
	out := make([][]byte, len(a))
	for i, r := range a {
		out[i] = r
	}

	return out
}

type Unregistered struct {
	Event string
	Hook  string
}

func RemoveRegistrations(
	data []byte, projectRoot string, names map[string]bool, p platform.ID,
) ([]byte, []Unregistered, error) {
	dirRel, flat := hookDirRel(p), p == platform.Cursor

	if !json.Valid(data) {
		return nil, nil, errors.New("not valid JSON")
	}

	top, err := parseObject(data)
	if err != nil {
		return nil, nil, err
	}

	hi := top.index("hooks")
	if hi < 0 {
		return data, nil, nil
	}

	events, ok := parseObjectOK(top[hi].val)
	if !ok {
		return data, nil, nil
	}

	keptEvents, removed := filterEvents(events, projectRoot, names, dirRel, flat)
	if len(removed) == 0 {
		return data, nil, nil
	}

	if len(keptEvents) == 0 {
		top = append(top[:hi:hi], top[hi+1:]...)
	} else {
		top[hi].val = keptEvents.marshal()
	}

	out, err := indentDoc(top)
	if err != nil {
		return nil, nil, err
	}

	return out, removed, nil
}

func parseObjectOK(raw []byte) (object, bool) {
	obj, err := parseObject(raw)

	return obj, err == nil
}

type filterOutcome struct {
	raw     json.RawMessage
	drop    bool
	removed []Unregistered
}

func filterEvents(
	events object, projectRoot string, names map[string]bool, dirRel string, flat bool,
) (object, []Unregistered) {
	var removed []Unregistered

	keptEvents := make(object, 0, len(events))
	for _, ev := range events {
		f := filterEvent(ev.key, ev.val, projectRoot, names, dirRel, flat)
		removed = append(removed, f.removed...)

		if f.drop {
			continue
		}

		keptEvents = append(keptEvents, member{key: ev.key, val: f.raw})
	}

	return keptEvents, removed
}

func filterEvent(
	event string, raw json.RawMessage, projectRoot string, names map[string]bool, dirRel string, flat bool,
) filterOutcome {
	entries, err := parseArray(raw)
	if err != nil {
		return filterOutcome{raw: raw}
	}

	var (
		removed []Unregistered
		kept    []json.RawMessage
	)

	for _, entry := range entries {
		var f filterOutcome
		if flat {
			f = filterFlatEntry(event, entry, projectRoot, names, dirRel)
		} else {
			f = filterEntry(event, entry, projectRoot, names, dirRel)
		}

		removed = append(removed, f.removed...)
		if !f.drop {
			kept = append(kept, f.raw)
		}
	}

	if len(removed) == 0 {
		return filterOutcome{raw: raw}
	}

	if len(kept) == 0 {
		return filterOutcome{drop: true, removed: removed}
	}

	return filterOutcome{raw: marshalArray(kept), removed: removed}
}

func filterEntry(
	event string, raw json.RawMessage, projectRoot string, names map[string]bool, dirRel string,
) filterOutcome {
	obj, err := parseObject(raw)
	if err != nil {
		return filterOutcome{raw: raw}
	}

	hi := obj.index("hooks")
	if hi < 0 {
		return filterOutcome{raw: raw}
	}

	handlers, err := parseArray(obj[hi].val)
	if err != nil {
		return filterOutcome{raw: raw}
	}

	kept, removed := filterHandlers(event, handlers, projectRoot, names, dirRel)
	if len(removed) == 0 {
		return filterOutcome{raw: raw}
	}

	if len(kept) == 0 {
		return filterOutcome{drop: true, removed: removed}
	}

	obj[hi].val = marshalArray(kept)

	return filterOutcome{raw: obj.marshal(), removed: removed}
}

func filterHandlers(
	event string, handlers []json.RawMessage, projectRoot string, names map[string]bool, dirRel string,
) ([]json.RawMessage, []Unregistered) {
	var (
		removed []Unregistered
		kept    []json.RawMessage
	)

	for _, h := range handlers {
		if name, ok := ownedHookIn(h, projectRoot, names, dirRel); ok {
			removed = append(removed, Unregistered{Event: event, Hook: name})

			continue
		}

		kept = append(kept, h)
	}

	return kept, removed
}

func filterFlatEntry(
	event string, raw json.RawMessage, projectRoot string, names map[string]bool, dirRel string,
) filterOutcome {
	if name, ok := ownedHookIn(raw, projectRoot, names, dirRel); ok {
		return filterOutcome{drop: true, removed: []Unregistered{{Event: event, Hook: name}}}
	}

	return filterOutcome{raw: raw}
}

func hookDirRel(p platform.ID) string {
	spec, ok := platform.Get(p)
	if !ok || spec.Hooks.Dir == "" {
		return claudeHooksDir()
	}

	return spec.Hooks.Dir
}

func claudeHooksDir() string {
	spec, _ := platform.Get(platform.Claude)

	return spec.Hooks.Dir
}

func ownedHookIn(handler json.RawMessage, projectRoot string, names map[string]bool, dirRel string) (string, bool) {
	var h struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(handler, &h) != nil || h.Command == "" {
		return "", false
	}

	cmd := strings.ReplaceAll(h.Command, `"`, "")

	cmd = strings.ReplaceAll(cmd, "${CLAUDE_PROJECT_DIR}", "$CLAUDE_PROJECT_DIR")
	for _, prefix := range []string{
		"$CLAUDE_PROJECT_DIR/" + dirRel + "/",
		filepath.ToSlash(filepath.Join(projectRoot, dirRel)) + "/",
		"./" + dirRel + "/",
		dirRel + "/",
	} {
		if name, ok := strings.CutPrefix(cmd, prefix); ok && names[name] {
			return name, true
		}
	}

	return "", false
}

type HookReg struct {
	Name, Event, Matcher string
}

func HookTargets(path string, p platform.ID) bool {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return true
	}

	for _, line := range strings.Split(string(data), "\n") {
		rest, found := strings.CutPrefix(line, "# platforms: ")
		if !found {
			continue
		}

		for _, f := range strings.FieldsFunc(rest, func(r rune) bool { return r == ',' || r == ' ' }) {
			if f == string(p) {
				return true
			}
		}

		return false
	}

	return true
}

func ReadRegisterHeader(path string) (HookReg, bool) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return HookReg{}, false
	}

	for _, line := range strings.Split(string(data), "\n") {
		rest, found := strings.CutPrefix(line, "# register: ")
		if !found {
			continue
		}

		f := strings.Fields(rest)
		if len(f) == 0 {
			return HookReg{}, false
		}

		matcher := ""
		if len(f) > 1 {
			matcher = f[1]
		}

		return HookReg{Event: f[0], Matcher: matcher}, true
	}

	return HookReg{}, false
}

func hookCommand(p platform.ID, name string) string {
	if p == platform.Claude {
		return `"$CLAUDE_PROJECT_DIR"/` + hookDirRel(p) + "/" + name
	}

	return "./" + hookDirRel(p) + "/" + name
}

func commandsOf(entry json.RawMessage) []string {
	obj, err := parseObject(entry)
	if err != nil {
		return nil
	}

	var out []string

	if i := obj.index("command"); i >= 0 {
		var c string
		if json.Unmarshal(obj[i].val, &c) == nil {
			out = append(out, c)
		}
	}

	if i := obj.index("hooks"); i >= 0 {
		hs, err := parseArray(obj[i].val)
		if err == nil {
			for _, h := range hs {
				out = append(out, commandsOf(h)...)
			}
		}
	}

	return out
}

func isRegistered(arr []json.RawMessage, dirRel, name string) bool {
	needle := "/" + dirRel + "/" + name

	for _, e := range arr {
		for _, c := range commandsOf(e) {
			if strings.Contains(c, needle) {
				return true
			}
		}
	}

	return false
}

type RegResult struct {
	HookReg
	Added bool
}

func AddRegistrations(data []byte, p platform.ID, regs []HookReg, also []byte) ([]byte, []RegResult, error) {
	spec, ok := platform.Get(p)
	if !ok || spec.Hooks.Schema == platform.HooksNone {
		return nil, nil, fmt.Errorf("hooks unsupported on %s", p)
	}

	data, err := normalizeDoc(data)
	if err != nil {
		return nil, nil, err
	}

	top, err := parseObject(data)
	if err != nil {
		return nil, nil, err
	}

	hi := top.index("hooks")

	events, err := loadEvents(top, hi)
	if err != nil {
		return nil, nil, err
	}

	results, changed, err := addAllRegistrations(&events, spec, p, regs, loadAlso(also))
	if err != nil {
		return nil, nil, err
	}

	if !changed {
		return data, results, nil
	}

	top = attachEvents(top, hi, events, spec.Hooks.Schema == platform.HooksCursor)

	out, err := indentDoc(top)
	if err != nil {
		return nil, nil, err
	}

	return out, results, nil
}

func addAllRegistrations(
	events *object, spec platform.Platform, p platform.ID, regs []HookReg, alsoTop object,
) ([]RegResult, bool, error) {
	dirRel := hookDirRel(p)

	var results []RegResult

	changed := false

	for _, r := range regs {
		res, regChanged, addErr := addRegistration(events, spec, p, dirRel, r, alsoTop)
		if addErr != nil {
			return nil, false, addErr
		}

		if regChanged {
			changed = true
		}

		results = append(results, res)
	}

	return results, changed, nil
}

func addRegistration(
	events *object, spec platform.Platform, p platform.ID, dirRel string, r HookReg, alsoTop object,
) (RegResult, bool, error) {
	mapped := []string{r.Event}
	if len(spec.Hooks.EventMap) > 0 {
		mapped = spec.Hooks.EventMap[r.Event]
	}

	if len(mapped) == 0 {
		return RegResult{}, false, fmt.Errorf("event %s of %s has no mapping on %s", r.Event, r.Name, p)
	}

	added, changed := false, false

	for _, ev := range mapped {
		evAdded, err := addEvent(events, ev, spec, p, dirRel, r, alsoTop)
		if err != nil {
			return RegResult{}, false, err
		}

		if evAdded {
			added, changed = true, true
		}
	}

	return RegResult{HookReg: r, Added: added}, changed, nil
}

func addEvent(
	events *object, ev string, spec platform.Platform, p platform.ID, dirRel string, r HookReg, alsoTop object,
) (bool, error) {
	var arr []json.RawMessage

	ei := events.index(ev)
	if ei >= 0 {
		var err error

		arr, err = parseArray((*events)[ei].val)
		if err != nil {
			return false, fmt.Errorf("unexpected shape of .hooks.%s", ev)
		}
	}

	if isRegistered(arr, dirRel, r.Name) {
		return false, nil
	}

	if registeredInAlso(alsoTop, ev, dirRel, r.Name) {
		return false, nil
	}

	arr = append(arr, json.RawMessage(hookEntry(spec, p, ev, r)))
	if ei >= 0 {
		(*events)[ei].val = marshalArray(arr)
	} else {
		*events = append(*events, member{key: ev, val: marshalArray(arr)})
	}

	return true, nil
}

func registeredInAlso(alsoTop object, ev, dirRel, name string) bool {
	hj := alsoTop.index("hooks")
	if hj < 0 {
		return false
	}

	oe, err := parseObject(alsoTop[hj].val)
	if err != nil {
		return false
	}

	li := oe.index(ev)
	if li < 0 {
		return false
	}

	la, err := parseArray(oe[li].val)

	return err == nil && isRegistered(la, dirRel, name)
}

func hookEntry(spec platform.Platform, p platform.ID, ev string, r HookReg) string {
	cmd := quote(hookCommand(p, r.Name))

	if spec.Hooks.Schema == platform.HooksCursor {
		extra := ""
		if ev == "stop" {
			extra = `,"loop_limit":2`
		}

		return `{"command":` + string(cmd) + extra + `}`
	}

	m := ""
	if r.Matcher != "" && p == platform.Claude {
		m = `"matcher":` + string(quote(r.Matcher)) + `,`
	}

	return `{` + m + `"hooks":[{"type":"command","command":` + string(cmd) + `}]}`
}

func HookFiles(dir string, names []string, p platform.ID) ([]HookReg, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", dir, err)
	}

	want := wantedHooks(names)

	scan := collectHookRegs(entries, want, dir, p)

	for n := range want {
		if !scan.found[n] {
			return nil, fmt.Errorf("hook %q not found in %s", n, dir)
		}
	}

	return scan.regs, nil
}

func wantedHooks(names []string) map[string]bool {
	want := map[string]bool{}

	for _, n := range names {
		if n == "all" {
			return nil
		}

		if !strings.HasSuffix(n, ".sh") {
			n += ".sh"
		}

		want[n] = true
	}

	return want
}

type hookScan struct {
	regs  []HookReg
	found map[string]bool
}

func collectHookRegs(
	entries []os.DirEntry, want map[string]bool, dir string, p platform.ID,
) hookScan {
	var regs []HookReg

	found := map[string]bool{}

	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".sh") || (want != nil && !want[n]) {
			continue
		}

		found[n] = true
		if !HookTargets(filepath.Join(dir, n), p) {
			continue
		}

		header, ok := ReadRegisterHeader(filepath.Join(dir, n))
		if !ok {
			continue
		}

		regs = append(regs, HookReg{Name: n, Event: header.Event, Matcher: header.Matcher})
	}

	return hookScan{regs: regs, found: found}
}

func attachEvents(top object, hi int, events object, cursor bool) object {
	if hi >= 0 {
		top[hi].val = events.marshal()
	} else {
		top = append(top, member{key: "hooks", val: events.marshal()})
	}

	if cursor && top.index("version") < 0 {
		top = append(object{{key: "version", val: json.RawMessage("1")}}, top...)
	}

	return top
}

func indentDoc(top object) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, top.marshal(), "", "  "); err != nil {
		return nil, err
	}

	out.WriteByte('\n')

	return out.Bytes(), nil
}

func loadEvents(top object, hi int) (object, error) {
	if hi < 0 {
		return object{}, nil
	}

	events, err := parseObject(top[hi].val)
	if err != nil {
		return nil, errors.New("unexpected shape of .hooks")
	}

	return events, nil
}

func loadAlso(also []byte) object {
	if len(also) > 0 && json.Valid(also) {
		alsoTop, _ := parseObject(also)

		return alsoTop
	}

	return nil
}

func normalizeDoc(data []byte) ([]byte, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return []byte("{}"), nil
	}

	if !json.Valid(data) {
		return nil, errors.New("not valid JSON")
	}

	return data, nil
}
