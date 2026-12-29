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
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cychiang/xp-provider-gen/pkg/versions"
)

// moduleProxy serves modules to the real go command from files: it maps
// "path version" to the module's requirements, each also "path version".
func moduleProxy(t *testing.T, modules map[string][]string) {
	t.Helper()
	proxy := t.TempDir()
	for mod, requires := range modules {
		path, version, _ := strings.Cut(mod, " ")
		goMod := "module " + path + "\n\ngo 1.21\n"
		for _, r := range requires {
			goMod += "\nrequire " + r + "\n"
		}
		base := filepath.Join(proxy, path, "@v", version)
		if err := os.MkdirAll(filepath.Dir(base), 0o750); err != nil {
			t.Fatal(err)
		}
		var archive strings.Builder
		z := zip.NewWriter(&archive)
		for name, content := range map[string]string{"go.mod": goMod, "p.go": "package p\n"} {
			w, err := z.Create(path + "@" + version + "/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		for ext, content := range map[string]string{
			".info": `{"Version":"` + version + `"}`, ".mod": goMod, ".zip": archive.String(),
		} {
			if err := os.WriteFile(base+ext, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("GOPROXY", "file://"+filepath.ToSlash(proxy))
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOFLAGS", "-modcacherw")
	t.Setenv("GOWORK", "")
	t.Setenv("GOMODCACHE", t.TempDir())
}

func TestRaiseDependenciesNeverLowersOne(t *testing.T) {
	const (
		api, client, runtime, added = "example.com/api", "example.com/client", "example.com/runtime", "example.com/added"
		author                      = "example.com/author"
		beta                        = "v0.38.0-beta.0"
		pinned                      = "v0.37.2"
	)
	moduleProxy(t, map[string][]string{
		api + " v0.37.2": nil,
		api + " " + beta: nil,
		// client comes after api, and its manifest version requires the older api.
		client + " v0.36.0":  nil,
		client + " v0.37.2":  {api + " v0.37.2"},
		client + " " + beta:  {api + " " + beta},
		runtime + " v0.24.0": nil,
		runtime + " v0.25.0": {client + " v0.37.2"},
		added + " v1.0.0":    nil,
		author + " v1.0.0":   {api + " v0.37.2", client + " v0.36.0"},
		author + " v1.1.0":   {api + " " + beta, client + " v0.36.0"},
	})
	t.Chdir(t.TempDir())
	goMod := "module example.com/provider\n\ngo 1.21\n\nrequire (\n\t" +
		strings.Join([]string{api + " " + beta, author + " v1.1.0", client + " v0.36.0", runtime + " v0.24.0"}, "\n\t") + "\n)\n"
	if err := os.WriteFile("go.mod", []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	// A provider may be part of a workspace.
	if err := os.WriteFile("go.work", []byte("go 1.21\n\nuse .\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := []versions.Dependency{
		{Module: api, Version: pinned},
		{Module: client, Version: pinned},
		{Module: runtime, Version: "v0.25.0"},
		{Module: added, Version: "v1.0.0"},
	}

	out := captureStdout(t, func() {
		if err := raiseDependencies(t.Context(), deps); err != nil {
			t.Fatal(err)
		}
	})
	if want := "Kept " + api + " " + beta + ": it is newer than v0.37.2"; !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
	if n := strings.Count(out, "Kept "); n != 1 {
		t.Errorf("names %d dependencies as kept, want 1:\n%s", n, out)
	}
	for mod, want := range map[string]string{
		api: beta, author: "v1.1.0", client: pinned, runtime: "v0.25.0", added: "v1.0.0",
	} {
		got, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Version}}", mod).Output()
		if err != nil {
			t.Fatalf("go list -m %s: %v", mod, err)
		}
		if v := strings.TrimSpace(string(got)); v != want {
			t.Errorf("%s ends at %s, want %s", mod, v, want)
		}
	}

	first, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	captureStdout(t, func() {
		if err := raiseDependencies(t.Context(), deps); err != nil {
			t.Fatal(err)
		}
	})
	if second, err := os.ReadFile("go.mod"); err != nil || string(second) != string(first) {
		t.Errorf("a second run changed go.mod (err %v):\n%s\nwas\n%s", err, second, first)
	}
}
