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

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/ax/client"
	"github.com/google/ax/internal/server"
	"github.com/google/ax/internal/store/memory"
	"github.com/google/ax/internal/substrate/substratetest"
	"github.com/google/ax/pkg/apis/v1alpha1"
	ateapipb "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
)

func TestParseGetArgs(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantResource string
		wantName     string
		wantOutput   string
		wantErr      string
	}{
		{
			name:         "default table list",
			args:         []string{"tasks"},
			wantResource: "tasks",
			wantOutput:   "table",
		},
		{
			name:         "short flag after resource",
			args:         []string{"tasks", "-o", "json"},
			wantResource: "tasks",
			wantOutput:   "json",
		},
		{
			name:         "long flag before resource",
			args:         []string{"--output", "json", "task", "u-1"},
			wantResource: "task",
			wantName:     "u-1",
			wantOutput:   "json",
		},
		{
			name:         "short equals form between resource and name",
			args:         []string{"task", "-o=json", "u-1"},
			wantResource: "task",
			wantName:     "u-1",
			wantOutput:   "json",
		},
		{
			name:         "long equals form after name",
			args:         []string{"gateway", "gw-1", "--output=json"},
			wantResource: "gateway",
			wantName:     "gw-1",
			wantOutput:   "json",
		},
		{
			name:         "explicit table",
			args:         []string{"models", "--output", "table"},
			wantResource: "models",
			wantOutput:   "table",
		},
		{
			name:         "attached short json",
			args:         []string{"tasks", "-ojson"},
			wantResource: "tasks",
			wantOutput:   "json",
		},
		{
			name:         "attached short yaml for single object",
			args:         []string{"task", "u-1", "-oyaml"},
			wantResource: "task",
			wantName:     "u-1",
			wantOutput:   "yaml",
		},
		{
			name:         "spaced yaml for single object",
			args:         []string{"task", "u-1", "-o", "yaml"},
			wantResource: "task",
			wantName:     "u-1",
			wantOutput:   "yaml",
		},
		{
			name:    "yaml rejected for list",
			args:    []string{"tasks", "-o", "yaml"},
			wantErr: `unsupported output format "yaml" for resource list`,
		},
		{
			name:    "too many positional args",
			args:    []string{"task", "u-1", "extra"},
			wantErr: "too many arguments",
		},
		{
			name:    "unsupported format",
			args:    []string{"tasks", "-o", "xml"},
			wantErr: `unsupported output format "xml"`,
		},
		{
			name:    "missing output value",
			args:    []string{"tasks", "-o"},
			wantErr: "-o requires a value",
		},
		{
			name:    "unknown flag",
			args:    []string{"tasks", "--bogus"},
			wantErr: `unknown flag "--bogus"`,
		},
		{
			name:    "missing resource",
			args:    []string{"-o", "json"},
			wantErr: "specify resource to get",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, name, out, err := parseGetArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("parseGetArgs(%v) err = %v, want substring %q", tt.args, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseGetArgs(%v) unexpected error: %v", tt.args, err)
			}
			if res != tt.wantResource || name != tt.wantName || out != tt.wantOutput {
				t.Fatalf("parseGetArgs(%v) = (%q, %q, %q), want (%q, %q, %q)",
					tt.args, res, name, out, tt.wantResource, tt.wantName, tt.wantOutput)
			}
		})
	}
}

func TestRunGetRejectsInvalidOutputBeforeDialing(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{args: []string{"tasks", "-o", "yaml"}, wantErr: `unsupported output format "yaml" for resource list`},
		{args: []string{"task", "u-1", "-o", "xml"}, wantErr: `unsupported output format "xml"`},
		{args: []string{"task", "u-1", "extra"}, wantErr: "too many arguments"},
	} {
		err := runGet("127.0.0.1:1", "default", tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Fatalf("runGet(%v) err = %v, want substring %q", tc.args, err, tc.wantErr)
		}
	}
}

type listTasksPageSizeSpy struct {
	v1alpha1.AXClient
	gotPageSize int32
}

func (s *listTasksPageSizeSpy) ListTasks(ctx context.Context, in *v1alpha1.ListTasksRequest, opts ...grpc.CallOption) (*v1alpha1.ListTasksResponse, error) {
	s.gotPageSize = in.GetPageSize()
	return &v1alpha1.ListTasksResponse{}, nil
}

func TestGetResourcesListTasksPageSize(t *testing.T) {
	spy := &listTasksPageSizeSpy{}
	var buf bytes.Buffer
	if err := getResources(context.Background(), spy, "team-a", "tasks", "", "json", &buf); err != nil {
		t.Fatalf("getResources: %v", err)
	}
	if spy.gotPageSize != 1000 {
		t.Fatalf("ListTasks PageSize = %d, want 1000", spy.gotPageSize)
	}
}

func TestGetResourcesJSON(t *testing.T) {
	s := memory.NewStore()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := server.NewServer(s, newTestTaskManager(substratetest.NewServer(t))).GRPCServer()
	t.Cleanup(srv.Stop)
	go func() { _ = srv.Serve(listener) }()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	axClient, conn, err := client.Dial(ctx, client.Options{ServerURL: listener.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// Empty task list renders as a JSON array ([]), not null.
	var emptyBuf bytes.Buffer
	if err := getResources(ctx, axClient, "team-a", "tasks", "", "json", &emptyBuf); err != nil {
		t.Fatalf("get tasks empty json: %v", err)
	}
	var emptyList []map[string]any
	if err := json.Unmarshal(emptyBuf.Bytes(), &emptyList); err != nil {
		t.Fatalf("unmarshaling empty tasks JSON %q: %v", emptyBuf.String(), err)
	}
	if emptyList == nil || len(emptyList) != 0 {
		t.Fatalf("expected non-nil empty JSON array, got %#v (%s)", emptyList, emptyBuf.String())
	}

	// Create one resource of each kind.
	if _, err := axClient.CreateTask(ctx, &v1alpha1.CreateTaskRequest{
		Task: &v1alpha1.Task{
			Metadata: &v1alpha1.ObjectMeta{
				Name:     "u-abc",
				Atespace: "team-a",
				Labels: map[string]string{
					"acli.dev/managed": "true",
					"acli.dev/actor":   "alice",
				},
			},
			Spec: &v1alpha1.TaskSpec{
				Profile: &v1alpha1.Profile{Image: "alpine"},
			},
		},
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := axClient.CreateWorkspace(ctx, &v1alpha1.CreateWorkspaceRequest{
		Workspace: &v1alpha1.Workspace{
			Metadata: &v1alpha1.ObjectMeta{Name: "ws-1", Atespace: "team-a"},
			Spec:     &v1alpha1.WorkspaceSpec{},
		},
	}); err != nil {
		t.Fatalf("CreateWorkspace: %v", err)
	}
	if _, err := axClient.CreateGateway(ctx, &v1alpha1.CreateGatewayRequest{
		Gateway: &v1alpha1.Gateway{
			Metadata: &v1alpha1.ObjectMeta{Name: "gw-1", Atespace: "team-a"},
			Spec: &v1alpha1.GatewaySpec{
				Egress: []*ateapipb.EgressRule{
					{Https: &ateapipb.HttpsRule{Hostnames: []string{"api.example.com"}}},
				},
			},
		},
	}); err != nil {
		t.Fatalf("CreateGateway: %v", err)
	}
	if _, err := axClient.UpdateModel(ctx, &v1alpha1.UpdateModelRequest{
		Model: &v1alpha1.Model{
			Metadata: &v1alpha1.ObjectMeta{Name: "m-1", Atespace: "team-a"},
			Spec:     &v1alpha1.ModelSpec{Provider: "google", Model: "gemini-2.5-pro"},
		},
	}); err != nil {
		t.Fatalf("UpdateModel: %v", err)
	}

	// get tasks -o json -> JSON array
	var tasksBuf bytes.Buffer
	if err := getResources(ctx, axClient, "team-a", "tasks", "", "json", &tasksBuf); err != nil {
		t.Fatalf("get tasks json: %v", err)
	}
	var tasksJSON []map[string]any
	if err := json.Unmarshal(tasksBuf.Bytes(), &tasksJSON); err != nil {
		t.Fatalf("unmarshal tasks JSON: %v\n%s", err, tasksBuf.String())
	}
	if len(tasksJSON) != 1 {
		t.Fatalf("expected 1 task, got %d: %s", len(tasksJSON), tasksBuf.String())
	}
	meta, _ := tasksJSON[0]["metadata"].(map[string]any)
	if meta["name"] != "u-abc" || meta["atespace"] != "team-a" {
		t.Fatalf("unexpected task metadata: %#v", meta)
	}
	labels, _ := meta["labels"].(map[string]any)
	if labels["acli.dev/managed"] != "true" || labels["acli.dev/actor"] != "alice" {
		t.Fatalf("unexpected task labels: %#v", labels)
	}

	// get task <name> -o json -> JSON object
	var taskBuf bytes.Buffer
	if err := getResources(ctx, axClient, "team-a", "task", "u-abc", "json", &taskBuf); err != nil {
		t.Fatalf("get task json: %v", err)
	}
	var taskJSON map[string]any
	if err := json.Unmarshal(taskBuf.Bytes(), &taskJSON); err != nil {
		t.Fatalf("unmarshal task JSON: %v\n%s", err, taskBuf.String())
	}
	singleMeta, _ := taskJSON["metadata"].(map[string]any)
	if singleMeta["name"] != "u-abc" {
		t.Fatalf("expected metadata.name u-abc, got %#v", singleMeta)
	}

	// get task <name> -o yaml -> YAML output
	var taskYAMLBuf bytes.Buffer
	if err := getResources(ctx, axClient, "team-a", "task", "u-abc", "yaml", &taskYAMLBuf); err != nil {
		t.Fatalf("get task yaml: %v", err)
	}
	if !strings.Contains(taskYAMLBuf.String(), "name: u-abc") {
		t.Fatalf("expected YAML containing name: u-abc, got:\n%s", taskYAMLBuf.String())
	}

	// Verify list & single JSON for workspaces, gateways, and models.
	for _, tc := range []struct {
		plural   string
		singular string
		name     string
	}{
		{plural: "workspaces", singular: "workspace", name: "ws-1"},
		{plural: "gateways", singular: "gateway", name: "gw-1"},
		{plural: "models", singular: "model", name: "m-1"},
	} {
		var listBuf bytes.Buffer
		if err := getResources(ctx, axClient, "team-a", tc.plural, "", "json", &listBuf); err != nil {
			t.Fatalf("get %s json: %v", tc.plural, err)
		}
		var list []map[string]any
		if err := json.Unmarshal(listBuf.Bytes(), &list); err != nil || len(list) != 1 {
			t.Fatalf("get %s json: len=%d err=%v\n%s", tc.plural, len(list), err, listBuf.String())
		}

		var oneBuf bytes.Buffer
		if err := getResources(ctx, axClient, "team-a", tc.singular, tc.name, "json", &oneBuf); err != nil {
			t.Fatalf("get %s %s json: %v", tc.singular, tc.name, err)
		}
		var one map[string]any
		if err := json.Unmarshal(oneBuf.Bytes(), &one); err != nil {
			t.Fatalf("unmarshal %s JSON: %v\n%s", tc.singular, err, oneBuf.String())
		}
		m, _ := one["metadata"].(map[string]any)
		if m["name"] != tc.name {
			t.Fatalf("get %s %s: metadata.name=%v, want %q", tc.singular, tc.name, m["name"], tc.name)
		}
	}
}
