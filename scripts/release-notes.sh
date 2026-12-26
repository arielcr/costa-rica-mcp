#!/bin/sh
# The text of a release's page on GitHub is its section of the changelog. This
# prints that section, and fails when the changelog isn't ready for the tag, so
# that a release never goes out with no notes or with a heading still to fill in.
#
# Usage: scripts/release-notes.sh vX.Y.Z [changelog]
set -eu

if [ $# -lt 1 ]; then
	echo "usage: $0 vX.Y.Z [changelog]" >&2
	exit 2
fi
changelog=${2:-CHANGELOG.md}
if [ ! -r "$changelog" ]; then
	echo "release-notes: can't read $changelog" >&2
	exit 1
fi

# Plain awk, without repetition counts, because not every awk has them.
awk -v version="${1#v}" -v file="$changelog" '
function fail(problem) {
	print "release-notes: " file ": " problem > "/dev/stderr"
	failed = 1
	exit 1
}

BEGIN {
	title = "## [" version "]"
	want = "\"" title " - YYYY-MM-DD\""
}

# An editor on Windows ends lines with \r, and a space at the end of a heading
# cannot be seen. Neither should read as a heading without a date.
{ sub(/[ \t\r]+$/, "") }

/^## / {
	if (found) {
		followed = 1
		exit
	}
	# Compared as text: in a pattern, the dots of a version match anything.
	if (index($0, title) == 1) {
		found = 1
		date = substr($0, length(title) + 1)
		if (date !~ /^ - [0-9][0-9][0-9][0-9]-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$/)
			fail("the heading \"" $0 "\" has no date: write it as " want)
	}
	next
}

found { line[++last] = $0 }

END {
	if (failed)
		exit 1
	if (!found)
		fail("no section for " version ": add " want " and what changed under it")

	# The links of the headings close the file, so only the last section has
	# them after it.
	while (last > 0 && (line[last] ~ /^[ \t]*$/ || (!followed && line[last] ~ /^\[.*\]: /)))
		last--
	first = 1
	while (first <= last && line[first] ~ /^[ \t]*$/)
		first++

	for (i = first; i <= last; i++)
		if (line[i] !~ /^[ \t]*$/ && line[i] !~ /^#/)
			said = 1
	if (!said)
		fail("the section for " version " says nothing: write what changed under its heading")

	for (i = first; i <= last; i++)
		print line[i]
}
' "$changelog"
