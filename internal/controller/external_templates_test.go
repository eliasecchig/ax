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

package controller_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/ax/internal/controller"
	"github.com/google/ax/internal/substrate"
	"github.com/google/ax/pkg/apis/v1alpha1"
	ateapipb "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
)

func startExternalTemplateMockControl(t *testing.T) (*mockControlServer, *substrate.Client) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = lis.Close() })

	mock := &mockControlServer{}
	gs := grpc.NewServer()
	ateapipb.RegisterControlServer(gs, mock)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	client, err := substrate.NewClientWithOptions(substrate.ClientOptions{
		Target:    lis.Addr().String(),
		Plaintext: true,
	})
	if err != nil {
		t.Fatalf("NewClientWithOptions: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return mock, client
}

func TestTaskManager_ExternalTemplatesOnly_ResumeSkipsRunnerAndRevertsCrashed(t *testing.T) {
	runnerHits := 0
	noHitRouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runnerHits++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer noHitRouter.Close()

	t.Run("resumes actor without pushing to runner and sets WorkspaceReady=True", func(t *testing.T) {
		runnerHits = 0
		mock, client := startExternalTemplateMockControl(t)
		mock.createdActors = []string{"byo-task"}
		manager := controller.NewTaskManager(client)
		manager.RouterURL = noHitRouter.URL
		manager.ExternalTemplatesOnly = true

		task := &v1alpha1.Task{
			Metadata: &v1alpha1.ObjectMeta{Atespace: "default", Name: "byo-task"},
			Spec: &v1alpha1.TaskSpec{
				Profile: &v1alpha1.Profile{
					AteTemplate: &v1alpha1.ObjectRef{Name: "byo-tpl"},
				},
			},
			Status: &v1alpha1.TaskStatus{},
		}
		if err := manager.Resume(context.Background(), task, nil); err != nil {
			t.Fatalf("Resume: %v", err)
		}
		if runnerHits != 0 {
			t.Errorf("runner received %d HTTP requests, want 0", runnerHits)
		}
		if len(mock.resumedActors) != 1 || mock.resumedActors[0] != "byo-task" {
			t.Errorf("resumedActors = %v, want [byo-task]", mock.resumedActors)
		}
		var ready bool
		for _, c := range task.GetStatus().GetConditions() {
			if c.Type == v1alpha1.ConditionWorkspaceReady && c.Status == "True" {
				ready = true
			}
		}
		if !ready {
			t.Errorf("WorkspaceReady condition not True: %+v", task.GetStatus().GetConditions())
		}
	})

	t.Run("still reverts crashed actor before resuming", func(t *testing.T) {
		runnerHits = 0
		mock, client := startExternalTemplateMockControl(t)
		mock.crashedActor = "crashed-byo"
		manager := controller.NewTaskManager(client)
		manager.RouterURL = noHitRouter.URL
		manager.ExternalTemplatesOnly = true

		task := &v1alpha1.Task{
			Metadata: &v1alpha1.ObjectMeta{Atespace: "default", Name: "crashed-byo"},
			Spec: &v1alpha1.TaskSpec{
				Profile: &v1alpha1.Profile{
					AteTemplate: &v1alpha1.ObjectRef{Name: "byo-tpl"},
				},
			},
			Status: &v1alpha1.TaskStatus{},
		}
		if err := manager.Resume(context.Background(), task, nil); err != nil {
			t.Fatalf("Resume: %v", err)
		}
		if runnerHits != 0 {
			t.Errorf("runner received %d HTTP requests, want 0", runnerHits)
		}
		if len(mock.revertedActors) != 1 || mock.revertedActors[0] != "crashed-byo" {
			t.Errorf("revertedActors = %v, want [crashed-byo]", mock.revertedActors)
		}
		if len(mock.resumedActors) != 1 || mock.resumedActors[0] != "crashed-byo" {
			t.Errorf("resumedActors = %v, want [crashed-byo]", mock.resumedActors)
		}
	})
}
