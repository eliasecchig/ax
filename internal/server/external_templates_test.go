// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package server_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/ax/internal/controller"
	"github.com/google/ax/internal/server"
	"github.com/google/ax/internal/store/memory"
	"github.com/google/ax/internal/substrate/substratetest"
	"github.com/google/ax/pkg/apis/v1alpha1"
	ateapipb "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestServer_ExternalTemplatesOnly_RejectsImageProfileAndAllowsAteTemplate(t *testing.T) {
	st := memory.NewStore()
	sub := substratetest.NewServer(t)
	mgr := controller.NewTaskManager(sub.Client())
	mgr.ExternalTemplatesOnly = true
	// RunnerVolumeImage is intentionally left empty.
	srv := server.NewServer(st, mgr)
	ctx := context.Background()

	// Profile without ateTemplate.name must be rejected with a clear error.
	_, err := srv.CreateTask(ctx, &v1alpha1.CreateTaskRequest{
		Task: &v1alpha1.Task{
			Metadata: &v1alpha1.ObjectMeta{Name: "img-only"},
			Spec:     &v1alpha1.TaskSpec{Profile: &v1alpha1.Profile{Image: "alpine"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "ateTemplate.name") {
		t.Fatalf("CreateTask(image-only) err = %v, want error mentioning ateTemplate.name", err)
	}

	// Profile with ateTemplate.name succeeds even without RunnerVolumeImage.
	tmpl := &ateapipb.ActorTemplate{
		Metadata: &ateapipb.ResourceMetadata{Atespace: "default", Name: "byo-tpl"},
	}
	if _, err := sub.Client().EnsureActorTemplate(ctx, tmpl); err != nil {
		t.Fatalf("EnsureActorTemplate: %v", err)
	}
	task, err := srv.CreateTask(ctx, &v1alpha1.CreateTaskRequest{
		Task: &v1alpha1.Task{
			Metadata: &v1alpha1.ObjectMeta{Name: "byo-ok"},
			Spec: &v1alpha1.TaskSpec{
				Profile: &v1alpha1.Profile{
					AteTemplate: &v1alpha1.ObjectRef{Name: "byo-tpl"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateTask(ateTemplate) = %v, want nil", err)
	}
	if got := task.GetStatus().GetAteTemplate().GetName(); got != "byo-tpl" {
		t.Errorf("status.ateTemplate.name = %q, want byo-tpl", got)
	}
}

func TestServer_ExternalTemplatesOnly_RejectsWorkspaceWithProfile(t *testing.T) {
	st := memory.NewStore()
	sub := substratetest.NewServer(t)
	mgr := controller.NewTaskManager(sub.Client())
	mgr.ExternalTemplatesOnly = true
	srv := server.NewServer(st, mgr)
	ctx := context.Background()

	for _, tc := range []struct {
		name    string
		profile *v1alpha1.Profile
	}{
		{name: "image profile", profile: &v1alpha1.Profile{Image: "alpine"}},
		{name: "ateTemplate profile", profile: &v1alpha1.Profile{AteTemplate: &v1alpha1.ObjectRef{Name: "byo-tpl"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := srv.CreateWorkspace(ctx, &v1alpha1.CreateWorkspaceRequest{
				Workspace: &v1alpha1.Workspace{
					Metadata: &v1alpha1.ObjectMeta{Name: "ws-profile"},
					Spec:     &v1alpha1.WorkspaceSpec{Profile: tc.profile},
				},
			})
			if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "ax-runner") {
				t.Fatalf("CreateWorkspace(%s) err = %v, want FailedPrecondition mentioning ax-runner", tc.name, err)
			}
		})
	}

	// Workspace without spec.profile still succeeds.
	if _, err := srv.CreateWorkspace(ctx, &v1alpha1.CreateWorkspaceRequest{
		Workspace: &v1alpha1.Workspace{
			Metadata: &v1alpha1.ObjectMeta{Name: "ws-no-profile"},
			Spec:     &v1alpha1.WorkspaceSpec{},
		},
	}); err != nil {
		t.Fatalf("CreateWorkspace(no profile) = %v, want nil", err)
	}
}
