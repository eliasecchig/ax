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

package substrate

import (
	"context"
	"net"
	"slices"
	"testing"

	ateapipb "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

type headerCaptureControlServer struct {
	ateapipb.UnimplementedControlServer
	gotPreview []string
}

func (s *headerCaptureControlServer) GetActor(ctx context.Context, req *ateapipb.GetActorRequest) (*ateapipb.Actor, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		s.gotPreview = slices.Clone(md.Get(PreviewAllowedHeader))
	} else {
		s.gotPreview = nil
	}
	return &ateapipb.Actor{
		Metadata: &ateapipb.ResourceMetadata{
			Atespace: req.GetActor().GetAtespace(),
			Name:     req.GetActor().GetName(),
		},
	}, nil
}

func TestClient_PreviewAllowedHeader(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = lis.Close() })

	srv := &headerCaptureControlServer{}
	gs := grpc.NewServer()
	ateapipb.RegisterControlServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)

	t.Run("disabled sends no Ate-Preview-Allowed header", func(t *testing.T) {
		srv.gotPreview = nil
		c, err := NewClientWithOptions(ClientOptions{
			Target:         lis.Addr().String(),
			Plaintext:      true,
			PreviewAllowed: false,
		})
		if err != nil {
			t.Fatalf("NewClientWithOptions: %v", err)
		}
		defer c.Close()

		if _, err := c.GetActor(t.Context(), "default", "actor-1"); err != nil {
			t.Fatalf("GetActor: %v", err)
		}
		if len(srv.gotPreview) != 0 {
			t.Errorf("got %s = %v, want empty", PreviewAllowedHeader, srv.gotPreview)
		}
	})

	t.Run("enabled sends Ate-Preview-Allowed: true on unary calls", func(t *testing.T) {
		srv.gotPreview = nil
		c, err := NewClientWithOptions(ClientOptions{
			Target:         lis.Addr().String(),
			Plaintext:      true,
			PreviewAllowed: true,
		})
		if err != nil {
			t.Fatalf("NewClientWithOptions: %v", err)
		}
		defer c.Close()

		if _, err := c.GetActor(t.Context(), "default", "actor-1"); err != nil {
			t.Fatalf("GetActor: %v", err)
		}
		if !slices.Equal(srv.gotPreview, []string{"true"}) {
			t.Errorf("got %s = %v, want [true]", PreviewAllowedHeader, srv.gotPreview)
		}
	})

	t.Run("stream interceptor appends Ate-Preview-Allowed: true", func(t *testing.T) {
		var got []string
		_, err := previewStreamInterceptor(
			t.Context(),
			&grpc.StreamDesc{},
			nil,
			"/test/Stream",
			func(ctx context.Context, _ *grpc.StreamDesc, _ *grpc.ClientConn, _ string, _ ...grpc.CallOption) (grpc.ClientStream, error) {
				if md, ok := metadata.FromOutgoingContext(ctx); ok {
					got = md.Get(PreviewAllowedHeader)
				}
				return nil, nil
			},
		)
		if err != nil {
			t.Fatalf("previewStreamInterceptor: %v", err)
		}
		if !slices.Equal(got, []string{"true"}) {
			t.Errorf("outgoing %s = %v, want [true]", PreviewAllowedHeader, got)
		}
	})
}
