package buildversion

import (
	"runtime/debug"
	"testing"
)

func TestFromBuildInfo(t *testing.T) {
	const (
		fullRevision = "0123456789abcdef0123456789abcdef01234567"
		commitTime   = "2026-12-07T08:30:00Z"
	)
	for _, test := range []struct {
		name, release, module, revision, modified string
		want                                      Info
	}{
		{
			name:    "release takes precedence over module version and dirty revision",
			release: "v1.2.3", module: "v0.9.0", revision: fullRevision, modified: "true",
			want: Info{Version: "v1.2.3", Revision: fullRevision, Time: commitTime, Modified: "true"},
		},
		{
			name:   "module version takes precedence over dirty revision",
			module: "v0.9.0", revision: fullRevision, modified: "true",
			want: Info{Version: "v0.9.0", Revision: fullRevision, Time: commitTime, Modified: "true"},
		},
		{
			name:   "development module without VCS metadata",
			module: "(devel)",
			want:   Info{Version: "0.0.0-dev"},
		},
		{
			name: "empty module version without VCS metadata",
			want: Info{Version: "0.0.0-dev"},
		},
		{
			name:   "dirty revision is truncated to 12 characters",
			module: "(devel)", revision: fullRevision, modified: "true",
			want: Info{Version: "0.0.0-dev+0123456789ab-dirty", Revision: fullRevision, Time: commitTime, Modified: "true"},
		},
		{
			name:     "clean 12-character revision is kept whole",
			revision: "0123456789ab", modified: "false",
			want: Info{Version: "0.0.0-dev+0123456789ab", Revision: "0123456789ab", Time: commitTime, Modified: "false"},
		},
		{
			name:   "clean revision shorter than 12 characters is kept whole",
			module: "(devel)", revision: "0123456789a", modified: "false",
			want: Info{Version: "0.0.0-dev+0123456789a", Revision: "0123456789a", Time: commitTime, Modified: "false"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			build := &debug.BuildInfo{Main: debug.Module{Version: test.module}}
			if test.revision != "" {
				build.Settings = []debug.BuildSetting{
					{Key: "vcs.revision", Value: test.revision},
					{Key: "vcs.time", Value: commitTime},
					{Key: "vcs.modified", Value: test.modified},
				}
			}
			if got := fromBuildInfo(test.release, build); got != test.want {
				t.Errorf("fromBuildInfo(%q, %+v) = %+v, want %+v", test.release, *build, got, test.want)
			}
		})
	}
	t.Run("no build info", func(t *testing.T) {
		want := Info{Version: "0.0.0-dev"}
		if got := fromBuildInfo("", nil); got != want {
			t.Errorf("fromBuildInfo(%q, nil) = %+v, want %+v", "", got, want)
		}
	})
}
