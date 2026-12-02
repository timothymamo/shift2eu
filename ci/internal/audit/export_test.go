package audit

// JudgeWithRun calls Judge with judgeRun replaced by run, for test builds alone: the black-box tests reach
// the judgement's fail-closed path for a run error that is no *Verdict through it, which no transcript
// draws today (issue #813, item 2). judgeRun is a variable of judge.go's for this; production never assigns
// it, so every run of the audit judges the transcript as before. The test that calls this is not parallel:
// the variable is the package's, for the call's duration alone.
func JudgeWithRun(j Judgement, run func(Judgement) error) error {
	saved := judgeRun
	judgeRun = run
	defer func() { judgeRun = saved }()

	return Judge(j)
}
