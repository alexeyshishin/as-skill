package install

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

const claudeHomeVar = "CLAUDE_HOME"

var varPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func (in *Installer) resolveTarget(m *harness.Manifest, kind lockfile.Kind) (string, error) {
	if raw, ok := m.Targets[string(kind)]; ok {
		return expandTarget(raw, in.ProjectRoot)
	}

	return filepath.Join(in.ProjectRoot, platform.ClaudeHome, string(kind)), nil
}

func expandTarget(raw, projectRoot string) (string, error) {
	var missing string

	out := varPattern.ReplaceAllStringFunc(raw, func(tok string) string {
		name := varPattern.FindStringSubmatch(tok)[1]
		if name == claudeHomeVar {
			return filepath.Join(projectRoot, platform.ClaudeHome)
		}

		v, ok := os.LookupEnv(name)
		if !ok || v == "" {
			missing = name

			return ""
		}

		return v
	})
	if missing != "" {
		return "", fmt.Errorf("target %q references $%s, which is not set", raw, missing)
	}

	return filepath.Clean(out), nil
}
