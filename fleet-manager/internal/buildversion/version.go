// Package buildversion identifies the Fleet Manager executable.
package buildversion

import "runtime/debug"

var release string

// Info holds the displayed build version and the embedded VCS settings, if available.
type Info struct {
	Version  string
	Revision string
	Time     string
	Modified string
}

// Current returns the linker-supplied version, the Go module version, or a development version.
func Current() Info {
	build, _ := debug.ReadBuildInfo()
	return fromBuildInfo(release, build)
}

func fromBuildInfo(releaseVersion string, build *debug.BuildInfo) Info {
	info := Info{Version: releaseVersion}
	if build != nil {
		for _, setting := range build.Settings {
			switch setting.Key {
			case "vcs.revision":
				info.Revision = setting.Value
			case "vcs.time":
				info.Time = setting.Value
			case "vcs.modified":
				info.Modified = setting.Value
			}
		}
		if info.Version == "" && build.Main.Version != "(devel)" {
			info.Version = build.Main.Version
		}
	}
	if info.Version == "" {
		info.Version = "0.0.0-dev"
		if info.Revision != "" {
			info.Version += "+" + info.Revision[:min(len(info.Revision), 12)]
		}
		if info.Modified == "true" {
			info.Version += "-dirty"
		}
	}
	return info
}
