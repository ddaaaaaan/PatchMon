package dockerupdates

import "testing"

func TestParseRef(t *testing.T) {
	tests := []struct {
		name       string
		repository string
		tag        string
		want       Ref
		wantErr    bool
	}{
		{
			name:       "bare hub official image",
			repository: "nginx",
			tag:        "1.25.3",
			want:       Ref{Registry: "docker.io", Repository: "library/nginx", Tag: "1.25.3"},
		},
		{
			name:       "hub namespaced image",
			repository: "grafana/grafana",
			tag:        "10.2.0",
			want:       Ref{Registry: "docker.io", Repository: "grafana/grafana", Tag: "10.2.0"},
		},
		{
			name:       "explicit docker.io",
			repository: "docker.io/library/redis",
			tag:        "7",
			want:       Ref{Registry: "docker.io", Repository: "library/redis", Tag: "7"},
		},
		{
			name:       "ghcr",
			repository: "ghcr.io/home-assistant/home-assistant",
			tag:        "stable",
			want:       Ref{Registry: "ghcr.io", Repository: "home-assistant/home-assistant", Tag: "stable"},
		},
		{
			name:       "lscr",
			repository: "lscr.io/linuxserver/plex",
			tag:        "latest",
			want:       Ref{Registry: "lscr.io", Repository: "linuxserver/plex", Tag: "latest"},
		},
		{
			name:       "registry with port",
			repository: "registry.example.com:5000/team/app",
			tag:        "v1",
			want:       Ref{Registry: "registry.example.com:5000", Repository: "team/app", Tag: "v1"},
		},
		{
			name:       "empty tag defaults to latest",
			repository: "nginx",
			tag:        "",
			want:       Ref{Registry: "docker.io", Repository: "library/nginx", Tag: "latest"},
		},
		{
			name:       "empty repository fails",
			repository: "",
			tag:        "latest",
			wantErr:    true,
		},
		{
			name:       "uppercase repository fails",
			repository: "Nginx",
			tag:        "latest",
			wantErr:    true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseRef(tt.repository, tt.tag)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseRef(%q, %q) expected error, got %+v", tt.repository, tt.tag, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseRef(%q, %q): %v", tt.repository, tt.tag, err)
			}
			if got != tt.want {
				t.Errorf("ParseRef(%q, %q) = %+v, want %+v", tt.repository, tt.tag, got, tt.want)
			}
		})
	}
}

func TestRefStrings(t *testing.T) {
	r := Ref{Registry: "docker.io", Repository: "library/nginx", Tag: "1.25"}
	if got := r.FullRepository(); got != "docker.io/library/nginx" {
		t.Errorf("FullRepository() = %q", got)
	}
	if got := r.String(); got != "docker.io/library/nginx:1.25" {
		t.Errorf("String() = %q", got)
	}
}
