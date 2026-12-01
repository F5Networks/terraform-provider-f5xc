//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package manual

import (
	"context"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/client"
)

// fakeRestAuth implements client.Authenticator backed by an httptest server's HTTP client.
type fakeRestAuth struct {
	httpClient *http.Client
}

// ApplyAuth is a no-op for the fake test authenticator.
//
// Why: Satisfies client.Authenticator without embedding credentials in unit tests.
//
// How: Leaves request headers untouched and returns nil.
//
// Parameters:
//   - req: outgoing HTTP request (unused)
//
// Returns:
//   - error: always nil
func (f *fakeRestAuth) ApplyAuth(_ *http.Request) error { return nil }

// GetClient returns the httptest server's preconfigured TLS HTTP client.
//
// Why: Allows AuthClient.Execute to trust the ephemeral httptest TLS certificate.
//
// How: Returns the stored *http.Client instance.
//
// Parameters:
//   - none
//
// Returns:
//   - *http.Client: HTTP client trusting the local test server
func (f *fakeRestAuth) GetClient() *http.Client { return f.httpClient }

// GetClientData returns an empty string for the fake test authenticator.
//
// Why: Satisfies client.Authenticator without exposing credential data.
//
// How: Returns "".
//
// Parameters:
//   - none
//
// Returns:
//   - string: always empty
func (f *fakeRestAuth) GetClientData() string { return "" }

// newFakeRestAPIClient starts a local TLS server returning status/body and wires it into APIClient.RestClient.
//
// Why: Enables deterministic unit tests of REST-backed manual data sources without live network calls.
//
// How: Starts an httptest.NewTLSServer backed by fakeObjectServer and constructs a client.AuthClient
// pointing at "<server-url>/api".
//
// Parameters:
//   - t: testing handle for cleanup registration
//   - status: HTTP status code returned by the fake server
//   - body: response body returned by the fake server
//
// Returns:
//   - *client.APIClient: API client whose RestClient targets the local server
//   - *fakeObjectServer: fake server recording request paths
func newFakeRestAPIClient(t *testing.T, status int, body string) (*client.APIClient, *fakeObjectServer) {
	t.Helper()
	fake := &fakeObjectServer{status: status, body: body}
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)

	authClient := client.NewAuthClient(srv.URL+"/api", &fakeRestAuth{httpClient: srv.Client()}, "terraform-test/1.0")
	return &client.APIClient{RestClient: authClient}, fake
}

// int64Val converts an int64 into a tftypes.Number value for building test configs.
//
// Why: Simplifies constructing tftypes.Config maps containing schema.Int64Attribute fields.
//
// How: Wraps n in a *big.Float and creates a tftypes.Number value.
//
// Parameters:
//   - n: integer value to convert
//
// Returns:
//   - tftypes.Value: Terraform number value representing n
func int64Val(n int64) tftypes.Value {
	return tftypes.NewValue(tftypes.Number, big.NewFloat(float64(n)))
}

// mobileBaseConfigModel reads the state written by Read into DataSourceF5XCMobileBaseConfigModel.
//
// Why: Avoids repeating state extraction boilerplate across read assertions.
//
// How: Calls resp.State.Get and fails the test immediately if diagnostics report errors.
//
// Parameters:
//   - t: testing handle
//   - resp: datasource.ReadResponse produced by Read
//
// Returns:
//   - DataSourceF5XCMobileBaseConfigModel: decoded state model
func mobileBaseConfigModel(t *testing.T, resp datasource.ReadResponse) DataSourceF5XCMobileBaseConfigModel {
	t.Helper()
	var got DataSourceF5XCMobileBaseConfigModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	return got
}

// TestMobileBaseConfig_Metadata verifies that the type name is "<provider>_mobile_base_config".
func TestMobileBaseConfig_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewDataSourceF5XCMobileBaseConfig().Metadata(
		context.Background(),
		datasource.MetadataRequest{ProviderTypeName: "f5xc"},
		&resp,
	)
	assert.Equal(t, "f5xc_mobile_base_config", resp.TypeName)
}

// TestMobileBaseConfig_Schema verifies all attribute types, required/computed flags, and sensitivity settings.
func TestMobileBaseConfig_Schema(t *testing.T) {
	attrs := dataSourceSchema(t, NewDataSourceF5XCMobileBaseConfig()).Attributes

	tests := []struct {
		key       string
		required  bool
		optional  bool
		computed  bool
		sensitive bool
		check     func(t *testing.T, a schema.Attribute)
	}{
		{key: "namespace", required: true},
		{key: "bot_endpoint_policy", required: true},
		{key: "version", required: true},
		{key: "index", required: true, check: func(t *testing.T, a schema.Attribute) {
			intAttr, ok := a.(schema.Int64Attribute)
			require.True(t, ok, "index must be Int64Attribute, got %T", a)
			assert.NotEmpty(t, intAttr.Validators, "index must have >= 1 validator")
		}},
		{key: "id", computed: true},
		{key: "name", computed: true},
		{key: "content", computed: true, sensitive: false},
	}

	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			a, ok := attrs[tc.key]
			require.True(t, ok, "missing attribute %q", tc.key)
			assert.Equal(t, tc.required, a.IsRequired(), "Required")
			assert.Equal(t, tc.optional, a.IsOptional(), "Optional")
			assert.Equal(t, tc.computed, a.IsComputed(), "Computed")
			assert.Equal(t, tc.sensitive, a.IsSensitive(), "Sensitive")
			if tc.check != nil {
				tc.check(t, a)
			}
		})
	}

	t.Run("timeouts", func(t *testing.T) {
		assert.Contains(t, attrs, "timeouts")
	})
	t.Run("no-extra-attributes", func(t *testing.T) {
		assert.Len(t, attrs, len(tests)+1)
	})
}

// TestMobileBaseConfig_Configure verifies that Configure accepts nil and *client.APIClient,
// and rejects invalid types with an error diagnostic.
func TestMobileBaseConfig_Configure(t *testing.T) {
	for _, tc := range configureCases {
		t.Run(tc.name, func(t *testing.T) {
			var resp datasource.ConfigureResponse
			NewDataSourceF5XCMobileBaseConfig().(datasource.DataSourceWithConfigure).Configure(
				context.Background(),
				datasource.ConfigureRequest{ProviderData: tc.providerData},
				&resp,
			)

			assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
			if tc.wantErr {
				assert.Equal(t, "Unexpected Data Source Configure Type", resp.Diagnostics.Errors()[0].Summary())
			}
		})
	}
}

// TestBuildMobileBaseConfigURL verifies URL normalization and path escaping.
func TestBuildMobileBaseConfigURL(t *testing.T) {
	tests := []struct {
		name      string
		baseURL   string
		namespace string
		policy    string
		version   string
		index     int64
		want      string
	}{
		{
			name:      "standard-api-base-url",
			baseURL:   "https://tenant.console.ves.volterra.io/api",
			namespace: "non-zt-ent",
			policy:    "endpoint-mobile-4-23-5",
			version:   "v1",
			index:     1,
			want:      "https://tenant.console.ves.volterra.io/api/shape/bot/namespaces/non-zt-ent/bot_endpoint_policy/endpoint-mobile-4-23-5/versions/v1/mobile_base_config/1",
		},
		{
			name:      "trailing-slash-on-api-url",
			baseURL:   "https://tenant.console.ves.volterra.io/api/",
			namespace: "default",
			policy:    "my-policy",
			version:   "v2",
			index:     2,
			want:      "https://tenant.console.ves.volterra.io/api/shape/bot/namespaces/default/bot_endpoint_policy/my-policy/versions/v2/mobile_base_config/2",
		},
		{
			name:      "base-url-without-api-suffix",
			baseURL:   "https://tenant.console.ves.volterra.io",
			namespace: "default",
			policy:    "my-policy",
			version:   "v1",
			index:     1,
			want:      "https://tenant.console.ves.volterra.io/api/shape/bot/namespaces/default/bot_endpoint_policy/my-policy/versions/v1/mobile_base_config/1",
		},
		{
			name:      "path-segment-escaping",
			baseURL:   "https://tenant.console.ves.volterra.io/api",
			namespace: "ns/a",
			policy:    "pol icy",
			version:   "v1.0",
			index:     3,
			want:      "https://tenant.console.ves.volterra.io/api/shape/bot/namespaces/ns%2Fa/bot_endpoint_policy/pol%20icy/versions/v1.0/mobile_base_config/3",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildMobileBaseConfigURL(tc.baseURL, tc.namespace, tc.policy, tc.version, tc.index)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestMobileBaseConfig_Read_OK verifies that a 200 download response is mapped to state
// and hits the exact Bot Defense sub-resource path.
func TestMobileBaseConfig_Read_OK(t *testing.T) {
	body := `{"name":"base_config_endpoint-mobile-4-23-5_v1.0_android.json","content":"eyJmb28iOiJiYXIifQ=="}`
	c, fake := newFakeRestAPIClient(t, http.StatusOK, body)

	cfg := map[string]tftypes.Value{
		"namespace":           strVal("non-zt-ent"),
		"bot_endpoint_policy": strVal("endpoint-mobile-4-23-5"),
		"version":             strVal("v1"),
		"index":               int64Val(1),
	}

	resp := readDataSource(t, NewDataSourceF5XCMobileBaseConfig().(datasource.DataSourceWithConfigure), c, cfg)

	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	assert.Equal(
		t,
		[]string{"/api/shape/bot/namespaces/non-zt-ent/bot_endpoint_policy/endpoint-mobile-4-23-5/versions/v1/mobile_base_config/1"},
		fake.requestPaths(),
	)

	got := mobileBaseConfigModel(t, resp)
	assert.Equal(t, "non-zt-ent/endpoint-mobile-4-23-5/v1/1", got.Id.ValueString())
	assert.Equal(t, "non-zt-ent", got.Namespace.ValueString())
	assert.Equal(t, "endpoint-mobile-4-23-5", got.BotEndpointPolicy.ValueString())
	assert.Equal(t, "v1", got.Version.ValueString())
	assert.Equal(t, int64(1), got.Index.ValueInt64())
	assert.Equal(t, "base_config_endpoint-mobile-4-23-5_v1.0_android.json", got.Name.ValueString())
	assert.Equal(t, "eyJmb28iOiJiYXIifQ==", got.Content.ValueString())
}

// TestMobileBaseConfig_Read_Errors verifies error diagnostics and ensures state remains null on failure.
func TestMobileBaseConfig_Read_Errors(t *testing.T) {
	cfg := map[string]tftypes.Value{
		"namespace":           strVal("non-zt-ent"),
		"bot_endpoint_policy": strVal("endpoint-mobile-4-23-5"),
		"version":             strVal("v1"),
		"index":               int64Val(1),
	}

	t.Run("nil-rest-client", func(t *testing.T) {
		resp := readDataSource(t, NewDataSourceF5XCMobileBaseConfig().(datasource.DataSourceWithConfigure), &client.APIClient{}, cfg)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Client Error", resp.Diagnostics.Errors()[0].Summary())
		assert.True(t, resp.State.Raw.IsNull(), "state must not be set on error")
	})

	tests := []struct {
		name        string
		status      int
		body        string
		wantSummary string
	}{
		{name: "403-forbidden", status: http.StatusForbidden, body: "", wantSummary: "Client Error"},
		{name: "404-not-found", status: http.StatusNotFound, body: `{"code":5,"message":"not found"}`, wantSummary: "Client Error"},
		{name: "500-server-error", status: http.StatusInternalServerError, body: `{"code":13,"message":"internal error"}`, wantSummary: "Client Error"},
		{name: "invalid-json", status: http.StatusOK, body: `{not json`, wantSummary: "Parsing Error"},
		{name: "empty-response-fields", status: http.StatusOK, body: `{}`, wantSummary: "Parsing Error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newFakeRestAPIClient(t, tc.status, tc.body)

			resp := readDataSource(t, NewDataSourceF5XCMobileBaseConfig().(datasource.DataSourceWithConfigure), c, cfg)

			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, tc.wantSummary, resp.Diagnostics.Errors()[0].Summary())
			assert.True(t, resp.State.Raw.IsNull(), "state must not be set on error")
		})
	}
}
