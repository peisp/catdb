package main

import (
	"strings"
	"testing"
)

func TestWrapScriptInsertsPageBeforeDirectory(t *testing.T) {
	src := []byte("\ufeffUnicode true\n" +
		"!insertmacro MUI_PAGE_DIRECTORY\n" +
		"!insertmacro MUI_PAGE_INSTFILES\n" +
		"!insertmacro MUI_PAGE_FINISH\n")
	got, err := wrapScript(src, "/repo/packaging/windows/installer-page.nsh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	want := "; catdb-nsiswrap: install-scope page\n" +
		"!include \"/repo/packaging/windows/installer-page.nsh\"\n" +
		"!insertmacro MUI_PAGE_DIRECTORY"
	if !strings.Contains(s, want) {
		t.Fatalf("scope page was not inserted before the directory page:\n%s", s)
	}
	if strings.Count(s, directoryPage) != 1 {
		t.Fatalf("directory page count = %d, want 1", strings.Count(s, directoryPage))
	}
	if !strings.HasPrefix(s, "\ufeff") {
		t.Fatal("BOM was lost")
	}

	again, err := wrapScript(got, "/repo/packaging/windows/installer-page.nsh")
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != s {
		t.Fatal("wrapping an already wrapped script changed it")
	}
}

func TestWrapScriptRejectsUnknownTemplate(t *testing.T) {
	if _, err := wrapScript([]byte("Unicode true\n"), "/page.nsh"); err == nil {
		t.Fatal("an unexpected MyGo installer template must fail loudly")
	}
}
