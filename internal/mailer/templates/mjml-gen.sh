#!/usr/bin/env bash
# mjml-gen.sh — compile one MJML source to its compiled HTML counterpart and
# guarantee a single trailing newline.
#
# Why this exists: `bunx mjml` emits HTML that ends at `</html>` with no
# trailing newline, but the pre-commit `end-of-file-fixer` enforces exactly
# one. Without this wrapper, every `go generate` leaves each file one byte
# short, the hook rewrites it on commit, and the working tree churns (or the
# commit aborts). Appending the newline here makes generation idempotent with
# the hook.
#
# Invoked from the mailer package via the //go:generate directives in
# generate.go, so the working directory is internal/mailer. Pass the source
# path; the compiled output path is derived from the basename.
#
#   bash templates/mjml-gen.sh templates/src/alert.mjml
#
set -euo pipefail

# Repo root resolved from this script's location (not the CWD, which is
# internal/mailer when invoked via go:generate). node_modules lives at root.
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
mjml_bin="$repo_root/node_modules/.bin/mjml"

if [ ! -x "$mjml_bin" ]; then
  echo "mjml not found at $mjml_bin — run 'bun install' first" >&2
  exit 1
fi

if [ "$#" -ne 2 ]; then
  echo "usage: mjml-gen.sh <templates/src/NAME.mjml> <templates/src/NAME.html>" >&2
  exit 2
fi

src="$1"
out="$2"

# Use the locally-installed, version-pinned mjml (see package.json devDeps)
# instead of `bunx mjml`, which fetches the latest release each run and can
# silently change the compiled output. This keeps generation deterministic
# and offline.
#
# --config.allowIncludes true enables <mj-include> (off by default in mjml v5
# for security). Our includes are local, version-controlled partials under
# templates/src/partials/, so this is safe.
"$mjml_bin" "$src" -o "$out" --config.allowIncludes true

# Idempotent: append a newline only when the file does not already end with
# one. `$(tail -c1 ...)` is empty when the last byte is a newline (command
# substitution strips it), non-empty otherwise.
if [ -n "$(tail -c1 "$out")" ]; then
  printf '\n' >>"$out"
fi
