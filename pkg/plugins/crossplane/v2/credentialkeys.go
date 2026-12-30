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
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"

	"github.com/spf13/afero"

	"github.com/cychiang/xp-provider-gen/pkg/plugins/crossplane/v2/core"
)

const (
	credentialsFile = "internal/clients/clients.go"
	checkKeysFunc   = "CheckCredentialKeys"
)

// credentialKeysWarning returns a warning when an upjet provider's clients.go does
// not call CheckCredentialKeys, and "" otherwise. That file is the author's, so
// update cannot add the call. A provider without the file has nothing to check.
func credentialKeysWarning(dst afero.Fs, flavor core.Flavor) (string, error) {
	if flavor != core.FlavorUpjet {
		return "", nil
	}
	src, err := afero.ReadFile(dst, credentialsFile)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", credentialsFile, err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), credentialsFile, src, parser.SkipObjectResolution)
	if err != nil {
		return "", fmt.Errorf("parsing %s: %w", credentialsFile, err)
	}
	called := false
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == checkKeysFunc {
				called = true
			}
		}
		return !called
	})
	if called {
		return "", nil
	}
	return "WARNING: " + credentialsFile + " does not call " + checkKeysFunc + ", so a namespaced ProviderConfig " +
		"may set every argument of the Terraform provider.\n" +
		"  The file is yours, so update did not change it. Follow \"Limit the credentials keys\" in " +
		"https://github.com/cychiang/xp-provider-gen/blob/main/docs/upgrading.md#limit-the-credentials-keys", nil
}
