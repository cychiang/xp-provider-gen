package clients

import (
	"strings"
	"testing"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	namespacedapis "github.com/xpg-e2e/provider-acme/apis/namespaced"
	corev1alpha1 "github.com/xpg-e2e/provider-acme/apis/namespaced/core/v1alpha1"
	"github.com/xpg-e2e/provider-acme/apis/namespaced/v1beta1"
)

// A namespaced ProviderConfig may only use credentials of its own namespace,
// also when it was stored before the CRD refused the other sources.
func TestOnlyClusterProviderConfigReadsThePod(t *testing.T) {
	const ns, name = "team-a", "default"
	s := runtime.NewScheme()
	if err := namespacedapis.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	for source, refused := range map[xpv2.CredentialsSource]bool{
		xpv2.CredentialsSourceNone:        false,
		xpv2.CredentialsSourceSecret:      false,
		xpv2.CredentialsSourceEnvironment: true,
		xpv2.CredentialsSourceFilesystem:  true,
	} {
		spec := v1beta1.ProviderConfigSpec{Credentials: v1beta1.ProviderCredentials{Source: source}}
		kube := fake.NewClientBuilder().WithScheme(s).WithObjects(
			&v1beta1.ProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Spec: spec},
			// The API server ignores the namespace of a cluster-scoped kind. The fake client does not.
			&v1beta1.ClusterProviderConfig{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}, Spec: spec},
		).Build()
		resolve := func(kind string) error {
			mg := &corev1alpha1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, UID: "1"}}
			mg.SetGroupVersionKind(corev1alpha1.ConfigMap_GroupVersionKind)
			mg.SetProviderConfigReference(&xpv2.ProviderConfigReference{Name: name, Kind: kind})
			_, err := resolveProviderConfig(t.Context(), kube, mg)
			return err
		}
		if err := resolve("ClusterProviderConfig"); err != nil {
			t.Errorf("ClusterProviderConfig with source %s: %v", source, err)
		}
		err := resolve("ProviderConfig")
		if refused && (err == nil || !strings.Contains(err.Error(), "cannot use the source "+string(source))) {
			t.Errorf("ProviderConfig with source %s: got error %v, want a refusal", source, err)
		}
		if !refused && err != nil {
			t.Errorf("ProviderConfig with source %s: %v", source, err)
		}
	}
}

func TestCheckCredentialKeys(t *testing.T) {
	creds := map[string]any{"token": "a-secret", "config_path": "a-secret"}
	for name, tc := range map[string]struct {
		kind    string
		allowed []string
		refused string
	}{
		"nothing allowed":  {"ProviderConfig", nil, `"config_path"`},
		"one key too many": {"ProviderConfig", []string{"token"}, `"config_path"`},
		"all allowed":      {"ProviderConfig", []string{"token", "config_path"}, ""},
		"cluster-scoped":   {"ClusterProviderConfig", nil, ""},
	} {
		mg := &corev1alpha1.ConfigMap{}
		mg.SetProviderConfigReference(&xpv2.ProviderConfigReference{Name: "default", Kind: tc.kind})
		err := CheckCredentialKeys(mg, creds, tc.allowed)
		if tc.refused == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.refused) || strings.Contains(err.Error(), "a-secret") {
			t.Errorf("%s: got error %v, want one that names %s and no value", name, err, tc.refused)
		}
	}
}
