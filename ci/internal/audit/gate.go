package audit

import "github.com/timothymamo/shift2eu/ci/internal/shellgate"

// GateInputCap is the most bytes of hook input the shell gate accepts:
// shellgate.InputCap.
const GateInputCap = shellgate.InputCap

// Gate is the shell gate's decision over one PreToolUse hook input:
// shellgate.Allows, the pure leaf ci/auditgate runs (issue #1047, auditor
// L1). The library names it so its tests hold the gate against the token-
// absence literal the plan renders at /, from the same template.
func Gate(input []byte) bool {
	return shellgate.Allows(input)
}
