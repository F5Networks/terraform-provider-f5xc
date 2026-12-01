//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package resource

import (
	"context"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ves_io_schema "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema"
	ves_io_schema_views_cdn_loadbalancer "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/views/cdn_loadbalancer"
	ves_io_schema_views_common_waf "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/views/common_waf"
	ves_io_schema_views_http_loadbalancer "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/views/http_loadbalancer"
)

// buildHttpLBJwtValidationObject constructs an HttpLoadbalancer jwt_validation types.Object with cleartext JWKS.
//
// Why: Parameterizes HTTP load balancer Plan and State fixtures for testing NeedsStateHealing on
// jwt_validation.jwks_configuration_choice.jwks_config.cleartext.
//
// How: Populates action, target, token_location, and jwks_configuration_choice using the generated
// AttributeMaps and default null values.
//
// Parameters:
//   - ctx: context for attribute conversion
//   - t: active Go test handle
//   - cleartext: JWKS JSON string for jwks_config.cleartext
//
// Returns:
//   - types.Object: valid jwt_validation object conforming to HttpLoadbalancerJwtValidationModelAttributeMap
func buildHttpLBJwtValidationObject(ctx context.Context, t *testing.T, cleartext string) types.Object {
	t.Helper()

	actionChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationActionActionChoiceModelAttributeMap, map[string]attr.Value{
		"block": types.BoolValue(true),
	})
	action := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationActionModelAttributeMap, map[string]attr.Value{
		"action_choice": actionChoice,
	})
	targetChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationTargetTargetModelAttributeMap, map[string]attr.Value{
		"all_endpoint": types.BoolValue(true),
	})
	target := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationTargetModelAttributeMap, map[string]attr.Value{
		"target_choice": targetChoice,
	})
	tokenLocChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationTokenLocationTokenLocationModelAttributeMap, map[string]attr.Value{
		"bearer_token": types.BoolValue(true),
	})
	tokenLoc := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationTokenLocationModelAttributeMap, map[string]attr.Value{
		"token_location_choice": tokenLocChoice,
	})
	jwksConfig := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationJwksConfigurationJwksConfigModelAttributeMap, map[string]attr.Value{
		"cleartext": types.StringValue(cleartext),
	})
	jwksChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationJwksConfigurationModelAttributeMap, map[string]attr.Value{
		"authorization_server": types.ObjectNull(HttpLoadbalancerJwtValidationJwksConfigurationAuthorizationServerModelAttributeMap),
		"jwks_config":          jwksConfig,
	})

	return buildObjectFromDefaults(ctx, t, HttpLoadbalancerJwtValidationModelAttributeMap, map[string]attr.Value{
		"action":                    action,
		"jwks_configuration_choice": jwksChoice,
		"target":                    target,
		"token_location":            tokenLoc,
	})
}

// buildCdnLBJwtValidationObject constructs a CdnLoadbalancer jwt_validation types.Object with cleartext JWKS.
//
// Why: Parameterizes CDN load balancer Plan and State fixtures for testing NeedsStateHealing on
// jwt_validation.jwks_configuration_choice.jwks_config.cleartext.
//
// How: Populates action, target, token_location, and jwks_configuration_choice using the generated
// CDN load balancer AttributeMaps and default null values.
//
// Parameters:
//   - ctx: context for attribute conversion
//   - t: active Go test handle
//   - cleartext: JWKS JSON string for jwks_config.cleartext
//
// Returns:
//   - types.Object: valid jwt_validation object conforming to CdnLoadbalancerJwtValidationModelAttributeMap
func buildCdnLBJwtValidationObject(ctx context.Context, t *testing.T, cleartext string) types.Object {
	t.Helper()

	actionChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationActionActionChoiceModelAttributeMap, map[string]attr.Value{
		"block": types.BoolValue(true),
	})
	action := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationActionModelAttributeMap, map[string]attr.Value{
		"action_choice": actionChoice,
	})
	targetChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationTargetTargetModelAttributeMap, map[string]attr.Value{
		"base_paths": buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationTargetTargetBasePathsModelAttributeMap, map[string]attr.Value{
			"base_paths": types.ListValueMust(types.StringType, []attr.Value{types.StringValue("/")}),
		}),
	})
	target := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationTargetModelAttributeMap, map[string]attr.Value{
		"target_choice": targetChoice,
	})
	tokenLocChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationTokenLocationTokenLocationModelAttributeMap, map[string]attr.Value{
		"bearer_token": types.BoolValue(true),
	})
	tokenLoc := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationTokenLocationModelAttributeMap, map[string]attr.Value{
		"token_location_choice": tokenLocChoice,
	})
	jwksConfig := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationJwksConfigurationJwksConfigModelAttributeMap, map[string]attr.Value{
		"cleartext": types.StringValue(cleartext),
	})
	jwksChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationJwksConfigurationModelAttributeMap, map[string]attr.Value{
		"authorization_server": types.ObjectNull(CdnLoadbalancerJwtValidationJwksConfigurationAuthorizationServerModelAttributeMap),
		"jwks_config":          jwksConfig,
	})

	return buildObjectFromDefaults(ctx, t, CdnLoadbalancerJwtValidationModelAttributeMap, map[string]attr.Value{
		"action":                    action,
		"jwks_configuration_choice": jwksChoice,
		"target":                    target,
		"token_location":            tokenLoc,
	})
}

// buildMinimalHttpLBState creates a tfsdk.State for ResourceF5XCHttpLoadbalancer with metadata and timeouts initialized.
//
// Why: Centralizes base HttpLoadbalancer fixture creation for both JWT validation and api_testing tests.
//
// How: Starts from newNullSchemaState and sets name, namespace, uid, description, domains, and timeouts.
//
// Parameters:
//   - ctx: context for attribute conversion
//   - t: active Go test handle
//   - s: HttpLoadbalancer resource schema
//   - description: metadata description value
//
// Returns:
//   - tfsdk.State: minimal initialized HttpLoadbalancer state
func buildMinimalHttpLBState(ctx context.Context, t *testing.T, s schema.Schema, description string) tfsdk.State {
	t.Helper()

	state := newNullSchemaState(ctx, t, s)
	domains := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("app.example.com")})
	require.False(t, state.SetAttribute(ctx, path.Root("name"), types.StringValue("example-http-lb")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("namespace"), types.StringValue("default")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("uid"), types.StringValue("http-lb-uid-1")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("description"), types.StringValue(description)).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("domains"), domains).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("timeouts"), stateHealingTestTimeouts()).HasError())
	return state
}

// buildMinimalCdnLBState creates a tfsdk.State for ResourceF5XCCdnLoadbalancer with metadata and timeouts initialized.
//
// Why: Centralizes base CdnLoadbalancer fixture creation for JWT validation and response_headers_to_add tests.
//
// How: Starts from newNullSchemaState and sets name, namespace, uid, description, domains, and timeouts.
//
// Parameters:
//   - ctx: context for attribute conversion
//   - t: active Go test handle
//   - s: CdnLoadbalancer resource schema
//   - description: metadata description value
//
// Returns:
//   - tfsdk.State: minimal initialized CdnLoadbalancer state
func buildMinimalCdnLBState(ctx context.Context, t *testing.T, s schema.Schema, description string) tfsdk.State {
	t.Helper()

	state := newNullSchemaState(ctx, t, s)
	domains := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("cdn.example.com")})
	require.False(t, state.SetAttribute(ctx, path.Root("name"), types.StringValue("example-cdn-lb")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("namespace"), types.StringValue("default")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("uid"), types.StringValue("cdn-lb-uid-1")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("description"), types.StringValue(description)).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("domains"), domains).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("timeouts"), stateHealingTestTimeouts()).HasError())
	return state
}

// makeMockJWTValidationSpec constructs a common_waf JWTValidation protobuf message with the specified cleartext value.
//
// Why: Both HttpLoadbalancer and CdnLoadbalancer reuse the shared common_waf.JWTValidation protobuf
// structure in mock API responses.
//
// How: Populates Action, Target, TokenLocation, and JwksConfig.Cleartext with apiCleartext.
//
// Parameters:
//   - apiCleartext: value returned by mock API (e.g. "Redacted", "********")
//
// Returns:
//   - *ves_io_schema_views_common_waf.JWTValidation: protobuf message ready for GetSpecType
func makeMockJWTValidationSpec(apiCleartext string, useBasePathsTarget bool) *ves_io_schema_views_common_waf.JWTValidation {
	target := &ves_io_schema_views_common_waf.Target{
		Target: &ves_io_schema_views_common_waf.Target_AllEndpoint{
			AllEndpoint: &ves_io_schema.Empty{},
		},
	}
	if useBasePathsTarget {
		target.Target = &ves_io_schema_views_common_waf.Target_BasePaths{
			BasePaths: &ves_io_schema_views_common_waf.BasePathsType{
				BasePaths: []string{"/"},
			},
		}
	}
	return &ves_io_schema_views_common_waf.JWTValidation{
		Action: &ves_io_schema.Action{
			ActionChoice: &ves_io_schema.Action_Block{
				Block: &ves_io_schema.Empty{},
			},
		},
		Target: target,
		TokenLocation: &ves_io_schema_views_common_waf.TokenLocation{
			TokenLocation: &ves_io_schema_views_common_waf.TokenLocation_BearerToken{
				BearerToken: &ves_io_schema.Empty{},
			},
		},
		JwksConfiguration: &ves_io_schema_views_common_waf.JWTValidation_JwksConfig{
			JwksConfig: &ves_io_schema_views_common_waf.JWKS{
				Cleartext: apiCleartext,
			},
		},
	}
}

// TestResourceF5XCHttpLoadbalancer_JwtValidationCleartextHealing verifies state healing for
// f5xc_http_loadbalancer jwt_validation.jwks_configuration_choice.jwks_config.cleartext.
//
// Why: Reproduces the live audit finding where F5 XC masks cleartext JWKS payloads with
// "Redacted", "[redacted]", or asterisks on Create, Read, and Update responses.
//
// How: Runs Create, Read, and Update against a mock HttpLoadbalancer API returning each redaction
// variant and asserts the user's cleartext JWKS is preserved across all three operations.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCHttpLoadbalancer_JwtValidationCleartextHealing(t *testing.T) {
	ctx := context.Background()
	jwksV1 := `{"keys":[{"kty":"RSA","kid":"http-k1"}]}`
	jwksV2 := `{"keys":[{"kty":"RSA","kid":"http-k2"}]}`

	for _, mask := range []string{"Redacted", "[redacted]", "********", ""} {
		t.Run("mask-"+mask, func(t *testing.T) {
			if mask == "" {
				t.Log("testing empty string cleartext response")
			}
			currentDesc := "created"
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					currentDesc = "created"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_http_loadbalancer.CreateResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-http-lb", Namespace: "default", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "http-lb-uid-1"},
						Spec: &ves_io_schema_views_http_loadbalancer.GetSpecType{
							Domains:       []string{"app.example.com"},
							JwtValidation: makeMockJWTValidationSpec(mask, false),
						},
					})
				case http.MethodPut:
					currentDesc = "updated"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_http_loadbalancer.ReplaceResponse{})
				case http.MethodGet:
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_http_loadbalancer.GetResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-http-lb", Namespace: "default", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "http-lb-uid-1"},
						Spec: &ves_io_schema_views_http_loadbalancer.GetSpecType{
							Domains:       []string{"app.example.com"},
							JwtValidation: makeMockJWTValidationSpec(mask, false),
						},
					})
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})

			res := &ResourceF5XCHttpLoadbalancer{client: newStateHealingMockClient(t, handler)}
			var schemaResp resource.SchemaResponse
			res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			cleartextPath := path.Root("jwt_validation").AtName("jwks_configuration_choice").AtName("jwks_config").AtName("cleartext")

			createState := buildMinimalHttpLBState(ctx, t, schemaResp.Schema, "created")
			require.False(t, createState.SetAttribute(ctx, path.Root("jwt_validation"), buildHttpLBJwtValidationObject(ctx, t, jwksV1)).HasError())

			var createResp resource.CreateResponse
			createResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Create(ctx, resource.CreateRequest{
				Plan:   tfsdk.Plan(createState),
				Config: tfsdk.Config(createState),
			}, &createResp)
			require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

			var gotCreate types.String
			require.False(t, createResp.State.GetAttribute(ctx, cleartextPath, &gotCreate).HasError())
			assert.Equal(t, jwksV1, gotCreate.ValueString())

			var readResp resource.ReadResponse
			readResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
			require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

			var gotRead types.String
			require.False(t, readResp.State.GetAttribute(ctx, cleartextPath, &gotRead).HasError())
			assert.Equal(t, jwksV1, gotRead.ValueString())

			updateState := buildMinimalHttpLBState(ctx, t, schemaResp.Schema, "updated")
			require.False(t, updateState.SetAttribute(ctx, path.Root("jwt_validation"), buildHttpLBJwtValidationObject(ctx, t, jwksV2)).HasError())

			var updateResp resource.UpdateResponse
			updateResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Update(ctx, resource.UpdateRequest{
				State:  readResp.State,
				Plan:   tfsdk.Plan(updateState),
				Config: tfsdk.Config(updateState),
			}, &updateResp)
			require.False(t, updateResp.Diagnostics.HasError(), "Update diagnostics: %v", updateResp.Diagnostics)

			var gotUpdate types.String
			require.False(t, updateResp.State.GetAttribute(ctx, cleartextPath, &gotUpdate).HasError())
			assert.Equal(t, jwksV2, gotUpdate.ValueString())
		})
	}
}

// TestResourceF5XCCdnLoadbalancer_JwtValidationCleartextHealing verifies state healing for
// f5xc_cdn_loadbalancer jwt_validation.jwks_configuration_choice.jwks_config.cleartext.
//
// Why: Ensures CDN load balancer shares identical field-level cleartext healing semantics with
// HTTP load balancer across Create, Read, and Update.
//
// How: Runs Create, Read, and Update against a mock CdnLoadbalancer API handler returning
// "Redacted" and "********", verifying prior Plan/State cleartext preservation.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCCdnLoadbalancer_JwtValidationCleartextHealing(t *testing.T) {
	ctx := context.Background()
	jwksV1 := `{"keys":[{"kty":"RSA","kid":"cdn-k1"}]}`
	jwksV2 := `{"keys":[{"kty":"RSA","kid":"cdn-k2"}]}`

	for _, mask := range []string{"Redacted", "********"} {
		t.Run("mask-"+mask, func(t *testing.T) {
			currentDesc := "created"
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					currentDesc = "created"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_cdn_loadbalancer.CreateResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-cdn-lb", Namespace: "default", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "cdn-lb-uid-1"},
						Spec: &ves_io_schema_views_cdn_loadbalancer.GetSpecType{
							Domains:       []string{"cdn.example.com"},
							JwtValidation: makeMockJWTValidationSpec(mask, true),
						},
					})
				case http.MethodPut:
					currentDesc = "updated"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_cdn_loadbalancer.ReplaceResponse{})
				case http.MethodGet:
					writeStateHealingProtoJSON(t, w, &ves_io_schema_views_cdn_loadbalancer.GetResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-cdn-lb", Namespace: "default", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "cdn-lb-uid-1"},
						Spec: &ves_io_schema_views_cdn_loadbalancer.GetSpecType{
							Domains:       []string{"cdn.example.com"},
							JwtValidation: makeMockJWTValidationSpec(mask, true),
						},
					})
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})

			res := &ResourceF5XCCdnLoadbalancer{client: newStateHealingMockClient(t, handler)}
			var schemaResp resource.SchemaResponse
			res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			cleartextPath := path.Root("jwt_validation").AtName("jwks_configuration_choice").AtName("jwks_config").AtName("cleartext")

			createState := buildMinimalCdnLBState(ctx, t, schemaResp.Schema, "created")
			require.False(t, createState.SetAttribute(ctx, path.Root("jwt_validation"), buildCdnLBJwtValidationObject(ctx, t, jwksV1)).HasError())

			var createResp resource.CreateResponse
			createResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Create(ctx, resource.CreateRequest{
				Plan:   tfsdk.Plan(createState),
				Config: tfsdk.Config(createState),
			}, &createResp)
			require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

			var gotCreate types.String
			require.False(t, createResp.State.GetAttribute(ctx, cleartextPath, &gotCreate).HasError())
			assert.Equal(t, jwksV1, gotCreate.ValueString())

			var readResp resource.ReadResponse
			readResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
			require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

			var gotRead types.String
			require.False(t, readResp.State.GetAttribute(ctx, cleartextPath, &gotRead).HasError())
			assert.Equal(t, jwksV1, gotRead.ValueString())

			updateState := buildMinimalCdnLBState(ctx, t, schemaResp.Schema, "updated")
			require.False(t, updateState.SetAttribute(ctx, path.Root("jwt_validation"), buildCdnLBJwtValidationObject(ctx, t, jwksV2)).HasError())

			var updateResp resource.UpdateResponse
			updateResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Update(ctx, resource.UpdateRequest{
				State:  readResp.State,
				Plan:   tfsdk.Plan(updateState),
				Config: tfsdk.Config(updateState),
			}, &updateResp)
			require.False(t, updateResp.Diagnostics.HasError(), "Update diagnostics: %v", updateResp.Diagnostics)

			var gotUpdate types.String
			require.False(t, updateResp.State.GetAttribute(ctx, cleartextPath, &gotUpdate).HasError())
			assert.Equal(t, jwksV2, gotUpdate.ValueString())
		})
	}
}

// TestResourceF5XCHttpLoadbalancer_ApiTestingSecretContainerHealing verifies SecretType nil-stripping
// state healing inside the nested list api_testing.domains[].credentials[].basic_auth.password.
//
// Why: Ensures list-indexed state healing restores secret_info_choice when the API strips the
// OneOf secret container to nil in Create and Read responses for HTTP load balancers.
//
// How: Configures api_testing.domains[0].credentials[0] with basic_auth.password.clear_secret_info.url,
// mocks the API to return Password.SecretInfoOneof = nil, and checks state preservation on Create and Read.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCHttpLoadbalancer_ApiTestingSecretContainerHealing(t *testing.T) {
	ctx := context.Background()
	secretURL := "string:///" + base64.StdEncoding.EncodeToString([]byte("api-testing-cred-payload"))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiTestingSpec := &ves_io_schema_views_http_loadbalancer.GetSpecType_ApiTesting{
			ApiTesting: &ves_io_schema_views_http_loadbalancer.ApiTesting{
				Domains: []*ves_io_schema_views_http_loadbalancer.DomainConfiguration{
					{
						Domain: "app.example.com",
						Credentials: []*ves_io_schema_views_http_loadbalancer.Credentials{
							{
								CredentialName: "test-basic",
								CredentialsChoice: &ves_io_schema_views_http_loadbalancer.Credentials_BasicAuth{
									BasicAuth: &ves_io_schema_views_http_loadbalancer.BasicAuthentication{
										User: "tester",
										Password: &ves_io_schema.SecretType{
											SecretInfoOneof: nil,
										},
									},
								},
							},
						},
					},
				},
			},
		}

		switch r.Method {
		case http.MethodPost:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_views_http_loadbalancer.CreateResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-http-lb", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "http-lb-uid-1"},
				Spec: &ves_io_schema_views_http_loadbalancer.GetSpecType{
					Domains:          []string{"app.example.com"},
					ApiTestingChoice: apiTestingSpec,
				},
			})
		case http.MethodGet:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_views_http_loadbalancer.GetResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-http-lb", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "http-lb-uid-1"},
				Spec: &ves_io_schema_views_http_loadbalancer.GetSpecType{
					Domains:          []string{"app.example.com"},
					ApiTestingChoice: apiTestingSpec,
				},
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	res := &ResourceF5XCHttpLoadbalancer{client: newStateHealingMockClient(t, handler)}
	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	passwordContainer := buildClearSecretInfoChoice(
		ctx,
		t,
		HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceBasicAuthPasswordSecretInfoOneofClearSecretInfoModelAttributeMap,
		HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceBasicAuthPasswordSecretInfoOneofBlindfoldSecretInfoModelAttributeMap,
		HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceBasicAuthPasswordSecretInfoOneofModelAttributeMap,
		HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceBasicAuthPasswordModelAttributeMap,
		types.StringValue(secretURL),
	)
	basicAuthObj := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceBasicAuthModelAttributeMap, map[string]attr.Value{
		"user":     types.StringValue("tester"),
		"password": passwordContainer,
	})
	credsChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsCredentialsChoiceModelAttributeMap, map[string]attr.Value{
		"basic_auth": basicAuthObj,
	})
	credElem := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsModelAttributeMap, map[string]attr.Value{
		"credential_name":    types.StringValue("test-basic"),
		"credentials_choice": credsChoice,
	})
	credList, diags := types.ListValue(types.ObjectType{AttrTypes: HttpLoadbalancerApiTestingChoiceApiTestingDomainsCredentialsModelAttributeMap}, []attr.Value{credElem})
	require.False(t, diags.HasError())

	domainElem := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceApiTestingDomainsModelAttributeMap, map[string]attr.Value{
		"domain":      types.StringValue("app.example.com"),
		"credentials": credList,
	})
	domainList, diags := types.ListValue(types.ObjectType{AttrTypes: HttpLoadbalancerApiTestingChoiceApiTestingDomainsModelAttributeMap}, []attr.Value{domainElem})
	require.False(t, diags.HasError())

	apiTestingObj := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceApiTestingModelAttributeMap, map[string]attr.Value{
		"domains": domainList,
	})
	apiTestingChoice := buildObjectFromDefaults(ctx, t, HttpLoadbalancerApiTestingChoiceModelAttributeMap, map[string]attr.Value{
		"api_testing": apiTestingObj,
	})

	createState := buildMinimalHttpLBState(ctx, t, schemaResp.Schema, "created")
	require.False(t, createState.SetAttribute(ctx, path.Root("api_testing_choice"), apiTestingChoice).HasError())

	var createResp resource.CreateResponse
	createResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Create(ctx, resource.CreateRequest{
		Plan:   tfsdk.Plan(createState),
		Config: tfsdk.Config(createState),
	}, &createResp)
	require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

	urlPath := path.Root("api_testing_choice").AtName("api_testing").AtName("domains").AtListIndex(0).AtName("credentials").AtListIndex(0).AtName("credentials_choice").AtName("basic_auth").AtName("password").AtName("secret_info_choice").AtName("clear_secret_info").AtName("url")

	var gotCreateURL types.String
	require.False(t, createResp.State.GetAttribute(ctx, urlPath, &gotCreateURL).HasError())
	assert.Equal(t, secretURL, gotCreateURL.ValueString())

	var readResp resource.ReadResponse
	readResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

	var gotReadURL types.String
	require.False(t, readResp.State.GetAttribute(ctx, urlPath, &gotReadURL).HasError())
	assert.Equal(t, secretURL, gotReadURL.ValueString())
}

// TestResourceF5XCCdnLoadbalancer_ResponseHeadersSecretHealing verifies both clear-secret container
// healing and WriteOnly blindfold_secret_info.location null enforcement on CDN response_headers_to_add.
//
// Why: Ensures CDN load balancer list-nested SecretType headers restore stripped clear secrets
// while keeping blindfold_secret_info.location null in Terraform state.
//
// How: Tests a CDN load balancer with two response_headers_to_add entries—one clear_secret_info
// (returned with SecretInfoOneof=nil by the mock API) and one blindfold_secret_info (returned with
// "Redacted")—across Create and Read.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCCdnLoadbalancer_ResponseHeadersSecretHealing(t *testing.T) {
	ctx := context.Background()
	clearURL := "string:///" + base64.StdEncoding.EncodeToString([]byte("cdn-header-clear"))
	blindfoldLoc := "string:///" + base64.StdEncoding.EncodeToString([]byte("cdn-header-blindfold"))

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherSettingsSpec := &ves_io_schema_views_cdn_loadbalancer.OtherSettings{
			HeaderOptions: &ves_io_schema_views_cdn_loadbalancer.HeaderControlType{
				ResponseHeadersToAdd: []*ves_io_schema.HeaderManipulationOptionType{
					{
						Name:        "X-Clear-Resp",
						ValueChoice: nil,
					},
					{
						Name: "X-Blindfold-Resp",
						ValueChoice: &ves_io_schema.HeaderManipulationOptionType_SecretValue{
							SecretValue: &ves_io_schema.SecretType{
								SecretInfoOneof: &ves_io_schema.SecretType_BlindfoldSecretInfo{
									BlindfoldSecretInfo: &ves_io_schema.BlindfoldSecretInfoType{
										Location: "Redacted",
									},
								},
							},
						},
					},
				},
			},
		}

		switch r.Method {
		case http.MethodPost:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_views_cdn_loadbalancer.CreateResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-cdn-lb", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "cdn-lb-uid-1"},
				Spec: &ves_io_schema_views_cdn_loadbalancer.GetSpecType{
					Domains:       []string{"cdn.example.com"},
					OtherSettings: otherSettingsSpec,
				},
			})
		case http.MethodGet:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_views_cdn_loadbalancer.GetResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-cdn-lb", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "cdn-lb-uid-1"},
				Spec: &ves_io_schema_views_cdn_loadbalancer.GetSpecType{
					Domains:       []string{"cdn.example.com"},
					OtherSettings: otherSettingsSpec,
				},
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	res := &ResourceF5XCCdnLoadbalancer{client: newStateHealingMockClient(t, handler)}
	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	buildRespHeadersList := func(locVal types.String) types.List {
		clearSecretVal := buildClearSecretInfoChoice(
			ctx,
			t,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofClearSecretInfoModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofBlindfoldSecretInfoModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueModelAttributeMap,
			types.StringValue(clearURL),
		)
		clearChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceModelAttributeMap, map[string]attr.Value{
			"secret_value": clearSecretVal,
		})
		clearHeader := buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddModelAttributeMap, map[string]attr.Value{
			"name":         types.StringValue("X-Clear-Resp"),
			"value_choice": clearChoice,
		})

		blindfoldSecretVal := buildBlindfoldSecretInfoChoice(
			ctx,
			t,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofClearSecretInfoModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofBlindfoldSecretInfoModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueSecretInfoOneofModelAttributeMap,
			CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceSecretValueModelAttributeMap,
			locVal,
		)
		blindfoldChoice := buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddValueChoiceModelAttributeMap, map[string]attr.Value{
			"secret_value": blindfoldSecretVal,
		})
		blindfoldHeader := buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddModelAttributeMap, map[string]attr.Value{
			"name":         types.StringValue("X-Blindfold-Resp"),
			"value_choice": blindfoldChoice,
		})

		listVal, diags := types.ListValue(types.ObjectType{AttrTypes: CdnLoadbalancerOtherSettingsHeaderOptionsResponseHeadersToAddModelAttributeMap}, []attr.Value{clearHeader, blindfoldHeader})
		require.False(t, diags.HasError())
		return listVal
	}

	makeOtherSettings := func(locVal types.String) types.Object {
		hdrOpts := buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsHeaderOptionsModelAttributeMap, map[string]attr.Value{
			"response_headers_to_add": buildRespHeadersList(locVal),
		})
		return buildObjectFromDefaults(ctx, t, CdnLoadbalancerOtherSettingsModelAttributeMap, map[string]attr.Value{
			"header_options": hdrOpts,
		})
	}

	planState := buildMinimalCdnLBState(ctx, t, schemaResp.Schema, "created")
	require.False(t, planState.SetAttribute(ctx, path.Root("other_settings"), makeOtherSettings(types.StringNull())).HasError())

	configState := buildMinimalCdnLBState(ctx, t, schemaResp.Schema, "created")
	require.False(t, configState.SetAttribute(ctx, path.Root("other_settings"), makeOtherSettings(types.StringValue(blindfoldLoc))).HasError())

	var createResp resource.CreateResponse
	createResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Create(ctx, resource.CreateRequest{
		Plan:   tfsdk.Plan(planState),
		Config: tfsdk.Config(configState),
	}, &createResp)
	require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

	clearURLPath := path.Root("other_settings").AtName("header_options").AtName("response_headers_to_add").AtListIndex(0).AtName("value_choice").AtName("secret_value").AtName("secret_info_choice").AtName("clear_secret_info").AtName("url")
	blindfoldLocPath := path.Root("other_settings").AtName("header_options").AtName("response_headers_to_add").AtListIndex(1).AtName("value_choice").AtName("secret_value").AtName("secret_info_choice").AtName("blindfold_secret_info").AtName("location")

	var gotClearURL types.String
	require.False(t, createResp.State.GetAttribute(ctx, clearURLPath, &gotClearURL).HasError())
	assert.Equal(t, clearURL, gotClearURL.ValueString())

	var gotBlindfoldLoc types.String
	require.False(t, createResp.State.GetAttribute(ctx, blindfoldLocPath, &gotBlindfoldLoc).HasError())
	assert.True(t, gotBlindfoldLoc.IsNull(), "WriteOnly blindfold_secret_info.location must stay null after Create")

	var readResp resource.ReadResponse
	readResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

	var gotReadClearURL types.String
	require.False(t, readResp.State.GetAttribute(ctx, clearURLPath, &gotReadClearURL).HasError())
	assert.Equal(t, clearURL, gotReadClearURL.ValueString())

	var gotReadBlindfoldLoc types.String
	require.False(t, readResp.State.GetAttribute(ctx, blindfoldLocPath, &gotReadBlindfoldLoc).HasError())
	assert.True(t, gotReadBlindfoldLoc.IsNull(), "WriteOnly blindfold_secret_info.location must stay null after Read")
}
