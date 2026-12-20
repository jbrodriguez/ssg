# ssg

A small, opinionated static site generator written in Go.

Powers [jbrio.net](https://jbrio.net). Not framework-agnostic; not plugin-based; not trying to be Hugo. Just enough machinery to turn a directory of markdown into a Cloudflare-Pages-ready static site.

## Install

```sh
go install github.com/jbrodriguez/ssg/cmd/ssg@latest
brew install tailwindcss
```

## Usage

```sh
ssg build --config jbrio          # reads ~/.config/ssg/jbrio.toml
ssg build --config jbrio --serve  # dev server with live reload
ssg new "My Post Title"           # scaffold a new draft
```

## Release

`./release.sh vX.Y.Z "reason"` on main builds `bin/ssg-darwin-arm64` with the tag stamped in, tags and pushes; the build then goes on atc's release shelf. The blog's CI installs `@latest`, the newest tag, so a theme that needs a new ssg function needs a release first.

See [plan file](#) for design rationale.
