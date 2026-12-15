package check

import "strings"

// verbatimScript holds a step's script to its verbatim pin (round 8 of issue
// #1016): the script's lines, its whole comment lines and blank lines dropped
// and its YAML base indentation removed (yamlread.LiteralBlock removes it),
// must equal want's lines, every other character exact, relative indentation
// included. A textual scan of bash cannot see every spelling that sets a
// variable (quote-split names, a redirection or an assignment before the
// command word, ANSI-C quoting, namerefs, ${!name}, recursive arithmetic), so
// the pin is the bound: any edit to the step needs the same edit to the pin,
// in the same change, where review sees it. The refusal names the first line
// that differs, by its line in the workflow and its line in the pinned code,
// with the text found and the text wanted, each cut short when long; first is
// the script's first line's number.
func (a *auditReader) verbatimScript(first int, path string, lines []string, want string) {
	type codeLine struct {
		num  int
		text string
	}

	var got []codeLine

	for i, line := range lines {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue
		}

		got = append(got, codeLine{num: first + i, text: line})
	}

	pinned := strings.Split(strings.TrimSuffix(want, "\n"), "\n")

	for i := 0; i < len(got) || i < len(pinned); i++ {
		switch {
		case i >= len(got):
			last := first
			if len(lines) > 0 {
				last = first + len(lines) - 1
			}

			a.r.fail("line %d: %s's script differs from its verbatim pin at its code line %d (comments and blank lines aside): it ends there, want %q: "+
				"the fuzz step's script is pinned verbatim, since no textual scan of bash sees every spelling that sets the time gate's variables, "+
				"so an edit to the step needs the same edit to the check's pin (issue #1016, ADR 0040)",
				last, path, i+1, verbatimShort(pinned[i]))

			return
		case i >= len(pinned):
			a.r.fail("line %d: %s's script differs from its verbatim pin at its code line %d (comments and blank lines aside): found %q, want the end of the script: "+
				"the fuzz step's script is pinned verbatim, since no textual scan of bash sees every spelling that sets the time gate's variables, "+
				"so an edit to the step needs the same edit to the check's pin (issue #1016, ADR 0040)",
				got[i].num, path, i+1, verbatimShort(got[i].text))

			return
		case got[i].text != pinned[i]:
			a.r.fail("line %d: %s's script differs from its verbatim pin at its code line %d (comments and blank lines aside): found %q, want %q: "+
				"the fuzz step's script is pinned verbatim, since no textual scan of bash sees every spelling that sets the time gate's variables, "+
				"so an edit to the step needs the same edit to the check's pin (issue #1016, ADR 0040)",
				got[i].num, path, i+1, verbatimShort(got[i].text), verbatimShort(pinned[i]))

			return
		}
	}
}

// auditVerbatimShown is how many bytes of a line a verbatim refusal shows.
const auditVerbatimShown = 240

// verbatimShort returns line cut to auditVerbatimShown bytes, marked when cut.
func verbatimShort(line string) string {
	if len(line) <= auditVerbatimShown {
		return line
	}

	return line[:auditVerbatimShown] + "..."
}

// auditFuzzScript is row 14's fuzz step's script, pinned verbatim (round 8 of
// issue #1016, verbatimScript): its comment lines and blank lines dropped and
// its YAML base indentation removed, every other character as the workflow
// holds it. It is the bound on the step; the textual checks of its gate, its
// records and its shape stay as defence in depth.
const auditFuzzScript = `set -euo pipefail
results="${RUNNER_TEMP}/results"
out="${results}/fuzzing"
mkdir -p "${out}/targets"
ran_any=0
git ls-files -z -- '*_test.go' | while IFS= read -r -d '' file; do
  case "/${file}" in
    */testdata/*) continue ;;
  esac
  { grep -oE '^func Fuzz[A-Z0-9_][A-Za-z0-9_]*\(f \*testing\.F\)' "${file}" || true; } | sed -e 's/^func //' -e 's/(f \*testing\.F)$//' | while IFS= read -r name; do
    printf '%s %s\n' "$(dirname "${file}")" "${name}"
  done
done | LC_ALL=C sort -u > "${out}/targets.txt"
if [ ! -s "${out}/targets.txt" ]; then
  echo "fuzzing no-fuzz-targets" >> "${results}/not-run.txt"
  echo "finished"
  exit 0
fi
image="golang:${GO_IMAGE}"
rc=0
timeout 5m docker pull "${image}" > "${out}/pull.stdout" 2> "${out}/pull.stderr" || rc=$?
echo "${rc}" > "${out}/pull.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the Go image's pull timed out after 5 minutes" >> "${results}/limits.txt"
  echo "finished"
  exit 0
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
  echo "finished"
  exit 0
fi
src="${RUNNER_TEMP}/fuzz-src"
mkdir -p "${src}"
rc=0
git archive --format=tar "${GITHUB_SHA}" | timeout 2m tar -C "${src}" -xf - 2> "${out}/tree.stderr" || rc=$?
echo "${rc}" > "${out}/tree.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the tree's extraction timed out after 2 minutes" >> "${results}/limits.txt"
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
fi
if [ "${rc}" -ne 0 ]; then
  echo "finished"
  exit 0
fi
modcache="$(go env GOMODCACHE)"
rc=0
staging="$(timeout 2m docker create "${image}")" || rc=$?
echo "${rc}" > "${out}/staging-create.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the staging container's create timed out after 2 minutes" >> "${results}/limits.txt"
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
fi
if [ "${rc}" -ne 0 ]; then
  echo "finished"
  exit 0
fi
rc=0
timeout 2m docker cp "${src}" "${staging}:/src" 2> "${out}/staging-src.stderr" || rc=$?
echo "${rc}" > "${out}/staging-src.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the tree's copy into the staging container timed out after 2 minutes" >> "${results}/limits.txt"
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
fi
if [ "${rc}" -ne 0 ]; then
  echo "finished"
  exit 0
fi
rc=0
timeout 5m docker cp "${modcache}" "${staging}:/modcache" 2> "${out}/staging-modcache.stderr" || rc=$?
echo "${rc}" > "${out}/staging-modcache.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the module cache's copy into the staging container timed out after 5 minutes" >> "${results}/limits.txt"
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
fi
if [ "${rc}" -ne 0 ]; then
  echo "finished"
  exit 0
fi
rc=0
timeout 2m docker commit "${staging}" "audit-fuzz:${GITHUB_RUN_ID}" > "${out}/staging-commit.stdout" 2> "${out}/staging-commit.stderr" || rc=$?
echo "${rc}" > "${out}/staging-commit.exit"
if [ "${rc}" -eq 124 ]; then
  echo "fuzzing timed-out" >> "${results}/not-run.txt"
  echo "fuzzing: the commit timed out after 2 minutes" >> "${results}/limits.txt"
elif [ "${rc}" -ne 0 ]; then
  echo "fuzzing tool-failed" >> "${results}/not-run.txt"
fi
if [ "${rc}" -ne 0 ]; then
  echo "finished"
  exit 0
fi
timeout 30 docker rm "${staging}" > /dev/null || true
while read -r pkg name; do
  if [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then
    echo "fuzzing: a target of an unexpected shape was not run" >> "${results}/limits.txt"
    continue
  fi
  printf '%s %s\n' "${pkg}" "${name}"
done < "${out}/targets.txt" > "${out}/shaped.txt"
fuzz_plan() {
  local run="${1:-}" n m secs offset i
  local -a targets=()
  if [[ ! "${run}" =~ ^[0-9]{1,18}$ ]]; then
    echo "fuzz_plan: the run number is no whole number" >&2
    return 1
  fi
  mapfile -t targets
  n="${#targets[@]}"
  if [ "${n}" -eq 0 ]; then
    return 0
  fi
  m="${n}"
  if [ "${m}" -gt 5 ]; then
    m=5
  fi
  secs=$((1500 / m))
  offset=$(((10#${run} % n) * 5 % n))
  i=0
  while [ "${i}" -lt "${n}" ]; do
    if [ "$(((i - offset + n) % n))" -lt "${m}" ]; then
      printf 'run %s %s\n' "${secs}" "${targets[i]}"
    else
      printf 'skip %s\n' "${targets[i]}"
    fi
    i=$((i + 1))
  done
}
rc=0
fuzz_plan "${GITHUB_RUN_NUMBER:-}" < "${out}/shaped.txt" > "${out}/plan.txt" 2> "${out}/plan.stderr" || rc=$?
echo "${rc}" > "${out}/plan.exit"
if [ "${rc}" -ne 0 ]; then
  echo "fuzzing: the plan of the shared budget failed with exit ${rc}, so no target was run" >> "${results}/limits.txt"
  : > "${out}/plan.txt"
fi
n=0
ran_targets=""
share_secs=0
gated_out=0
tool_failed=0
while read -r action secs pkg name; do
  if [ "${action}" != "run" ] && [ "${action}" != "skip" ]; then
    echo "fuzzing: a plan line of an unexpected action was not run" >> "${results}/limits.txt"
    continue
  fi
  if [ "${action}" = "skip" ]; then
    name="${pkg}"
    pkg="${secs}"
    echo "fuzzing: ${pkg} ${name} not run this run, left out by the rotation of the shared budget across more than five targets" >> "${results}/limits.txt"
    continue
  fi
  if [[ ! "${secs}" =~ ^[0-9]{1,5}$ ]] || [[ "${secs}" == 0* ]] || [[ ! "${name}" =~ ^Fuzz[A-Z0-9_][A-Za-z0-9_]*$ ]] || [[ ! "${pkg}" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ ]] || [[ "${pkg}" == *..* ]]; then
    echo "fuzzing: a plan line of an unexpected shape was not run" >> "${results}/limits.txt"
    continue
  fi
  if [ "$((SECONDS + 1 + secs + 480))" -ge 2640 ]; then
    gated_out=1
    echo "fuzzing: the step's 45 minutes ran out before ${pkg} ${name}" >> "${results}/limits.txt"
    continue
  fi
  n=$((n + 1))
  rc=0
  cid="$(timeout 2m docker create --read-only --network none --cap-drop ALL --security-opt no-new-privileges --memory 10g --pids-limit 512 --user 65534:65534 \
    --tmpfs /scratch:rw,exec,nosuid,size=4g,mode=1777 \
    --env GOFLAGS --env GOPROXY --env GOTOOLCHAIN=local --env GOMODCACHE=/modcache --env GOCACHE=/scratch/go-build \
    --env GOTMPDIR=/scratch --env TMPDIR=/scratch --env HOME=/scratch --env FUZZ_PKG="${pkg}" --env FUZZ_NAME="${name}" \
    --env FUZZ_TIME="${secs}s" \
    "audit-fuzz:${GITHUB_RUN_ID}" \
    sh -c 'cp -R /src /scratch/src && cd /scratch/src && go test -run "^$" -fuzz "^${FUZZ_NAME}\$" -fuzztime "${FUZZ_TIME}" "./${FUZZ_PKG}" >&2; rc=$?; tar -C /scratch/src -cf - "${FUZZ_PKG}/testdata/fuzz" 2> /dev/null; exit "${rc}"')" || rc=$?
  echo "${rc}" > "${out}/targets/${n}-${name}.create.exit"
  if [ "${rc}" -eq 124 ]; then
    echo "fuzzing: the create for ${pkg} ${name} timed out after 2 minutes" >> "${results}/limits.txt"
  elif [ "${rc}" -ne 0 ]; then
    echo "fuzzing: the create for ${pkg} ${name} failed with exit ${rc}" >> "${results}/limits.txt"
  fi
  if [ "${rc}" -ne 0 ]; then
    tool_failed=1
    continue
  fi
  rc=0
  t0="${SECONDS}"
  timeout -s KILL "$((secs + 120))s" docker start --attach "${cid}" > "${out}/targets/${n}-${name}.tar" 2> "${out}/targets/${n}-${name}.log" < /dev/null || rc=$?
  echo "${rc}" > "${out}/targets/${n}-${name}.exit"
  timeout 1m docker inspect --format '{{.State.StartedAt}} {{.State.OOMKilled}}' "${cid}" > "${out}/targets/${n}-${name}.state" 2>/dev/null || true
  started=""
  oom=""
  read -r started oom < "${out}/targets/${n}-${name}.state" || true
  if [ -z "${started}" ] || [ "${started}" = "0001-01-01T00:00:00Z" ]; then
    echo "fuzzing: ${pkg} ${name}: docker start failed with exit ${rc}" >> "${results}/limits.txt"
    tool_failed=1
  else
    ran_any=1
    ran_targets="${ran_targets} ${pkg} ${name} (${secs} seconds);"
    share_secs="${secs}"
    if [ "${oom}" = "true" ]; then
      echo "fuzzing: ${pkg} ${name} was killed for memory" >> "${results}/limits.txt"
    fi
  fi
  if [ "${oom}" != "true" ] && { [ "${rc}" -eq 124 ] || { [ "${rc}" -eq 137 ] && [ "$((SECONDS - t0))" -ge "$((secs + 120))" ]; }; }; then
    timeout 1m docker kill "${cid}" > /dev/null 2>&1 || true
    echo "fuzzing: ${pkg} ${name} timed out after its ${secs} seconds of fuzzing and 120 more" >> "${results}/limits.txt"
  fi
  timeout 1m docker rm -f "${cid}" > /dev/null || true
done < "${out}/plan.txt"
timeout 1m docker image rm "audit-fuzz:${GITHUB_RUN_ID}" > /dev/null || true
if [ -n "${ran_targets}" ]; then
  echo "fuzzing: the 25-minute budget was shared, ${share_secs} seconds a target (1500 / min(N, 5)), across the targets that ran:${ran_targets}" >> "${results}/limits.txt"
fi
if [ "${ran_any}" -eq 0 ]; then
  if [ "${gated_out}" -eq 1 ] && [ "${tool_failed}" -eq 0 ]; then
    echo "fuzzing timed-out" >> "${results}/not-run.txt"
  else
    echo "fuzzing tool-failed" >> "${results}/not-run.txt"
  fi
fi
echo "finished"
`
