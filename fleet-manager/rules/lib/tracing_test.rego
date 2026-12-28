package lib.tracing_test

import data.lib.tracing
import rego.v1

test_image_version if {
	digest := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := {
		"registry:5000/team/collector:v1.4.0": "v1.4.0",
		"registry:5000/team/collector": "",
		"collector:latest": "",
		sprintf("collector:latest@%s", [digest]): digest,
		sprintf("collector@%s", [digest]): digest,
	}
	every image, version in cases {
		tracing.image_version(image) == version
	}
}

test_image_repository if {
	cases := {
		"registry:5000/team/collector": "collector",
		"registry:5000/team/collector:v1.4.0": "collector",
		"collector@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef": "collector",
	}
	every image, repository in cases {
		tracing.image_repository(image) == repository
	}
}
