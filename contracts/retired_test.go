// Copyright 2026 The Holos Authors
// SPDX-License-Identifier: Apache-2.0

package contracts

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	apiv1 "github.com/holos-run/api/gen/holos/api/v1"
)

// retired are the names that holos.api.v1 held before v0.55.0. A client built
// before then may still call one, and must get UNIMPLEMENTED, never another
// method or message that took the name. protobuf has no `reserved` for the names of
// messages, services and files, so this test holds them.
var retired = strings.Fields(`
	bucket.proto kind.proto layer.proto postgres_instance.proto stack.proto valkey_instance.proto
	Bucket BucketService Container Credential DataService DurableDir EgressRule Kind KindService
	Layer LayerService LogMatch Parameter Port PostgresInstance PostgresInstanceService Probe
	Readiness SecretGiven SecretTaken Stack StackService ValkeyInstance ValkeyInstanceService
	CreateBucketRequest CreateLayerRequest CreatePostgresInstanceRequest CreateStackRequest CreateValkeyInstanceRequest
	DeleteBucketRequest DeleteLayerRequest DeletePostgresInstanceRequest DeleteStackRequest DeleteValkeyInstanceRequest
	GetBucketRequest GetKindRequest GetLayerRequest GetPostgresInstanceRequest GetStackRequest GetValkeyInstanceRequest
	ListBucketsRequest ListKindsRequest ListLayersRequest ListPostgresInstancesRequest ListStacksRequest ListValkeyInstancesRequest
	ListBucketsResponse ListKindsResponse ListLayersResponse ListPostgresInstancesResponse ListStacksResponse ListValkeyInstancesResponse
	StreamLayerLogsRequest StreamLayerLogsResponse StreamStackLogsRequest StreamStackLogsResponse UpdateStackRequest
`)

// retiredCollections are the collections of the resource names that went.
var retiredCollections = []string{"/buckets/", "/kinds/", "/layers/", "/postgresInstances/", "/stacks/", "/valkeyInstances/"}

func TestRetiredNames(t *testing.T) {
	names := map[string]bool{}
	for _, n := range retired {
		names[n] = true
	}
	files := 0
	protoregistry.GlobalFiles.RangeFilesByPackage(apiv1.File_holos_api_v1_project_proto.Package(), func(f protoreflect.FileDescriptor) bool {
		files++
		base := f.Path()[strings.LastIndex(f.Path(), "/")+1:]
		if names[base] {
			t.Errorf("%s: the name of the file is retired", f.Path())
		}
		check := func(d protoreflect.Descriptor) {
			if names[string(d.Name())] {
				t.Errorf("%s: %s is retired", f.Path(), d.FullName())
			}
		}
		for i := range f.Messages().Len() {
			m := f.Messages().Get(i)
			check(m)
			// The options hold the resource name's pattern, google.api.resource.
			opts := m.Options().(interface{ String() string }).String()
			for _, c := range retiredCollections {
				if strings.Contains(opts, c) {
					t.Errorf("%s: %s names its resources in the retired collection %s", f.Path(), m.FullName(), c)
				}
			}
		}
		for i := range f.Enums().Len() {
			check(f.Enums().Get(i))
		}
		for i := range f.Services().Len() {
			check(f.Services().Get(i))
		}
		return true
	})
	if files == 0 {
		t.Fatal("no file of holos.api.v1 is registered")
	}
}
