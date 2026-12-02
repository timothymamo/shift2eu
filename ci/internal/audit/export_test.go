package audit

// RunProblems is runProblems, for the test that holds Judge's fail-closed path for a run error that is no
// *Verdict, or one that names no problem (issue #813, item 2). It is a pure function of the error, so the
// test reads the path without a variable of the package's to replace and runs in parallel.
var RunProblems = runProblems
