package config

import (
	"context"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/upjet/v2/pkg/terraform"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/xpg-e2e/provider-acme/apis/namespaced/core/v1alpha1"
)

type countingLogger struct {
	logging.Logger
	lines *int
}

func (l countingLogger) Info(string, ...any) { *l.lines++ }

// The provider says once per resource that it ignores initProvider, and again
// only when the resource sets the field anew.
func TestLogIgnoredInitProvider(t *testing.T) {
	lines, setups := 0, 0
	setup := LogIgnoredInitProvider(countingLogger{logging.NewNopLogger(), &lines},
		func(context.Context, client.Client, resource.Managed) (terraform.Setup, error) {
			setups++
			return terraform.Setup{}, nil
		})
	value := "1"
	withInit := func(uid string, set bool) *v1alpha1.ConfigMap {
		mg := &v1alpha1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "example", UID: types.UID(uid)}}
		if set {
			mg.Spec.InitProvider.Data = map[string]*string{"once": &value}
		}
		return mg
	}
	for i, step := range []struct {
		uid  string
		set  bool
		want int
	}{{"a", false, 0}, {"a", true, 1}, {"a", true, 1}, {"b", true, 2}, {"a", false, 2}, {"a", true, 3}} {
		if _, err := setup(t.Context(), nil, withInit(step.uid, step.set)); err != nil {
			t.Fatal(err)
		}
		if lines != step.want || setups != i+1 {
			t.Errorf("step %d: %d lines and %d setups, want %d and %d", i, lines, setups, step.want, i+1)
		}
	}
}
