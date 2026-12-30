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
	"strings"
	"testing"

	"github.com/spf13/afero"

	"github.com/cychiang/xp-provider-gen/pkg/plugins/crossplane/v2/core"
	"github.com/cychiang/xp-provider-gen/pkg/templates"
)

func TestScaffoldedClientsCheckTheCredentialKeys(t *testing.T) {
	src, err := templates.TemplateFS.ReadFile("upjet/" + credentialsFile + ".tmpl")
	if err != nil {
		t.Fatal(err)
	}
	fs := afero.NewMemMapFs()
	src = bytes.Replace(src, []byte("{{ .Boilerplate }}"), nil, 1)
	if err := afero.WriteFile(fs, credentialsFile, src, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := credentialKeysWarning(fs, core.FlavorUpjet); err != nil || got != "" {
		t.Errorf("a new provider: warning %q, error %v, want none", got, err)
	}
}

func TestCredentialKeysWarning(t *testing.T) {
	const (
		head     = "package clients\n\nfunc setup() {\n"
		released = "\tps.Configuration = creds\n}\n"
	)
	for name, tc := range map[string]struct {
		flavor core.Flavor
		src    string
		warns  bool
	}{
		"the line that a release scaffolded": {core.FlavorUpjet, head + released, true},
		"a line that the author changed":     {core.FlavorUpjet, head + "\tps.Configuration = mine(creds)\n}\n", true},
		"only a comment names the function":  {core.FlavorUpjet, head + "\t// CheckCredentialKeys(mg, creds, nil)\n" + released, true},
		"the file calls the function":        {core.FlavorUpjet, head + "\t_ = CheckCredentialKeys(mg, creds, nil)\n" + released, false},
		"the file is missing":                {core.FlavorUpjet, "", false},
		"a native provider":                  {core.FlavorNative, head + released, false},
	} {
		t.Run(name, func(t *testing.T) {
			fs := afero.NewMemMapFs()
			if tc.src != "" {
				if err := afero.WriteFile(fs, credentialsFile, []byte(tc.src), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := credentialKeysWarning(fs, tc.flavor)
			if err != nil {
				t.Fatal(err)
			}
			if warns := strings.Contains(got, credentialsFile); warns != tc.warns {
				t.Errorf("warning = %q, want one: %t", got, tc.warns)
			}
		})
	}
}
