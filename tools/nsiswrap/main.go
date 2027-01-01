// Command nsiswrap is a transparent makensis wrapper used while building the
// Windows installer. MyGo includes windows.installerInclude only after its
// pages, so a hook cannot add a page before MUI_PAGE_DIRECTORY by itself.
// This wrapper inserts packaging/windows/installer-page.nsh before that page
// and then runs the real makensis with the same arguments.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	directoryPage = "!insertmacro MUI_PAGE_DIRECTORY"
	pageMarker    = "catdb-nsiswrap: install-scope page"
)

// wrapScript puts the install-scope page include before the generated
// directory page. The original BOM and every other byte stay as they are.
func wrapScript(src []byte, pageInclude string) ([]byte, error) {
	s := string(src)
	if strings.Contains(s, pageMarker) {
		return src, nil
	}
	if strings.ContainsRune(pageInclude, '\n') || strings.ContainsRune(pageInclude, '\r') || strings.Contains(pageInclude, `"`) {
		return nil, fmt.Errorf("installer page path %q cannot be written to an NSIS include", pageInclude)
	}
	if n := strings.Count(s, directoryPage); n != 1 {
		return nil, fmt.Errorf("installer script has %d %q lines, want 1", n, directoryPage)
	}
	i := strings.Index(s, directoryPage)
	// Keep the native path separators for makensis on Windows.
	insert := "; " + pageMarker + "\n" +
		"!include \"" + strings.ReplaceAll(pageInclude, "$", "$$") + "\"\n"
	return []byte(s[:i] + insert + s[i:]), nil
}

func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// findPageFile returns the install-scope page this repository ships. Builds
// run from the repository root; the executable fallback also handles invoking
// the wrapper binary from somewhere else.
func findPageFile() (string, error) {
	if p := os.Getenv("CATDB_NSIS_PAGE_INCLUDE"); p != "" {
		abs, err := filepath.Abs(p)
		if err != nil {
			return "", err
		}
		if !exists(abs) {
			return "", fmt.Errorf("CATDB_NSIS_PAGE_INCLUDE %s does not exist", abs)
		}
		return abs, nil
	}
	var starts []string
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, start := range starts {
		dir := start
		for {
			p := filepath.Join(dir, "packaging", "windows", "installer-page.nsh")
			if exists(p) {
				return filepath.Abs(p)
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return "", errors.New("packaging/windows/installer-page.nsh not found; build from the repository root")
}

// findMakensis looks for the NSIS compiler, skipping this wrapper itself when
// it appears in PATH. It also checks the places MyGo looks: the Windows NSIS
// installation and the NSIS that mygo build downloads into the user cache.
func findMakensis() (string, error) {
	if p := os.Getenv("CATDB_MAKENSIS"); p != "" {
		if !exists(p) {
			return "", fmt.Errorf("CATDB_MAKENSIS %s does not exist", p)
		}
		return p, nil
	}
	self, _ := os.Executable()
	if self != "" {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
	}
	isSelf := func(path string) bool {
		if path == "" {
			return false
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return false
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		return strings.EqualFold(abs, self)
	}
	names := []string{"makensis.exe", "makensis"}
	candidates := func(dir string) string {
		for _, name := range names {
			p := filepath.Join(dir, name)
			if exists(p) && !isSelf(p) {
				return p
			}
		}
		return ""
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if p := candidates(dir); p != "" {
			return p, nil
		}
	}
	if p := candidates(filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS")); p != "" {
		return p, nil
	}
	if p := candidates(filepath.Join(os.Getenv("ProgramFiles"), "NSIS")); p != "" {
		return p, nil
	}
	if cache, err := os.UserCacheDir(); err == nil {
		dir := filepath.Join(cache, "mygo", "nsis-3.13")
		for _, p := range []string{filepath.Join(dir, "Bin", "makensis.exe"), filepath.Join(dir, "makensis.exe")} {
			if exists(p) && !isSelf(p) {
				return p, nil
			}
		}
	}
	return "", errors.New("makensis not found outside the catdb wrapper")
}

func run() int {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "nsiswrap: expected makensis arguments")
		return 2
	}
	real, err := findMakensis()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: %v; install NSIS or run a normal `go tool mygo build` once to let MyGo download it\n", err)
		return 1
	}
	page, err := findPageFile()
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: %v\n", err)
		return 1
	}

	script := args[len(args)-1]
	src, err := os.ReadFile(script)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: read %s: %v\n", script, err)
		return 1
	}
	wrapped, err := wrapScript(src, page)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: %v\n", err)
		return 1
	}
	tmp, err := os.CreateTemp(filepath.Dir(script), ".catdb-installer-*.nsi")
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: create wrapped script: %v\n", err)
		return 1
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(wrapped); err != nil {
		tmp.Close()
		fmt.Fprintf(os.Stderr, "nsiswrap: write wrapped script: %v\n", err)
		return 1
	}
	if err := tmp.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "nsiswrap: close wrapped script: %v\n", err)
		return 1
	}

	args[len(args)-1] = name
	cmd := exec.Command(real, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "nsiswrap: run %s: %v\n", real, err)
		return 1
	}
	return 0
}

func main() {
	// Used by scripts/build-windows.sh to tell a preinstalled or cached
	// makensis from one MyGo still has to download on Windows.
	if len(os.Args) == 2 && os.Args[1] == "--find-makensis" {
		p, err := findMakensis()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(p)
		return
	}
	os.Exit(run())
}
