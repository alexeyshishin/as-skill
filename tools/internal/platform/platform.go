package platform

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

type ID string

const (
	Claude   ID = "claude"
	Codex    ID = "codex"
	Cursor   ID = "cursor"
	OpenCode ID = "opencode"
)

type AgentFormat string

const (
	AgentClaudeLink AgentFormat = "claude-link"
	AgentCodexTOML  AgentFormat = "codex-toml"
	AgentCursorMD   AgentFormat = "cursor-md"
	AgentOpenCodeMD AgentFormat = "opencode-md"
)

type RulesMode string

const (
	RulesDirMD         RulesMode = "dir-md"
	RulesDirMDC        RulesMode = "dir-mdc"
	RulesAgentsMDBlock RulesMode = "agents-md-block"
)

type HookSchema string

const (
	HooksClaudeSettings HookSchema = "claude-settings"
	HooksCodex          HookSchema = "codex-hooks"
	HooksCursor         HookSchema = "cursor-hooks"
	HooksNone           HookSchema = "none"
)

type AgentSpec struct {
	Dir    string
	Ext    string
	Format AgentFormat
}

type RulesSpec struct {
	Mode RulesMode
	Dir  string
}

type HookSpec struct {
	Dir        string
	ConfigFile string
	Schema     HookSchema
	EventMap   map[string][]string
}

type Platform struct {
	ID                 ID
	SkillDirsRead      []string
	Agents             AgentSpec
	Rules              RulesSpec
	Hooks              HookSpec
	InstructionFile    string
	Verified           map[string]string
	ReservedAgentNames []string
}

const verifiedDate = "2026-10-27"

const codexVerifiedDate = "2026-11-17"

const minSharedLocations = 2

func platformOrder() []ID {
	return []ID{Claude, Codex, Cursor, OpenCode}
}

func platformTable() map[ID]Platform {
	return map[ID]Platform{
		Claude:   claudePlatform(),
		Codex:    codexPlatform(),
		Cursor:   cursorPlatform(),
		OpenCode: opencodePlatform(),
	}
}

func claudePlatform() Platform {
	return Platform{
		ID:            Claude,
		SkillDirsRead: []string{ClaudeSkillsLoc},
		Agents:        AgentSpec{Dir: ".claude/agents", Ext: ".md", Format: AgentClaudeLink},
		Rules:         RulesSpec{Mode: RulesDirMD, Dir: ".claude/rules"},
		Hooks: HookSpec{
			Dir:        ".claude/hooks",
			ConfigFile: ".claude/settings.json",
			Schema:     HooksClaudeSettings,
			EventMap:   map[string][]string{},
		},
		InstructionFile: "CLAUDE.md",
		Verified: map[string]string{
			"skills": verifiedDate, "agents": verifiedDate, "rules": verifiedDate, "hooks": verifiedDate,
		},
	}
}

func codexPlatform() Platform {
	return Platform{
		ID:            Codex,
		SkillDirsRead: []string{".agents/skills"},
		Agents:        AgentSpec{Dir: ".codex/agents", Ext: ".toml", Format: AgentCodexTOML},
		Rules:         RulesSpec{Mode: RulesAgentsMDBlock, Dir: ".agents/rules"},
		Hooks: HookSpec{
			Dir:        ".codex/hooks",
			ConfigFile: ".codex/hooks.json",
			Schema:     HooksCodex,
			EventMap: map[string][]string{
				"Stop":         {"Stop"},
				"SessionStart": {"SessionStart"},
				"SessionEnd":   {"SessionEnd"},
				"PostToolUse":  {"PostToolUse"},
			},
		},
		InstructionFile: "AGENTS.md",
		Verified: map[string]string{
			"skills": codexVerifiedDate, "agents": codexVerifiedDate, "rules": codexVerifiedDate, "hooks": codexVerifiedDate,
		},
		ReservedAgentNames: []string{"default", "worker", "explorer"},
	}
}

func cursorPlatform() Platform {
	return Platform{
		ID:            Cursor,
		SkillDirsRead: []string{".agents/skills", ".cursor/skills", ClaudeSkillsLoc, ".codex/skills"},
		Agents:        AgentSpec{Dir: ".cursor/agents", Ext: ".md", Format: AgentCursorMD},
		Rules:         RulesSpec{Mode: RulesDirMDC, Dir: ".cursor/rules"},
		Hooks: HookSpec{
			Dir:        ".cursor/hooks",
			ConfigFile: ".cursor/hooks.json",
			Schema:     HooksCursor,
			EventMap: map[string][]string{
				"Stop":         {"stop"},
				"SessionStart": {"sessionStart"},
				"SessionEnd":   {"sessionEnd"},
				"PostToolUse":  {"afterFileEdit", "afterShellExecution"},
			},
		},
		InstructionFile: "AGENTS.md",
		Verified:        map[string]string{"skills": "", "agents": "", "rules": "", "hooks": ""},
	}
}

func opencodePlatform() Platform {
	return Platform{
		ID:            OpenCode,
		SkillDirsRead: []string{".opencode/skills", ClaudeSkillsLoc, ".agents/skills"},
		Agents:        AgentSpec{Dir: ".opencode/agents", Ext: ".md", Format: AgentOpenCodeMD},
		Rules:         RulesSpec{Mode: RulesAgentsMDBlock, Dir: ".agents/rules"},
		Hooks: HookSpec{
			Schema:   HooksNone,
			EventMap: map[string][]string{},
		},
		InstructionFile:    "AGENTS.md",
		Verified:           map[string]string{"skills": "", "agents": "", "rules": "", "hooks": ""},
		ReservedAgentNames: []string{"build", "plan", "general", "explore"},
	}
}

func IDs() []ID {
	return append([]ID(nil), platformOrder()...)
}

func Get(id ID) (Platform, bool) {
	p, ok := platformTable()[id]

	return p, ok
}

func ValidList() string {
	s := make([]string, len(platformOrder()))
	for i, id := range platformOrder() {
		s[i] = string(id)
	}

	return strings.Join(s, ", ")
}

func ParsePlatforms(vals []string) ([]ID, error) {
	seen := map[ID]bool{}

	for _, v := range vals {
		for _, tok := range strings.Split(v, ",") {
			if err := markToken(seen, tok); err != nil {
				return nil, err
			}
		}
	}

	if len(seen) == 0 {
		return []ID{Claude}, nil
	}

	var out []ID

	for _, id := range platformOrder() {
		if seen[id] {
			out = append(out, id)
		}
	}

	return out, nil
}

func markToken(seen map[ID]bool, raw string) error {
	tok := strings.ToLower(strings.TrimSpace(raw))
	if tok == "" {
		return nil
	}

	if tok == "all" {
		for _, id := range platformOrder() {
			seen[id] = true
		}

		return nil
	}

	id := ID(tok)
	if _, ok := platformTable()[id]; !ok {
		return fmt.Errorf("unknown platform %q (valid: %s, all)", tok, ValidList())
	}

	seen[id] = true

	return nil
}

func SkillLocations(ids []ID) (map[string][]ID, []ID) {
	locs := map[string][]ID{}
	if len(ids) == 0 {
		return locs, nil
	}

	placeSkills(locs, ids)

	return locs, sharedSkillOwners(ids, locs)
}

func placeSkills(locs map[string][]ID, ids []ID) {
	hasClaude := slices.Contains(ids, Claude)

	for _, id := range platformOrder() {
		if !slices.Contains(ids, id) {
			continue
		}

		switch id {
		case Claude:
			locs[ClaudeSkillsLoc] = append(locs[ClaudeSkillsLoc], id)
		case Codex:
			locs[".agents/skills"] = append(locs[".agents/skills"], id)
		case Cursor, OpenCode:
			if hasClaude {
				locs[ClaudeSkillsLoc] = append(locs[ClaudeSkillsLoc], id)
			} else {
				locs[".agents/skills"] = append(locs[".agents/skills"], id)
			}
		}
	}
}

func sharedSkillOwners(ids []ID, locs map[string][]ID) []ID {
	var dup []ID

	for _, id := range []ID{Cursor, OpenCode} {
		if !slices.Contains(ids, id) {
			continue
		}

		n := 0

		for loc := range locs {
			for _, d := range platformTable()[id].SkillDirsRead {
				if d == loc {
					n++

					break
				}
			}
		}

		if n >= minSharedLocations {
			dup = append(dup, id)
		}
	}

	sort.Slice(dup, func(i, j int) bool { return dup[i] < dup[j] })

	return dup
}
