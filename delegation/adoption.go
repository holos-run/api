// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package delegation

import "fmt"

// The marker that proves a namespace a person made may be adopted for a
// placement: a ConfigMap of this name in the namespace, whose key names the
// placement as AdoptionPlacement writes it. Only a person who may write in
// the namespace can make it.
const (
	AdoptionConfigMap    = "holos-project-adoption"
	AdoptionPlacementKey = "placement"
)

// AdoptionPlacement returns the value of the marker's key: the placement's
// resource name, projects/{project}/placements/{placement}.
func AdoptionPlacement(project, placement string) string {
	return fmt.Sprintf("projects/%s/placements/%s", project, placement)
}

// AdoptionCommand returns the kubectl command that makes the marker in the
// project's namespace.
func AdoptionCommand(project, placement string) string {
	return fmt.Sprintf("kubectl create configmap %s -n %s --from-literal=%s=%s",
		AdoptionConfigMap, project, AdoptionPlacementKey, AdoptionPlacement(project, placement))
}
