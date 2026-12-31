#!/bin/sh
# Prints the CHANGELOG.md section for a version, for the GitHub release notes.
# A pre-release (1.2.3-rc.1) uses its own section if there is one, else 1.2.3's.
# Exits 1 when there is no section, so a release can't go out without notes.
#
#   .github/release-notes.sh 1.2.3 [CHANGELOG.md]
set -eu
version=${1:?usage: release-notes.sh VERSION [CHANGELOG]}
file=${2:-CHANGELOG.md}

section() {
	awk -v v="$1" '
		/^## \[/ { if (found) exit; found = (index($0, "## [" v "]") == 1); next }
		found' "$file"
}

notes=$(section "$version")
if [ -z "$notes" ] && [ "${version%%-*}" != "$version" ]; then
	notes=$(section "${version%%-*}")
fi
if [ -z "$(printf '%s' "$notes" | tr -d '[:space:]')" ]; then
	echo "CHANGELOG.md has no section for $version: add '## [$version] - YYYY-MM-DD' before tagging" >&2
	exit 1
fi
printf '%s\n' "$notes"
