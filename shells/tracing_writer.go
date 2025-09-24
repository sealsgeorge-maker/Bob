package shells

import (
	"gitlab.com/gitlab-org/gitlab-runner/common"
)

// TracingShellWriter wraps a ShellWriter to capture all script output
type TracingShellWriter struct {
	ShellWriter
	capturedScript string
}

// NewTracingShellWriter creates a new tracing wrapper around the provided ShellWriter
func NewTracingShellWriter(writer ShellWriter) *TracingShellWriter {
	return &TracingShellWriter{
		ShellWriter: writer,
	}
}

// GetCapturedScript returns the captured script content
func (t *TracingShellWriter) GetCapturedScript() string {
	return t.capturedScript
}

// EnvVariableKey delegates to wrapped writer
func (t *TracingShellWriter) EnvVariableKey(name string) string {
	return t.ShellWriter.EnvVariableKey(name)
}

// Variable delegates to wrapped writer
func (t *TracingShellWriter) Variable(variable common.JobVariable) {
	t.ShellWriter.Variable(variable)
}

// DotEnvVariables delegates to wrapped writer
func (t *TracingShellWriter) DotEnvVariables(baseFilename string, variables map[string]string) string {
	return t.ShellWriter.DotEnvVariables(baseFilename, variables)
}

// SourceEnv delegates to wrapped writer
func (t *TracingShellWriter) SourceEnv(pathname string) {
	t.ShellWriter.SourceEnv(pathname)
}

// Command delegates to wrapped writer
func (t *TracingShellWriter) Command(command string, arguments ...string) {
	t.ShellWriter.Command(command, arguments...)
}

// CommandArgExpand delegates to wrapped writer
func (t *TracingShellWriter) CommandArgExpand(command string, arguments ...string) {
	t.ShellWriter.CommandArgExpand(command, arguments...)
}

// Line delegates to wrapped writer
func (t *TracingShellWriter) Line(text string) {
	t.ShellWriter.Line(text)
}

// CheckForErrors delegates to wrapped writer
func (t *TracingShellWriter) CheckForErrors() {
	t.ShellWriter.CheckForErrors()
}

// SetupGitCredHelper delegates to wrapped writer
func (t *TracingShellWriter) SetupGitCredHelper(confFile, section, user string) {
	t.ShellWriter.SetupGitCredHelper(confFile, section, user)
}

// IfDirectory delegates to wrapped writer
func (t *TracingShellWriter) IfDirectory(path string) {
	t.ShellWriter.IfDirectory(path)
}

// IfFile delegates to wrapped writer
func (t *TracingShellWriter) IfFile(file string) {
	t.ShellWriter.IfFile(file)
}

// IfCmd delegates to wrapped writer
func (t *TracingShellWriter) IfCmd(cmd string, arguments ...string) {
	t.ShellWriter.IfCmd(cmd, arguments...)
}

// IfCmdWithOutput delegates to wrapped writer
func (t *TracingShellWriter) IfCmdWithOutput(cmd string, arguments ...string) {
	t.ShellWriter.IfCmdWithOutput(cmd, arguments...)
}

// IfGitVersionIsAtLeast delegates to wrapped writer
func (t *TracingShellWriter) IfGitVersionIsAtLeast(version string) {
	t.ShellWriter.IfGitVersionIsAtLeast(version)
}

// Else delegates to wrapped writer
func (t *TracingShellWriter) Else() {
	t.ShellWriter.Else()
}

// EndIf delegates to wrapped writer
func (t *TracingShellWriter) EndIf() {
	t.ShellWriter.EndIf()
}

// Cd delegates to wrapped writer
func (t *TracingShellWriter) Cd(path string) {
	t.ShellWriter.Cd(path)
}

// MkDir delegates to wrapped writer
func (t *TracingShellWriter) MkDir(path string) {
	t.ShellWriter.MkDir(path)
}

// RmDir delegates to wrapped writer
func (t *TracingShellWriter) RmDir(path string) {
	t.ShellWriter.RmDir(path)
}

// RmFile delegates to wrapped writer
func (t *TracingShellWriter) RmFile(path string) {
	t.ShellWriter.RmFile(path)
}

// RmFilesRecursive delegates to wrapped writer
func (t *TracingShellWriter) RmFilesRecursive(path string, name string) {
	t.ShellWriter.RmFilesRecursive(path, name)
}

// RmDirsRecursive delegates to wrapped writer
func (t *TracingShellWriter) RmDirsRecursive(path string, name string) {
	t.ShellWriter.RmDirsRecursive(path, name)
}

// Absolute delegates to wrapped writer
func (t *TracingShellWriter) Absolute(path string) string {
	return t.ShellWriter.Absolute(path)
}

// Join delegates to wrapped writer
func (t *TracingShellWriter) Join(elem ...string) string {
	return t.ShellWriter.Join(elem...)
}

// TmpFile delegates to wrapped writer
func (t *TracingShellWriter) TmpFile(name string) string {
	return t.ShellWriter.TmpFile(name)
}

// MkTmpDir delegates to wrapped writer
func (t *TracingShellWriter) MkTmpDir(name string) string {
	return t.ShellWriter.MkTmpDir(name)
}

// Printf delegates to wrapped writer
func (t *TracingShellWriter) Printf(fmt string, arguments ...interface{}) {
	t.ShellWriter.Printf(fmt, arguments...)
}

// Noticef delegates to wrapped writer
func (t *TracingShellWriter) Noticef(fmt string, arguments ...interface{}) {
	t.ShellWriter.Noticef(fmt, arguments...)
}

// Warningf delegates to wrapped writer
func (t *TracingShellWriter) Warningf(fmt string, arguments ...interface{}) {
	t.ShellWriter.Warningf(fmt, arguments...)
}

// Errorf delegates to wrapped writer
func (t *TracingShellWriter) Errorf(fmt string, arguments ...interface{}) {
	t.ShellWriter.Errorf(fmt, arguments...)
}

// EmptyLine delegates to wrapped writer
func (t *TracingShellWriter) EmptyLine() {
	t.ShellWriter.EmptyLine()
}

// SectionStart delegates to wrapped writer
func (t *TracingShellWriter) SectionStart(id, command string, options []string) {
	t.ShellWriter.SectionStart(id, command, options)
}

// SectionEnd delegates to wrapped writer
func (t *TracingShellWriter) SectionEnd(id string) {
	t.ShellWriter.SectionEnd(id)
}

// Finish delegates to wrapped writer and captures the final script
func (t *TracingShellWriter) Finish(trace bool) string {
	result := t.ShellWriter.Finish(trace)
	t.capturedScript = result
	return result
}