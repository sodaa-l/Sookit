// Package proc starts external tools without console windows, streams their
// merged output line by line, and controls the whole process tree: recursive
// termination with taskkill /T /F plus suspend/resume through ntdll, matching
// what the Python build did for pause, resume and cancel. Commands that launch
// a GUI program (Command.ShowWindow) keep that program's window visible.
package proc
