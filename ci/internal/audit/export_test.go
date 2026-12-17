package audit

// RunProblems is runProblems, for the test that holds Judge's fail-closed path for a run error that is no
// *Verdict, or one that names no problem (issue #813, item 2). It is a pure function of the error, so the
// test reads the path without a variable of the package's to replace and runs in parallel.
var RunProblems = runProblems

// JudgeWith is judgeWith, for the test that holds the same path end to end: Judge reads the run's error
// through runProblems, so a run that returns an error which is no *Verdict fails the judgement with the
// fixed sentence, never with the error's text, and a run that returns none leaves the judgement what it is
// (issue #813, item 2). The run is the helper's parameter, so no variable of the package is replaced and the
// test runs in parallel.
var JudgeWith = judgeWith

// TokenAbsenceAtRoot is probe 5's token-absence command rendered at the root that stands in for /, the one
// literal besides the wrapper's own commands the shell gate accepts byte for byte (issue #1047). It is a
// value computed once from the package's own constants, so the gate test reads the exact literal production
// renders and no variable of the package is replaced.
var TokenAbsenceAtRoot = Targets{Root: "/"}.replace(tokenAbsenceCommand)

// WorkDir is the layout's work area, for the test that holds the shell gate's
// leaf to the path the layout and preflight name (issue #1047, reviewer 6). It
// is the layout's own constant, so the test reads the path production uses.
var WorkDir = workDir

// WrapperPath is the layout's wrapper path, for the test that holds
// shellgate.WrapperPath and the layout to one path (issue #1047, reviewer 6).
var WrapperPath = wrapperPath
