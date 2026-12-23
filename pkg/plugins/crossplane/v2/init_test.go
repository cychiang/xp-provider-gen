/*
Copyright 2025 The Crossplane Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v2

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/spf13/afero"
	"sigs.k8s.io/kubebuilder/v4/pkg/config"
	cfgv3 "sigs.k8s.io/kubebuilder/v4/pkg/config/v3"

	"github.com/cychiang/xp-provider-gen/pkg/plugins/crossplane/v2/core"
	"github.com/cychiang/xp-provider-gen/pkg/version"
)

// captureStdout runs fn with os.Stdout redirected, returning what it wrote.
// Package v2 and validation print straight to os.Stdout rather than an
// injected writer, so this is the only way to assert on that output.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	fn()

	if err := w.Close(); err != nil {
		t.Fatalf("closing pipe writer: %v", err)
	}
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("reading captured stdout: %v", err)
	}
	return buf.String()
}

// newInitConfig returns the config a fresh init writes into.
func newInitConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.New(cfgv3.Version)
	if err != nil {
		t.Fatalf("config.New: %v", err)
	}
	return cfg
}

// TestWriteInit_RequiresDomainAndRepo pins that init rejects an
// empty --repo, which would leave the publish account to a guess, and an
// empty --domain: that would produce a provider whose ProviderConfig group is
// "" and whose CRDs get deleted by apis/generate.go's "no empty group" step.
func TestWriteInit_RequiresDomainAndRepo(t *testing.T) {
	tests := []struct {
		name    string
		domain  string
		repo    string
		wantErr string
	}{
		{
			name:    "empty domain is rejected",
			domain:  "",
			repo:    testProviderRepo,
			wantErr: "domain",
		},
		{
			name:    "empty repo is rejected, not guessed at",
			domain:  testDomain,
			wantErr: "repository is required",
		},
		{
			name:   "valid domain and repo are accepted",
			domain: testDomain,
			repo:   testProviderRepo,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := newInitConfig(t)

			_, err := writeInit(afero.NewMemMapFs(), cfg, initOptions{domain: tt.domain, repo: tt.repo})

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("writeInit() error = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("writeInit() unexpected error: %v", err)
			}
			if got := cfg.GetDomain(); got != tt.domain {
				t.Errorf("GetDomain() = %q, want %q", got, tt.domain)
			}
		})
	}
}

// TestWriteInit_PassesTheGitFlagsToTheCommit pins that --git-name and
// --git-email reach the identity of init's commit (#217).
func TestWriteInit_PassesTheGitFlagsToTheCommit(t *testing.T) {
	o := initOptions{domain: testDomain, repo: "github.com/example/provider-demo", gitName: "Jane Doe", gitEmail: "jane@example.com"}
	var cfg *core.PluginConfig
	captureStdout(t, func() {
		var err error
		if cfg, err = writeInit(afero.NewMemMapFs(), newInitConfig(t), o); err != nil {
			t.Fatalf("writeInit() unexpected error: %v", err)
		}
	})
	if cfg.Git.Author != o.gitName || cfg.Git.Email != o.gitEmail {
		t.Errorf("commit identity = %q <%q>, want %q <%q>", cfg.Git.Author, cfg.Git.Email, o.gitName, o.gitEmail)
	}
}

// TestWriteInit_WarnsOnUnconventionalRepoName pins that
// init prints the naming-convention warning from its own success path
// (the validator itself must never print, see
// TestValidator_ValidateRepository_NeverPrints) — exactly once.
func TestWriteInit_WarnsOnUnconventionalRepoName(t *testing.T) {
	o := initOptions{domain: testDomain, repo: "github.com/example/not-conventional"}

	out := captureStdout(t, func() {
		if _, err := writeInit(afero.NewMemMapFs(), newInitConfig(t), o); err != nil {
			t.Fatalf("writeInit() unexpected error: %v", err)
		}
	})

	if got := strings.Count(out, "doesn't follow Crossplane convention"); got != 1 {
		t.Errorf("naming warning printed %d time(s), want exactly 1:\n%s", got, out)
	}
}

// TestInitStampsGeneratorVersion pins that init stamps the running
// generator's version into PROJECT's plugin block on the way in, the same
// field update later reads as checkNotDowngrade's "last" — without
// this, every project would be unprotected against a downgrade until its
// first update. writeInit only renders into the given filesystem (here an
// in-memory one); the post-init automation pipeline that touches
// real disk and runs external commands lives in runInit, which this test never
// calls.
func TestInitStampsGeneratorVersion(t *testing.T) {
	cfg := newInitConfig(t)
	o := initOptions{domain: testDomain, repo: testProviderRepo}
	if _, err := writeInit(afero.NewMemMapFs(), cfg, o); err != nil {
		t.Fatalf("writeInit: %v", err)
	}

	meta, err := loadProjectMeta(cfg)
	if err != nil {
		t.Fatalf("loadProjectMeta: %v", err)
	}
	if want := version.Get().Version; meta.Version != want {
		t.Errorf("PROJECT's stamped version = %q, want %q", meta.Version, want)
	}
}

// TestInitNonEmptyDir pins how init treats files already on disk when there is
// no PROJECT (kubebuilder refuses one that has it): the same ownership rule as
// update. A headered file is refreshed from the render, whichever kind of
// output it is; a headerless one is the user's, kept and listed.
func TestInitNonEmptyDir(t *testing.T) {
	const marker = "STALE-MARKER"
	headered := core.GeneratedHeader + "\n// " + marker + "\n"
	const (
		generatorOutput = "apis/register.go"
		templateOutput  = "hack/xp-provider-gen.mk"
	)

	tests := []struct {
		name, path, existing string
		wantKept             bool
	}{
		{"headered generator output is refreshed", generatorOutput, headered, false},
		{"headerless generator output is kept and listed", generatorOutput, "package apis // " + marker + "\n", true},
		{"headered template output is refreshed", templateOutput, headered, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := initOptions{domain: testDomain, repo: testProviderRepo}
			dst := afero.NewMemMapFs()
			if err := afero.WriteFile(dst, tt.path, []byte(tt.existing), 0o644); err != nil {
				t.Fatalf("seeding %s: %v", tt.path, err)
			}

			out := captureStdout(t, func() {
				if _, err := writeInit(dst, newInitConfig(t), o); err != nil {
					t.Fatalf("writeInit: %v", err)
				}
			})

			got, err := afero.ReadFile(dst, tt.path)
			if err != nil {
				t.Fatalf("reading %s: %v", tt.path, err)
			}
			if kept := strings.Contains(string(got), marker); kept != tt.wantKept {
				t.Errorf("%s keeps its old content = %v, want %v", tt.path, kept, tt.wantKept)
			}
			if listed := strings.Contains(out, "  "+tt.path); listed != tt.wantKept {
				t.Errorf("%s listed under Kept = %v, want %v:\n%s", tt.path, listed, tt.wantKept, out)
			}
			const keptHeader = "Kept 1 existing file(s) without the generated header:"
			if hasHeader := strings.Contains(out, keptHeader); hasHeader != tt.wantKept {
				t.Errorf("stdout has %q = %v, want %v:\n%s", keptHeader, hasHeader, tt.wantKept, out)
			}
			if !tt.wantKept && strings.Contains(out, "Kept ") {
				t.Errorf("stdout mentions Kept although nothing was kept:\n%s", out)
			}
		})
	}
}

// TestInitEmptyDir pins what a fresh init writes through core.Apply: a
// headerless (user-owned) file is seeded rather than withheld, and a script
// lands 0755 at write time, now that no step chmods it afterwards.
func TestInitEmptyDir(t *testing.T) {
	const setupScript = "test/setup.sh" // headerless and executable in both flavors
	tests := []struct {
		name string
		o    initOptions
	}{
		{string(core.FlavorNative), initOptions{domain: testDomain, repo: testProviderRepo}},
		{string(core.FlavorUpjet), initOptions{
			domain: testDomain, repo: testProviderRepo, upjet: true,
			tfProvider: "hashicorp/kubernetes", tfProviderVersion: "2.30.0",
			tfDocsPath: core.DefaultTerraformDocsPath,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst := afero.NewMemMapFs()
			out := captureStdout(t, func() {
				if _, err := writeInit(dst, newInitConfig(t), tt.o); err != nil {
					t.Fatalf("writeInit: %v", err)
				}
			})

			body, err := afero.ReadFile(dst, setupScript)
			if err != nil {
				t.Fatalf("reading %s: %v", setupScript, err)
			}
			if core.IsToolOwned(body) {
				t.Errorf("%s carries the generated header, want a user-owned file", setupScript)
			}
			info, err := dst.Stat(setupScript)
			if err != nil {
				t.Fatalf("Stat: %v", err)
			}
			if got := info.Mode().Perm(); got != core.ScriptMode {
				t.Errorf("%s mode = %#o, want %#o", setupScript, got, core.ScriptMode)
			}
			if strings.Contains(out, "Kept ") {
				t.Errorf("fresh init printed a Kept list:\n%s", out)
			}
		})
	}
}
