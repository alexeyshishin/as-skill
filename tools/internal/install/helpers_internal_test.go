package install

import (
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
)

func (in *Installer) InstallDomain(reg *harness.Registry, name string, strict bool) error {
	return in.InstallAll(reg, []DomainReq{{Name: name, Strict: strict}}, nil)
}

func (in *Installer) InstallSkill(reg *harness.Registry, name string) error {
	return in.InstallAll(reg, nil, []string{name})
}

func (in *Installer) removeNamed(reg *harness.Registry, name string) error {
	targets, err := ResolveRemoveTargets(in.Lock, in.ProjectRoot, []string{name})
	if err != nil {
		return err
	}

	plan, err := in.RemovePlan(reg, targets)
	if err != nil {
		return err
	}

	if err := plan.Validate(); err != nil {
		return err
	}

	if err := in.Apply(plan); err != nil {
		return err
	}

	return plan.Problems()
}

func (in *Installer) UninstallDomain(reg *harness.Registry, name string) error {
	return in.removeNamed(reg, name)
}

func (in *Installer) UninstallSkill(reg *harness.Registry, name string) error {
	return in.removeNamed(reg, name)
}
