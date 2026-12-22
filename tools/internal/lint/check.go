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
)

type CheckResult struct {
	Domains  int
	Skills   int
	Presets  int
	Findings []Finding
}

func Check(harnessRoot string) (CheckResult, error) {
	domainsDir := harness.DomainsDir(harnessRoot)

	domainNames, failures, err := checkManifests(domainsDir)
	if err != nil {
		return CheckResult{}, err
	}

	var skillMDs []string

	for _, name := range domainNames {
		matches, _ := filepath.Glob(filepath.Join(domainsDir, name, "skills", "*", "SKILL.md"))
		skillMDs = append(skillMDs, matches...)
	}

	sort.Strings(skillMDs)

	for _, path := range skillMDs {
		for _, msg := range checkSkillSpec(path) {
			failures = append(failures, Finding{path, msg})
		}
	}

	failures = append(failures, Harness(harnessRoot).Findings...)

	presets := checkPresets(harnessRoot)
	failures = append(failures, presets.findings...)

	return CheckResult{
		Domains: len(domainNames), Skills: len(skillMDs), Presets: presets.count, Findings: dedupe(failures),
	}, nil
}

func checkManifests(domainsDir string) ([]string, []Finding, error) {
	var failures []Finding

	domainEntries, err := os.ReadDir(domainsDir)
	if err != nil {
		return nil, nil, fmt.Errorf("reading %s: %w", domainsDir, err)
	}

	var domainNames []string

	for _, de := range domainEntries {
		if !de.IsDir() {
			continue
		}

		domainNames = append(domainNames, de.Name())

		failures = append(failures, checkManifest(domainsDir, de.Name())...)
	}

	sort.Strings(domainNames)

	return domainNames, failures, nil
}

func checkManifest(domainsDir, name string) []Finding {
	manifestPath := filepath.Join(domainsDir, name, "manifest.yaml")
	if !fsys.FileExists(manifestPath) {
		return []Finding{{manifestPath, "missing manifest.yaml"}}
	}

	m, err := harness.ParseManifest(manifestPath)
	if err != nil {
		return []Finding{{Msg: err.Error()}}
	}

	if strings.TrimSpace(m.Description) == "" {
		return []Finding{{manifestPath, "missing top-level \"description:\""}}
	}

	return nil
}

func dedupe(in []Finding) []Finding {
	seen := map[Finding]bool{}

	var out []Finding

	for _, f := range in {
		if seen[f] {
			continue
		}

		seen[f] = true
		out = append(out, f)
	}

	return out
}

var skillNameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func skillAllowedKey(k string) bool {
	switch k {
	case "name", "description", "license", "compatibility", "metadata", "allowed-tools", "argument-hint":
		return true
	}

	return false
}

const (
	maxSkillNameLen = 64
	maxSkillDescLen = 1024
)

func checkSkillSpec(path string) []string {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return []string{err.Error()}
	}

	doc, err := frontmatter.Parse(data)
	if err != nil {
		return []string{err.Error()}
	}

	out := unknownKeyIssues(doc)
	out = append(out, nameIssues(doc, filepath.Base(filepath.Dir(path)))...)
	out = append(out, descriptionIssues(doc)...)

	if v, ok := doc.Fields["allowed-tools"]; ok && v.Kind != frontmatter.Scalar {
		out = append(out, fmt.Sprintf("line %d: allowed-tools must be a string (comma-separated), not a list or map", v.Line))
	}

	if v, ok := doc.Fields["metadata"]; ok && v.Kind != frontmatter.Map {
		out = append(out, fmt.Sprintf("line %d: metadata must be a map of string values", v.Line))
	}

	return out
}

func unknownKeyIssues(doc *frontmatter.Doc) []string {
	var out []string

	for _, k := range doc.Keys {
		if !skillAllowedKey(k) {
			msg := "line %d: frontmatter key %q is not in the Agent Skills spec " +
				"(allowed: name, description, license, compatibility, metadata, allowed-tools, argument-hint)"
			out = append(out, fmt.Sprintf(msg, doc.Fields[k].Line, k))
		}
	}

	return out
}

func nameIssues(doc *frontmatter.Doc, dirName string) []string {
	name, hasName := doc.String("name")

	name = strings.TrimSpace(name)
	switch {
	case !hasName || name == "":
		return []string{"frontmatter missing \"name:\""}
	case name != dirName:
		return []string{fmt.Sprintf("frontmatter name %q does not match directory name %q", name, dirName)}
	case !skillNameRe.MatchString(name):
		return []string{fmt.Sprintf("name %q must match [a-z0-9-] without leading, trailing or double hyphens", name)}
	case len(name) > maxSkillNameLen:
		return []string{fmt.Sprintf("name is %d characters, max %d", len(name), maxSkillNameLen)}
	}

	return nil
}

func descriptionIssues(doc *frontmatter.Doc) []string {
	desc, hasDesc := doc.String("description")

	desc = strings.TrimSpace(desc)
	if !hasDesc || desc == "" {
		return []string{"frontmatter missing \"description:\""}
	}

	if n := len([]rune(desc)); n > maxSkillDescLen {
		return []string{fmt.Sprintf("description is %d characters, max %d", n, maxSkillDescLen)}
	}

	return nil
}
