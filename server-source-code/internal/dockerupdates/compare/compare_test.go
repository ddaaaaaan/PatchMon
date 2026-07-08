package compare

import (
	"regexp"
	"testing"
)

func TestModeFor(t *testing.T) {
	tagWatch := []string{"1.25.3", "v1.2.3", "8.4", "2024.11", "ubuntu-7.4-latest", "1.25.3-alpine", "alpine3.18", "8"}
	for _, tag := range tagWatch {
		if got := ModeFor(tag); got != ModeTag {
			t.Errorf("ModeFor(%q) = %v, want tag", tag, got)
		}
	}
	digestWatch := []string{"latest", "stable", "edge", "main", "alpine", "bookworm-slim", ""}
	for _, tag := range digestWatch {
		if got := ModeFor(tag); got != ModeDigest {
			t.Errorf("ModeFor(%q) = %v, want digest", tag, got)
		}
	}
}

func TestTags(t *testing.T) {
	tests := []struct {
		name     string
		running  string
		registry []string
		include  string
		exclude  string
		want     Result
	}{
		{
			name:     "plain semver patch",
			running:  "1.25.3",
			registry: []string{"1.25.2", "1.25.3", "1.25.4"},
			want:     Result{UpdateAvailable: true, LatestTag: "1.25.4", UpdateKind: KindPatch},
		},
		{
			name:     "plain semver minor beats patch",
			running:  "1.25.3",
			registry: []string{"1.25.4", "1.26.0"},
			want:     Result{UpdateAvailable: true, LatestTag: "1.26.0", UpdateKind: KindMinor},
		},
		{
			name:     "plain semver major is highest",
			running:  "1.25.3",
			registry: []string{"1.25.4", "1.26.0", "2.0.0"},
			want:     Result{UpdateAvailable: true, LatestTag: "2.0.0", UpdateKind: KindMajor},
		},
		{
			name:     "up to date",
			running:  "1.25.3",
			registry: []string{"1.25.3", "1.25.2", "1.24.0"},
			want:     Result{},
		},
		{
			name:     "v prefix matches only v tags",
			running:  "v1.2.3",
			registry: []string{"1.3.0", "v1.3.0", "v1.2.4"},
			want:     Result{UpdateAvailable: true, LatestTag: "v1.3.0", UpdateKind: KindMinor},
		},
		{
			name:     "suffix variant alpine stays alpine",
			running:  "1.25.3-alpine",
			registry: []string{"1.27.0", "1.26.0-alpine", "1.27.0-ubuntu", "1.25.4-alpine"},
			want:     Result{UpdateAvailable: true, LatestTag: "1.26.0-alpine", UpdateKind: KindMinor},
		},
		{
			name:     "no cross-shape jump when only other shapes are newer",
			running:  "1.25.3-alpine",
			registry: []string{"1.27.0", "2.0.0-ubuntu", "latest"},
			want:     Result{},
		},
		{
			name:     "prefix and suffix variant",
			running:  "ubuntu-7.4-latest",
			registry: []string{"ubuntu-7.5-latest", "debian-8.0-latest", "7.5", "ubuntu-7.5"},
			want:     Result{UpdateAvailable: true, LatestTag: "ubuntu-7.5-latest", UpdateKind: KindMinor},
		},
		{
			name:     "two part version same precision only",
			running:  "8.4",
			registry: []string{"8.5", "8.4.1", "9.0", "8"},
			want:     Result{UpdateAvailable: true, LatestTag: "9.0", UpdateKind: KindMajor},
		},
		{
			name:     "two part version minor",
			running:  "8.4",
			registry: []string{"8.5", "8.4.1"},
			want:     Result{UpdateAvailable: true, LatestTag: "8.5", UpdateKind: KindMinor},
		},
		{
			name:     "single component",
			running:  "8",
			registry: []string{"9", "10", "8.5"},
			want:     Result{UpdateAvailable: true, LatestTag: "10", UpdateKind: KindMajor},
		},
		{
			name:     "date tags treated numerically",
			running:  "2024.11",
			registry: []string{"2024.12", "2025.01"},
			want:     Result{UpdateAvailable: true, LatestTag: "2025.01", UpdateKind: KindMajor},
		},
		{
			name:     "date tag month compare with leading zero",
			running:  "2025.01",
			registry: []string{"2025.02"},
			want:     Result{UpdateAvailable: true, LatestTag: "2025.02", UpdateKind: KindMinor},
		},
		{
			name:     "numeric suffix compares as patch",
			running:  "1.25.3-alpine3.18",
			registry: []string{"1.25.3-alpine3.19", "1.25.3-alpine"},
			want:     Result{UpdateAvailable: true, LatestTag: "1.25.3-alpine3.19", UpdateKind: KindPatch},
		},
		{
			name:     "mutable tag never tag-watches",
			running:  "latest",
			registry: []string{"1.0.0", "latest", "stable"},
			want:     Result{},
		},
		{
			name:     "numeric ordering not lexicographic",
			running:  "1.9.0",
			registry: []string{"1.10.0"},
			want:     Result{UpdateAvailable: true, LatestTag: "1.10.0", UpdateKind: KindMinor},
		},
		{
			name:     "huge numeric runs do not overflow",
			running:  "20240115123456789012345",
			registry: []string{"20250115123456789012345"},
			want:     Result{UpdateAvailable: true, LatestTag: "20250115123456789012345", UpdateKind: KindMajor},
		},
		{
			name:     "include regex restricts candidates",
			running:  "1.25.3",
			registry: []string{"1.26.0", "1.99.0"},
			include:  `^1\.2[0-9]\.`,
			want:     Result{UpdateAvailable: true, LatestTag: "1.26.0", UpdateKind: KindMinor},
		},
		{
			name:     "exclude regex drops candidates",
			running:  "1.25.3",
			registry: []string{"1.26.0", "1.99.0"},
			exclude:  `^1\.99\.`,
			want:     Result{UpdateAvailable: true, LatestTag: "1.26.0", UpdateKind: KindMinor},
		},
		{
			name:     "empty registry",
			running:  "1.25.3",
			registry: nil,
			want:     Result{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var include, exclude *regexp.Regexp
			if tt.include != "" {
				include = regexp.MustCompile(tt.include)
			}
			if tt.exclude != "" {
				exclude = regexp.MustCompile(tt.exclude)
			}
			got := Tags(tt.running, tt.registry, include, exclude)
			if got != tt.want {
				t.Errorf("Tags(%q) = %+v, want %+v", tt.running, got, tt.want)
			}
		})
	}
}

func TestDigests(t *testing.T) {
	tests := []struct {
		name     string
		running  string
		registry string
		want     Result
	}{
		{
			name:     "same digest bare vs prefixed",
			running:  "abc123",
			registry: "sha256:abc123",
			want:     Result{},
		},
		{
			name:     "different digests",
			running:  "abc123",
			registry: "sha256:def456",
			want:     Result{UpdateAvailable: true, UpdateKind: KindDigest},
		},
		{
			name:     "missing running digest is not an update",
			running:  "",
			registry: "sha256:def456",
			want:     Result{},
		},
		{
			name:     "missing registry digest is not an update",
			running:  "abc123",
			registry: "",
			want:     Result{},
		},
		{
			name:     "case insensitive",
			running:  "ABC123",
			registry: "sha256:abc123",
			want:     Result{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Digests(tt.running, tt.registry)
			if got != tt.want {
				t.Errorf("Digests(%q, %q) = %+v, want %+v", tt.running, tt.registry, got, tt.want)
			}
		})
	}
}

func TestSkeleton(t *testing.T) {
	same := [][2]string{
		{"1.25.3", "1.26.0"},
		{"v1.2.3", "v9.9.9"},
		{"1.25.3-alpine", "1.30.1-alpine"},
		{"ubuntu-7.4-latest", "ubuntu-8.0-latest"},
		{"2024.11", "2025.01"},
	}
	for _, pair := range same {
		if skeleton(pair[0]) != skeleton(pair[1]) {
			t.Errorf("skeleton(%q) != skeleton(%q), want equal", pair[0], pair[1])
		}
	}
	different := [][2]string{
		{"1.25.3", "1.25"},          // precision
		{"1.25.3", "v1.25.3"},       // prefix
		{"1.25.3", "1.25.3-alpine"}, // suffix
		{"1.25.3-alpine", "1.25.3-ubuntu"},
		{"latest", "1.25.3"},
	}
	for _, pair := range different {
		if skeleton(pair[0]) == skeleton(pair[1]) {
			t.Errorf("skeleton(%q) == skeleton(%q), want different", pair[0], pair[1])
		}
	}
}

func TestParseShapeCore(t *testing.T) {
	tests := []struct {
		tag       string
		coreLen   int
		coreStart int
	}{
		{"1.25.3", 3, 0},
		{"v1.2.3", 3, 1},
		{"ubuntu-7.4-latest", 2, 1},
		{"1.25.3-alpine3.18", 3, 0},
		{"8", 1, 0},
		{"alpine3.18", 2, 1},
	}
	for _, tt := range tests {
		s := parseShape(tt.tag)
		if s.coreLen != tt.coreLen || s.coreStart != tt.coreStart {
			t.Errorf("parseShape(%q) core = (len %d, start %d), want (len %d, start %d)",
				tt.tag, s.coreLen, s.coreStart, tt.coreLen, tt.coreStart)
		}
	}
}
