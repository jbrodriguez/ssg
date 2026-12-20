package main

import (
	"fmt"
	"os"
	"runtime/debug"

	"github.com/alecthomas/kong"

	"github.com/jbrodriguez/ssg/internal/cli"
)

// version is the release tag. release.sh stamps it with
// -ldflags "-X main.version=vX.Y.Z"; other builds leave it empty.
var version = ""

// versionLine is what --version prints, and what atc's runner reads as the
// installed version. A build without the stamp, such as the blog CI's
// "go install .../cmd/ssg@latest", falls back to the module version Go records
// in the binary, which is the tag that was installed.
func versionLine() string {
	if version != "" {
		return "ssg " + version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return "ssg " + info.Main.Version
	}
	return "ssg dev"
}

func main() {
	var c cli.Root
	ctx := kong.Parse(&c,
		kong.Name("ssg"),
		kong.Description("A small static site generator."),
		kong.UsageOnError(),
		kong.Vars{"version": versionLine()},
	)
	if err := ctx.Run(&c); err != nil {
		fmt.Fprintln(os.Stderr, "ssg:", err)
		os.Exit(1)
	}
}
