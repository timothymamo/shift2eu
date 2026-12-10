# make gate-check on a public repository: strict. It runs agents-host's protect-main-check.sh, rendered for this
# project, which reads GitHub through gh as the maintainer (the agents App's token cannot read the rulesets'
# bypass list), so the maintainer runs it on the Mac, in a clone of this repository, never an agent.
GATE_CHECK ?= $(HOME)/.local/share/agents-host/shift2eu/rendered/scripts/protect-main-check.sh

.PHONY: gate-check
gate-check: ## Check that Protect main and CODEOWNERS on main require the maintainer's approval (fails on any gap; the maintainer, on the Mac)
	@[ -x "$(GATE_CHECK)" ] || { echo "gate-check: $(GATE_CHECK) is missing: render agents-host's scripts for shift2eu (make -C ~/agents-host/host REPO=shift2eu render)" >&2; exit 2; }
	@"$(GATE_CHECK)"
