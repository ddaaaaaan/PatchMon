package compare

import "regexp"

// candidates filters registry tags down to same-shape candidates for the
// running tag: identical text skeleton (same prefix, same suffix, same
// numeric precision), passing the optional include/exclude filters, and not
// the running tag itself. Shape matching is what prevents cross-shape jumps
// like 1.25-alpine → 1.26 (non-alpine) — WUD's noisiest false-positive
// class.
func candidates(running string, registryTags []string, include, exclude *regexp.Regexp) []string {
	want := skeleton(running)
	var out []string
	for _, tag := range registryTags {
		if tag == running {
			continue
		}
		if include != nil && !include.MatchString(tag) {
			continue
		}
		if exclude != nil && exclude.MatchString(tag) {
			continue
		}
		if skeleton(tag) != want {
			continue
		}
		out = append(out, tag)
	}
	return out
}
