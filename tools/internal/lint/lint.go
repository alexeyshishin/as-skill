package lint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/frontmatter"
	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

var (
	scriptRefRe   = regexp.MustCompile(`scripts/[A-Za-z0-9_.-]+\.(?:sh|py)`)
	agentRefRe    = regexp.MustCompile(`\.claude/agents/([A-Za-z0-9_.-]+)\.md`)
	registerHdrRe = regexp.MustCompile(`(?m)^#\s*register:\s*\S+`)
	claudePathRe  = regexp.MustCompile(`subagent_type|AskUserQuestion|~/\.claude/rules|\.claude/rules|\.claude/agents`)
)

type Finding struct {
	Path string
	Msg  string
}

func (f Finding) String() string {
	if f.Path == "" {
		return f.Msg
	}

	return f.Path + ": " + f.Msg
}

const claudePathOK = "<!-- claude-path-ok -->"

func claudePathIssues(path, body string) []Finding {
	var out []Finding

	for i, line := range strings.Split(body, "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " \t\r"), claudePathOK) {
			continue
		}

		if m := claudePathRe.FindString(line); m != "" {
			out = append(out, Finding{path, fmt.Sprintf("line %d: Claude-only reference %q without %s", i+1, m, claudePathOK)})
		}
	}

	return out
}

func isCommitType(s string) bool {
	switch s {
	case "feat", "fix", "refactor", "perf", "docs", "test", "build", "ci", "chore", "revert":
		return true
	}

	return false
}

func bareAgentRefIssues(path, body string, stems map[string]bool) []Finding {
	var out []Finding

	seen := map[string]bool{}

	for stem := range stems {
		_, suffix, ok := strings.Cut(stem, "-")
		if !ok || suffix == "" || stems[suffix] || isCommitType(suffix) || seen[suffix] {
			continue
		}

		seen[suffix] = true
		if strings.Contains(body, "`"+suffix+"`") {
			out = append(out, Finding{path, "bare agent name `" + suffix + "`; use `" + stem + "`"})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })

	return out
}

func referenceLinkIssues(domainsDir string) []Finding {
	var out []Finding

	links, _ := filepath.Glob(filepath.Join(domainsDir, "*", "skills", "*", "references"))
	for _, refDir := range links {
		out = append(out, referenceDirIssues(refDir)...)
	}

	return out
}

func referenceDirIssues(refDir string) []Finding {
	var out []Finding

	domainDir := filepath.Dir(filepath.Dir(filepath.Dir(refDir)))

	allowed := []string{domainDir}
	for i, a := range allowed {
		if r, err := filepath.EvalSymlinks(a); err == nil {
			allowed[i] = r
		}
	}

	_ = filepath.WalkDir(refDir, func(p string, d os.DirEntry, err error) error {
		if !isSymlinkEntry(d, err) {
			return nil
		}

		resolved, rerr := filepath.EvalSymlinks(p)

		switch {
		case rerr != nil:
			out = append(out, Finding{p, "dangling symlink"})
		case !isRegularFile(resolved):
			out = append(out, Finding{p, "symlink does not resolve to a regular file"})
		case !withinAny(allowed, resolved):
			out = append(out, Finding{p, fmt.Sprintf("symlink escapes its domain (resolves to %s)", resolved)})
		}

		return nil
	})

	return out
}

func isSymlinkEntry(d os.DirEntry, err error) bool {
	return err == nil && d.Type()&os.ModeSymlink != 0
}

func isRegularFile(p string) bool {
	st, err := os.Stat(p)

	return err == nil && st.Mode().IsRegular()
}

func withinAny(roots []string, p string) bool {
	ok := false
	for _, a := range roots {
		ok = ok || fsys.Within(a, p)
	}

	return ok
}

func plainScalarIssues(path, body string) []Finding {
	if !strings.HasPrefix(body, "---\n") {
		return []Finding{{path, "missing frontmatter (file does not start with \"---\")"}}
	}

	var out []Finding

	for _, line := range strings.Split(body[4:], "\n") {
		if strings.TrimSpace(line) == "---" {
			break
		}

		if f, bad := plainScalarLine(path, line); bad {
			out = append(out, f)
		}
	}

	return out
}

func plainScalarLine(path, line string) (Finding, bool) {
	key, val, ok := strings.Cut(line, ":")
	if !ok || key == "" || strings.ContainsAny(key[:1], " \t-#") {
		return Finding{}, false
	}

	val = strings.TrimSpace(val)
	if val == "" || strings.ContainsAny(val[:1], ">|\"'[{&*!%@`") {
		return Finding{}, false
	}

	if strings.Contains(val, ": ") || strings.HasSuffix(val, ":") {
		msg := fmt.Sprintf(
			"frontmatter %q is an unquoted value containing \": \" — invalid YAML; use a \">\" block or quotes", key)

		return Finding{path, msg}, true
	}

	return Finding{}, false
}

type Result struct {
	Checked  int
	Failed   int
	Findings []Finding
}

func Harness(harnessRoot string) Result {
	domainsDir := harness.DomainsDir(harnessRoot)

	ag := collectAgents(domainsDir)
	agents := ag.names

	checked := len(ag.files)

	findings := agentFindings(ag.files, agents)

	skillMDs, _ := filepath.Glob(filepath.Join(domainsDir, "*", "skills", "*", "SKILL.md"))
	sort.Strings(skillMDs)
	checked += len(skillMDs)

	findings = append(findings, skillFindings(domainsDir, skillMDs, agents)...)
	findings = append(findings, referenceLinkIssues(domainsDir)...)

	hooks, _ := filepath.Glob(filepath.Join(domainsDir, "*", "hooks", "*.sh"))
	sort.Strings(hooks)

	hk := hookFindingsFor(hooks)
	checked += hk.checked

	findings = append(findings, hk.findings...)

	sort.Slice(findings, func(i, j int) bool { return findings[i].String() < findings[j].String() })

	failedFiles := map[string]bool{}

	for _, f := range findings {
		path, _, _ := strings.Cut(f.String(), ": ")
		failedFiles[path] = true
	}

	return Result{Checked: checked, Failed: len(failedFiles), Findings: findings}
}

type agentSet struct {
	files []string
	names map[string]bool
}

func collectAgents(domainsDir string) agentSet {
	agents := map[string]bool{}

	agentFiles, _ := filepath.Glob(filepath.Join(domainsDir, "*", "agents", "*.md"))
	for _, p := range agentFiles {
		agents[strings.TrimSuffix(filepath.Base(p), ".md")] = true
	}

	sort.Strings(agentFiles)

	return agentSet{files: agentFiles, names: agents}
}

func agentFindings(agentFiles []string, agents map[string]bool) []Finding {
	var findings []Finding

	agentNames := map[string]string{}

	for _, p := range agentFiles {
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			findings = append(findings, Finding{p, err.Error()})

			continue
		}

		findings = append(findings, plainScalarIssues(p, string(data))...)
		findings = append(findings, claudePathIssues(p, string(data))...)
		findings = append(findings, bareAgentRefIssues(p, string(data), agents)...)

		name, nameIssues := agentName(p, data)
		findings = append(findings, nameIssues...)

		if prev, dup := agentNames[name]; dup {
			findings = append(findings, Finding{p, fmt.Sprintf("agent name %q duplicates %s", name, prev)})
		} else {
			agentNames[name] = p
		}

		findings = append(findings, reservedNameFindings(p, name)...)
	}

	return findings
}

func agentName(p string, data []byte) (string, []Finding) {
	stem := strings.TrimSuffix(filepath.Base(p), ".md")
	name := stem

	var findings []Finding

	doc, err := frontmatter.Parse(data)
	if err != nil {
		return name, findings
	}

	v, ok := doc.String("name")
	if !ok {
		return name, findings
	}

	if v != stem {
		findings = append(findings, Finding{p, fmt.Sprintf("agent name %q does not match filename %q", v, stem)})
	}

	if v != "" {
		name = v
	}

	return name, findings
}

func reservedNameFindings(p, name string) []Finding {
	var findings []Finding

	for _, id := range platform.IDs() {
		pl, _ := platform.Get(id)
		for _, r := range pl.ReservedAgentNames {
			if r == name {
				findings = append(findings, Finding{p, fmt.Sprintf("agent name %q is reserved on %s", name, id)})
			}
		}
	}

	return findings
}

func skillFindings(domainsDir string, skillMDs []string, agents map[string]bool) []Finding {
	var findings []Finding

	skillDirs := map[string]string{}
	domainSet := domainNameSet(domainsDir)

	for _, path := range skillMDs {
		findings = append(findings, skillFindingsFor(path, skillDirs, domainSet, agents)...)
	}

	return findings
}

func domainNameSet(domainsDir string) map[string]bool {
	domainSet := map[string]bool{}

	if des, err := os.ReadDir(domainsDir); err == nil {
		for _, de := range des {
			if de.IsDir() {
				domainSet[de.Name()] = true
			}
		}
	}

	return domainSet
}

func skillFindingsFor(path string, skillDirs map[string]string, domainSet, agents map[string]bool) []Finding {
	skillDir := filepath.Dir(path)

	fm, err := harness.ParseSkillFrontmatter(path)
	if err != nil {
		raw, _ := os.ReadFile(filepath.Clean(path))
		if issues := plainScalarIssues(path, string(raw)); len(issues) > 0 {
			return issues
		}

		return []Finding{{path, err.Error()}}
	}

	findings := frontmatterFindings(path, skillDir, fm.Name, fm.HasName, fm.HasDescription)
	findings = append(findings, skillDirFindings(path, skillDir, skillDirs, domainSet)...)

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return append(findings, Finding{path, err.Error()})
	}

	body := string(data)
	findings = append(findings, plainScalarIssues(path, body)...)
	findings = append(findings, claudePathIssues(path, body)...)
	findings = append(findings, bareAgentRefIssues(path, body, agents)...)
	findings = append(findings, referenceIssues(path, skillDir, body, agents)...)

	return findings
}

func frontmatterFindings(path, skillDir, name string, hasName, hasDescription bool) []Finding {
	var findings []Finding

	dirName := filepath.Base(skillDir)

	if !hasName {
		findings = append(findings, Finding{path, "frontmatter missing \"name:\""})
	} else if name != dirName {
		msg := fmt.Sprintf("frontmatter name %q does not match directory name %q", name, dirName)
		findings = append(findings, Finding{path, msg})
	}

	if !hasDescription {
		findings = append(findings, Finding{path, "frontmatter missing \"description:\""})
	}

	return findings
}

func skillDirFindings(path, skillDir string, skillDirs map[string]string, domainSet map[string]bool) []Finding {
	var findings []Finding

	dirName := filepath.Base(skillDir)
	domainName := filepath.Base(filepath.Dir(filepath.Dir(skillDir)))

	if prev, dup := skillDirs[dirName]; dup {
		findings = append(findings, Finding{path, fmt.Sprintf("skill dir name %q duplicates %s", dirName, prev)})
	} else {
		skillDirs[dirName] = path
	}

	if dirName == "all" {
		msg := fmt.Sprintf("skill dir name %q is reserved (selects every domain)", dirName)
		findings = append(findings, Finding{path, msg})
	}

	if _, isDomain := domainSet[dirName]; isDomain {
		msg := fmt.Sprintf("skill dir name %q collides with a domain name (domain %s)", dirName, domainName)
		findings = append(findings, Finding{path, msg})
	}

	return findings
}

func referenceIssues(path, skillDir, body string, agents map[string]bool) []Finding {
	var findings []Finding

	seen := map[string]bool{}

	for _, ref := range scriptRefRe.FindAllString(body, -1) {
		if seen[ref] {
			continue
		}

		seen[ref] = true

		rel, _ := filepath.Rel(skillDir, filepath.Join(skillDir, ref))
		if _, err := os.Stat(filepath.Join(skillDir, rel)); err != nil {
			findings = append(findings, Finding{path, fmt.Sprintf("references %s, not found under %s", ref, skillDir)})
		}
	}

	for _, m := range agentRefRe.FindAllStringSubmatch(body, -1) {
		if seen[m[0]] {
			continue
		}

		seen[m[0]] = true
		if !agents[m[1]] {
			findings = append(findings, Finding{path, fmt.Sprintf("references %s, no domains/*/agents/%s.md", m[0], m[1])})
		}
	}

	return findings
}

type hookResult struct {
	findings []Finding
	checked  int
}

func hookFindingsFor(hooks []string) hookResult {
	var findings []Finding

	checked := 0

	for _, p := range hooks {
		if strings.HasSuffix(p, "-lib.sh") {
			continue
		}

		checked++

		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			findings = append(findings, Finding{p, err.Error()})

			continue
		}

		if !registerHdrRe.Match(data) {
			findings = append(findings, Finding{p, "missing \"# register: <Event>\" header"})
		}
	}

	return hookResult{findings: findings, checked: checked}
}
