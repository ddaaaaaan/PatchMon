package compare

import (
	"regexp"
	"strings"
)

// Update kinds persisted to docker_image_updates.update_kind.
const (
	KindMajor  = "major"
	KindMinor  = "minor"
	KindPatch  = "patch"
	KindDigest = "digest"
)

// Result is the outcome of a comparison.
type Result struct {
	UpdateAvailable bool
	// LatestTag is the best (highest same-shape) candidate when
	// UpdateAvailable on a tag watch; empty otherwise.
	LatestTag string
	// UpdateKind is major/minor/patch for tag watches, digest for digest
	// watches, empty when up to date.
	UpdateKind string
}

// compareTags orders two same-shape tags by their digit runs. Positive means
// b is newer than a.
func compareTags(a, b []token) int {
	na, nb := numbers(a), numbers(b)
	// Same skeleton implies equal counts; guard anyway.
	n := min(len(na), len(nb))
	for i := 0; i < n; i++ {
		if c := compareNumeric(na[i], nb[i]); c != 0 {
			return -c // caller asks "is b newer"; flip to b-relative sign
		}
	}
	return 0
}

// classify names the update kind by the first differing digit run between
// the running tag and the newer candidate, relative to the version core:
// component 0 → major, 1 → minor, anything later (deeper components or
// numeric suffix parts like -alpine3.19) → patch.
func classify(running, candidate shape) string {
	nr, nc := numbers(running.tokens), numbers(candidate.tokens)
	n := min(len(nr), len(nc))
	for i := 0; i < n; i++ {
		if compareNumeric(nr[i], nc[i]) != 0 {
			// Digit-run index relative to the start of the version core.
			// Runs before the core cannot exist (the core starts at the
			// first digit run), so i is already core-relative.
			switch i {
			case 0:
				return KindMajor
			case 1:
				return KindMinor
			default:
				return KindPatch
			}
		}
	}
	return KindPatch
}

// Tags compares a running tag against the registry tag list (tag watch).
// include/exclude optionally restrict candidate tags. The running tag must
// be tag-watchable (ModeFor(running) == ModeTag); mutable tags always
// report up-to-date here and belong in Digests.
func Tags(running string, registryTags []string, include, exclude *regexp.Regexp) Result {
	if ModeFor(running) != ModeTag {
		return Result{}
	}
	runningShape := parseShape(running)

	best := ""
	var bestShape shape
	for _, tag := range candidates(running, registryTags, include, exclude) {
		tagShape := parseShape(tag)
		if compareTags(runningShape.tokens, tagShape.tokens) <= 0 {
			continue // not newer than running
		}
		if best == "" || compareTags(bestShape.tokens, tagShape.tokens) > 0 {
			best = tag
			bestShape = tagShape
		}
	}
	if best == "" {
		return Result{}
	}
	return Result{
		UpdateAvailable: true,
		LatestTag:       best,
		UpdateKind:      classify(runningShape, bestShape),
	}
}

// Digests compares the digest the host runs against the registry digest for
// the same tag (digest watch). Comparison is algorithm-prefix insensitive:
// the agent strips "sha256:" while registries return it.
func Digests(runningDigest, registryDigest string) Result {
	a := normalizeDigest(runningDigest)
	b := normalizeDigest(registryDigest)
	if a == "" || b == "" || a == b {
		return Result{}
	}
	return Result{UpdateAvailable: true, UpdateKind: KindDigest}
}

// normalizeDigest lower-cases and strips a "<algo>:" prefix so agent-stored
// bare hashes compare equal to registry "sha256:…" strings.
func normalizeDigest(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	if i := strings.IndexByte(d, ':'); i >= 0 {
		d = d[i+1:]
	}
	return d
}
