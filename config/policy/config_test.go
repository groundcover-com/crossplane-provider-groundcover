package policy_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/pkg/logging"
	"github.com/crossplane/crossplane-runtime/pkg/meta"
	"github.com/crossplane/crossplane-runtime/pkg/resource"
	"github.com/crossplane/upjet/pkg/controller"
	"github.com/crossplane/upjet/pkg/terraform"
	"github.com/groundcover-com/terraform-provider-groundcover/pkg/tfprovider"
	"sigs.k8s.io/controller-runtime/pkg/client"

	rbac "github.com/groundcover-com/crossplane-provider-groundcover/apis/rbac/v1alpha1"
	"github.com/groundcover-com/crossplane-provider-groundcover/config"
)

func TestPolicyFeaturePermissionsUpdate(t *testing.T) {
	const id = "0b32b973-9118-4aa8-8588-9d2272082df6"
	cfg := config.GetProvider().Resources["groundcover_policy"]

	for _, tc := range []struct {
		name string
		spec string
		want string // JSON value on PUT, or empty if the key must be omitted
	}{
		{"omit", `{"forProvider":{"name":"renamed","role":{"read":"read"}}}`, ""},
		{"replace", `{"forProvider":{"name":"policy","role":{"read":"read"},"featurePermissions":{"monitors":"view"}}}`, `{"monitors":"view"}`},
		{"clear", `{"forProvider":{"name":"policy","role":{"read":"read"},"featurePermissions":{}}}`, "{}"},
		{"clear after init", `{"initProvider":{"featurePermissions":{"migrations":"edit"}},"forProvider":{"name":"policy","role":{"read":"read"},"featurePermissions":{}}}`, "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := map[string]any{
				"uuid": id, "name": "policy", "role": map[string]string{"read": "read"},
				"revisionNumber": 1, "readOnly": false,
				"featurePermissions": map[string]string{"migrations": "edit"},
			}
			var updates []string
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/rbac/policy/{id}", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if err := json.NewEncoder(w).Encode(state); err != nil {
					t.Errorf("write GET response: %v", err)
				}
			})
			mux.HandleFunc("PUT /api/rbac/policy/{id}", func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				updates = append(updates, string(body["featurePermissions"]))
				for _, field := range []string{"name", "featurePermissions"} {
					if value, ok := body[field]; ok {
						state[field] = value
					}
				}
				state["revisionNumber"] = 2
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				if err := json.NewEncoder(w).Encode(state); err != nil {
					t.Errorf("write PUT response: %v", err)
				}
			})
			server := httptest.NewServer(mux)
			defer server.Close()

			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			p := &rbac.Policy{}
			check(json.Unmarshal([]byte(tc.spec), &p.Spec))
			p.SetManagementPolicies([]xpv1.ManagementAction{xpv1.ManagementActionAll})
			meta.SetExternalName(p, id)
			check(p.SetObservation(map[string]any{"id": id, "name": "policy", "role": map[string]string{"read": "read"}}))
			logger := logging.NewNopLogger()
			setup := func(context.Context, client.Client, resource.Managed) (terraform.Setup, error) {
				return terraform.Setup{
					FrameworkProvider: tfprovider.New("test")(),
					Configuration:     map[string]any{"api_url": server.URL, "api_key": "test", "backend_id": "test"},
				}, nil
			}
			connector := controller.NewTerraformPluginFrameworkConnector(nil, setup, cfg, controller.NewOperationStore(logger),
				controller.WithTerraformPluginFrameworkLogger(logger), controller.WithTerraformPluginFrameworkManagementPolicies(true))
			ctx := t.Context()
			external, err := connector.Connect(ctx, p)
			check(err)
			observed, err := external.Observe(ctx, p)
			check(err)
			if observed.ResourceUpToDate {
				t.Fatal("expected an update")
			}
			// Reconnect after a controller write to exercise Kubernetes serialization and late initialization.
			data, err := json.Marshal(p)
			check(err)
			p = &rbac.Policy{}
			check(json.Unmarshal(data, p))
			external, err = connector.Connect(ctx, p)
			check(err)
			observed, err = external.Observe(ctx, p)
			check(err)
			if observed.ResourceUpToDate {
				t.Fatal("update lost after reloading the policy")
			}
			_, err = external.Update(ctx, p)
			check(err)
			if !slices.Equal(updates, []string{tc.want}) {
				t.Fatalf("PUT featurePermissions = %q, want [%q]", updates, tc.want)
			}
			observed, err = external.Observe(ctx, p)
			check(err)
			if !observed.ResourceUpToDate {
				t.Fatal("policy still differs after update")
			}
		})
	}
}
