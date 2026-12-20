package main

import (
	"strings"
	"testing"
)

// atc's runner asks the installed binary its version with "ssg --version":
// one line, the release tag when the build was stamped with one.
func TestVersionLine(t *testing.T) {
	if got := versionLine(); !strings.HasPrefix(got, "ssg ") {
		t.Errorf("unstamped: %q, want it to start with \"ssg \"", got)
	}
	defer func(v string) { version = v }(version)
	version = "v1.2.3"
	if got := versionLine(); got != "ssg v1.2.3" {
		t.Errorf("stamped: %q, want \"ssg v1.2.3\"", got)
	}
}
