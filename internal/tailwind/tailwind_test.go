package tailwind

import (
	"reflect"
	"testing"
)

func TestPreferredPaths(t *testing.T) {
	want := []string{
		"/home/test/.local/bin/tailwindcss",
		"/opt/homebrew/bin/tailwindcss",
		"/usr/local/bin/tailwindcss",
	}
	if got := preferredPaths("/home/test"); !reflect.DeepEqual(got, want) {
		t.Fatalf("preferredPaths() = %q, want %q", got, want)
	}
}
