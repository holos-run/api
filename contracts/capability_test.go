// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

// Package contracts tests what two of the contracts must agree on.
package contracts

import (
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	apiv1 "github.com/holos-run/api/gen/holos/api/v1"
	consolev1 "github.com/holos-run/api/gen/holos/console/v1"
)

// TestCapabilityEnumsAgree checks that the cluster and the console say the
// same thing about a capability with the same name and number. The cluster
// may leave out a reason that only the console can know.
func TestCapabilityEnumsAgree(t *testing.T) {
	for _, tc := range []struct {
		name             string
		cluster, console protoreflect.EnumDescriptor
		subset           bool
	}{
		{"Reason", apiv1.Capability_Reason(0).Descriptor(), consolev1.Capability_Reason(0).Descriptor(), true},
		{"Access", apiv1.Capability_Access(0).Descriptor(), consolev1.Capability_Access(0).Descriptor(), false},
		{"UseMethod", apiv1.Capability_UseMethod(0).Descriptor(), consolev1.Capability_UseMethod(0).Descriptor(), false},
		{"EnabledBy", apiv1.Capability_EnabledBy(0).Descriptor(), consolev1.Capability_EnabledBy(0).Descriptor(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cluster, console := tc.cluster.Values(), tc.console.Values()
			for i := range cluster.Len() {
				v := cluster.Get(i)
				c := console.ByNumber(v.Number())
				if c == nil || c.Name() != v.Name() {
					t.Errorf("the cluster's %s = %d is not the console's", v.Name(), v.Number())
				}
			}
			if !tc.subset && cluster.Len() != console.Len() {
				t.Errorf("the cluster has %d values and the console %d", cluster.Len(), console.Len())
			}
		})
	}
}
