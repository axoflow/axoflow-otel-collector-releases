// Copyright The OpenTelemetry Authors
// SPDX-License-Identifier: Apache-2.0

package internal

import (
	"slices"

	"github.com/goreleaser/goreleaser-pro/v2/pkg/config"
)

var (
	axoflowOtelCollectorDist = newDistributionBuilder(axoflowOtelCollector).withConfigFunc(func(d *distribution) {
		d.BuildConfigs = []buildConfig{
			&fullBuildConfig{TargetOS: "linux", TargetArch: baseArchs, BuildDir: defaultBuildDir, ArmVersion: []string{"7"}},
			&fullBuildConfig{TargetOS: "windows", TargetArch: baseArchs, BuildDir: defaultBuildDir},
		}
		d.ExtraBuilds = []config.Build{journalctlBuild()}
		d.ContainerImages = slices.Concat(
			newContainerImages(d.Name, "linux", baseArchs, containerImageOptions{armVersion: "7"}),
			// newContainerImages(d.Name, "windows", winContainerArchs, containerImageOptions{winVersion: "2019"}),
			// newContainerImages(d.Name, "windows", winContainerArchs, containerImageOptions{winVersion: "2022"}),
		)
		d.ContainerImageManifests = slices.Concat(
			newContainerImageManifests(d.Name, "linux", baseArchs, containerImageOptions{}),
		)
	}).withPackagingDefaults().withDefaultConfigIncluded().withVarLibDir("axoflow-otel-collector", "axoflow-otel-collector").build()
)

// journalctlBuild builds the stand-in for journalctl, from the journalctl directory of the
// repository. A container image takes every binary of its platform, so this build gets into the
// images, where the journald receiver runs it.
func journalctlBuild() config.Build {
	return config.Build{
		ID:     "journalctl-linux",
		Dir:    "../../journalctl",
		Binary: "journalctl",
		BuildDetails: config.BuildDetails{
			Flags:   []string{"{{ .Env.BUILD_FLAGS }}"},
			Ldflags: []string{"{{ .Env.LD_FLAGS }}"},
		},
		Goos:   []string{"linux"},
		Goarch: baseArchs,
	}
}
