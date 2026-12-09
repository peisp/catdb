package bridge

// Auxiliary windows. The Wails build opened these as extra WebView windows;
// in the native rewrite they are still on the roadmap (phase 5). Until then
// the calls are logged and do nothing, which is reachable only from the
// services that create them — none of which the native shell wires yet.
//
// TODO(mygo migration): replace with native windows.
func OpenChildWindow(name, title, url string, width, height int) {
	Logf("bridge: child window %q (%s) is not migrated yet", name, title)
}

// OpenSettingsWindow opens (or focuses) the settings window.
func OpenSettingsWindow(section string) {
	OpenChildWindow("settings", Tr("window.settings"), section, 680, 500)
}

// OpenAgentTraceWindow opens (or focuses) the agent trace window.
func OpenAgentTraceWindow(sessID string) {
	OpenChildWindow("agent-trace", Tr("window.agentTrace"), sessID, 1150, 720)
}
