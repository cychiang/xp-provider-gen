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
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/cychiang/xp-provider-gen/pkg/plugins/crossplane/v2/core"
	"github.com/cychiang/xp-provider-gen/pkg/versions"
)

// raiseDependencies raises each framework dependency that the provider in the
// working directory has below the manifest's version, and never lowers one:
// go get at a lower version would also downgrade the author's own dependencies
// that need the newer one. It reads the version again before each step, because
// an earlier step can have raised it. A raise never lowers a module that go.mod
// requires, so none of those ends below the version it had.
func raiseDependencies(ctx context.Context, deps []versions.Dependency) error {
	fmt.Printf("Applying %d framework dependency version(s)...\n", len(deps))
	runner := core.NewCommandRunner("")
	for _, d := range deps {
		// Empty when the provider does not have the module yet. -mod=mod: the go
		// command may complete go.mod after the go directive changed. It refuses
		// that flag in a workspace, so the workspace is off: go.mod is what counts.
		out, err := runner.WithEnv("GOWORK=off").RunWithOutput(ctx,
			"go", "list", "-m", "-e", "-mod=mod", "-f", "{{.Version}}", d.Module)
		if err != nil {
			return fmt.Errorf("reading the version of %s: %w", d.Module, err)
		}
		switch current := strings.TrimSpace(out); semver.Compare(current, d.Version) {
		case 0:
		case 1:
			fmt.Printf("Kept %s %s: it is newer than %s, the generator's version.\n", d.Module, current, d.Version)
		default:
			if err := runner.RunStreaming(ctx, os.Stdout, os.Stderr, "go", "get", d.GetArg()); err != nil {
				return fmt.Errorf("go get %s: %w", d.GetArg(), err)
			}
		}
	}
	return nil
}
