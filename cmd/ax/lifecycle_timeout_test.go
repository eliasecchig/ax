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
	"strings"
	"testing"
	"time"
)

func TestLifecycleTimeout(t *testing.T) {
	tests := []struct {
		name     string
		env      string
		want     time.Duration
		wantWarn bool
	}{
		{name: "unset defaults to 5m", env: "", want: 5 * time.Minute},
		{name: "valid positive duration overrides default", env: "660s", want: 660 * time.Second},
		{name: "minutes duration overrides default", env: "11m", want: 11 * time.Minute},
		{name: "invalid string falls back to default", env: "not-a-duration", want: 5 * time.Minute, wantWarn: true},
		{name: "zero falls back to default", env: "0s", want: 5 * time.Minute, wantWarn: true},
		{name: "negative falls back to default", env: "-30s", want: 5 * time.Minute, wantWarn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("AX_LIFECYCLE_TIMEOUT", tt.env)
			if got := lifecycleTimeout(); got != tt.want {
				t.Errorf("lifecycleTimeout() with AX_LIFECYCLE_TIMEOUT=%q = %v, want %v", tt.env, got, tt.want)
			}
			var warn bytes.Buffer
			if got := lifecycleTimeoutFrom(tt.env, &warn); got != tt.want {
				t.Errorf("lifecycleTimeoutFrom(%q) = %v, want %v", tt.env, got, tt.want)
			}
			if tt.wantWarn {
				if !strings.Contains(warn.String(), "AX_LIFECYCLE_TIMEOUT") || !strings.Contains(warn.String(), tt.env) {
					t.Errorf("warning = %q, want warning mentioning AX_LIFECYCLE_TIMEOUT and %q", warn.String(), tt.env)
				}
			} else if warn.Len() != 0 {
				t.Errorf("unexpected warning for %q: %q", tt.env, warn.String())
			}
		})
	}
}
