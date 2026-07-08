// Package compare implements WUD-style tag comparison for container images:
// decompose a running tag into its "shape", filter registry tags to the same
// shape, and classify the newest candidate as a major/minor/patch update.
// Semantics are ported from WUD (github.com/getwud/wud); reimplemented, no
// code reuse.
//
// A deliberate deviation from stock semver libraries: container tags are not
// semver. A semver parser reads "1.25.3-alpine" as prerelease "alpine" and
// ranks it below "1.25.3", producing exactly the false positives WUD is
// known for. Instead a tag is tokenized into digit runs and text runs; two
// tags are comparable iff their text skeletons match (same prefix, same
// suffix, same numeric precision), and comparison is purely numeric on the
// digit runs.
package compare

import "strings"

// Mode is the effective watch mode for a tag.
type Mode string

const (
	// ModeTag compares version-shaped tags against registry tags.
	ModeTag Mode = "tag"
	// ModeDigest tracks mutable tags (latest, stable, …) by digest.
	ModeDigest Mode = "digest"
)

// token is one run of digits or one run of non-digits within a tag.
type token struct {
	text    string
	numeric bool
}

// shape is a decomposed tag. Two tags share a shape iff their skeletons are
// identical, which implies the same digit-run count.
type shape struct {
	tokens []token
	// coreLen is the number of leading digit runs that form the version
	// core: digit runs joined by "." at the start of the tag, optionally
	// after a short alphabetic prefix that itself contains no digits
	// (e.g. "v", "ubuntu-"). Component 0 of the core is the major version.
	coreLen int
	// coreStart is the token index of the first core digit run.
	coreStart int
}

// tokenize splits a tag into alternating digit/non-digit runs.
func tokenize(tag string) []token {
	var tokens []token
	start := 0
	isDigit := func(b byte) bool { return b >= '0' && b <= '9' }
	for i := 0; i < len(tag); i++ {
		if i > 0 && isDigit(tag[i]) != isDigit(tag[i-1]) {
			tokens = append(tokens, token{text: tag[start:i], numeric: isDigit(tag[i-1])})
			start = i
		}
	}
	if len(tag) > 0 {
		tokens = append(tokens, token{text: tag[start:], numeric: isDigit(tag[len(tag)-1])})
	}
	return tokens
}

// parseShape decomposes a tag. The version core is the run of digit tokens
// separated by "." starting at the first digit token, provided that first
// digit token is either at the start of the tag or follows a digit-free
// prefix (so "v1.2.3" and "ubuntu-7.4" have cores, and in
// "1.25.3-alpine3.18" the core is 1.25.3 while alpine's 3.18 is suffix).
func parseShape(tag string) shape {
	tokens := tokenize(tag)
	s := shape{tokens: tokens}

	first := -1
	for i, t := range tokens {
		if t.numeric {
			first = i
			break
		}
	}
	if first < 0 {
		return s // no digits at all: not versionable
	}
	s.coreStart = first
	s.coreLen = 1
	// Extend the core through ".<digits>" pairs.
	for i := first + 1; i+1 < len(tokens) && tokens[i].text == "." && tokens[i+1].numeric; i += 2 {
		s.coreLen++
	}
	return s
}

// skeleton returns the shape identity: the tag with every digit run replaced
// by a placeholder. Tags are same-shape candidates iff skeletons are equal.
func skeleton(tag string) string {
	var b strings.Builder
	for _, t := range tokenize(tag) {
		if t.numeric {
			b.WriteByte('\x00')
		} else {
			b.WriteString(t.text)
		}
	}
	return b.String()
}

// numbers returns the digit runs of a tag in order.
func numbers(tokens []token) []string {
	var out []string
	for _, t := range tokens {
		if t.numeric {
			out = append(out, t.text)
		}
	}
	return out
}

// compareNumeric compares two digit runs as unbounded non-negative integers
// (leading zeros stripped; no strconv so 20240115123456789012 cannot
// overflow). Returns -1, 0, or 1.
func compareNumeric(a, b string) int {
	a = strings.TrimLeft(a, "0")
	b = strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// ModeFor returns the automatic watch mode for a running tag: tags with any
// digit run are tag-watchable within their shape; digit-free tags (latest,
// stable, edge, alpine, …) are mutable and must be digest-watched.
func ModeFor(tag string) Mode {
	for _, t := range tokenize(tag) {
		if t.numeric {
			return ModeTag
		}
	}
	return ModeDigest
}
