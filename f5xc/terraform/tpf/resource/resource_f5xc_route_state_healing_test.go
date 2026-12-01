//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package resource

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gogo/protobuf/proto"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gopkg.volterra.us/stdlib/client/vesapi"
	"gopkg.volterra.us/stdlib/codec"
	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/client"
	ves_io_schema "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema"
	ves_io_schema_combined "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/combined"
	ves_io_schema_route "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/route"
)

type recordedStateHealingHTTPRequest struct {
	method string
	path   string
	body   string
}

// newStateHealingMockClient constructs an offline F5 XC API client backed by an httptest handler.
//
// Why: Behavioral state-healing tests must exercise the generated TPF resource CRUD methods
// (Create, Read, Update) deterministically against custom backend payloads without requiring
// network connectivity or a live F5 XC tenant.
//
// How: Configures vesapi.NewAPIClient with a custom RoundTripperFn that forwards every HTTP
// request to an in-memory httptest.ResponseRecorder invoking handler.
//
// Parameters:
//   - t: active Go test handle for assertions
//   - handler: mock HTTP handler serving F5 XC API responses
//
// Returns:
//   - *client.APIClient: initialized client ready to inject into generated resource structs
func newStateHealingMockClient(t *testing.T, handler http.HandlerFunc) *client.APIClient {
	t.Helper()

	vesClient, err := vesapi.NewAPIClient(
		"https://mock.volterra.io",
		ves_io_schema_combined.MDR,
		vesapi.WithTLSCfg(&tls.Config{MinVersion: tls.VersionTLS12}),
		vesapi.WithCfgRoundTripperFn(func(req *http.Request, _ http.RoundTripper) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			return rec.Result(), nil
		}),
	)
	require.NoError(t, err)

	return &client.APIClient{
		APIClient: vesClient,
		Config:    &client.ClientTimeouts{},
	}
}

// writeStateHealingProtoJSON serializes a protobuf message to proto-field-name JSON on an HTTP response.
//
// Why: Generated F5 XC resources decode API responses through vesapi/codec using snake_case
// proto field names; serializing test fixtures identically ensures realistic round-trips.
//
// How: Marshals msg via codec.ToJSON with codec.ToWithUseProtoFieldName(), sets the JSON content
// type header, and writes HTTP 200 OK.
//
// Parameters:
//   - t: active Go test handle for assertions
//   - w: HTTP response writer from httptest
//   - msg: protobuf response message to serialize
func writeStateHealingProtoJSON(t *testing.T, w http.ResponseWriter, msg proto.Message) {
	t.Helper()

	out, err := codec.ToJSON(msg, codec.ToWithUseProtoFieldName())
	require.NoError(t, err)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write([]byte(out))
	require.NoError(t, err)
}

// stateHealingTestTimeouts builds a typed-null timeouts.Value compatible with TPF resource schemas.
//
// Why: Every generated resource model includes a Timeouts field that must be initialized with
// the schema's exact attribute type map before storing into tfsdk.State or tfsdk.Plan.
//
// How: Wraps a null types.Object containing create/read/update/delete string attributes inside
// a timeouts.Value.
//
// Returns:
//   - timeouts.Value: null timeouts object matching TPF timeouts schema expectations
func stateHealingTestTimeouts() timeouts.Value {
	return timeouts.Value{
		Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType,
			"read":   types.StringType,
			"update": types.StringType,
			"delete": types.StringType,
		}),
	}
}

// newNullSchemaState constructs a tfsdk.State whose root object is non-null with all attributes typed-null.
//
// Why: Large generated resources (such as HTTP and CDN load balancers) contain dozens of nested
// attributes; initializing them from Schema.Type().TerraformType allows tests to set only the
// attributes under test via State.SetAttribute without boilerplate struct literals.
//
// How: Iterates over the root tftypes.Object attribute map, sets each attribute to a typed
// nil tftypes.Value, and wraps the resulting object in tfsdk.State.
//
// Parameters:
//   - ctx: context used by TPF type conversion
//   - t: active Go test handle
//   - s: resource schema returned by res.Schema
//
// Returns:
//   - tfsdk.State: initialized empty state matching schema s
func newNullSchemaState(ctx context.Context, t *testing.T, s schema.Schema) tfsdk.State {
	t.Helper()

	rawType := s.Type().TerraformType(ctx)
	objType, ok := rawType.(tftypes.Object)
	require.True(t, ok, "expected schema root type to be tftypes.Object")

	attrs := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		attrs[name] = tftypes.NewValue(attrType, nil)
	}

	return tfsdk.State{
		Schema: s,
		Raw:    tftypes.NewValue(objType, attrs),
	}
}

// buildObjectFromDefaults creates a types.Object where omitted keys default to typed nulls.
//
// Why: Generated resource AttributeMaps (such as RouteRoutesModelAttributeMap) contain many
// optional attributes that unit tests leave unset; auto-filling omitted keys prevents
// ObjectValue validation errors while keeping test builders concise and focused.
//
// How: Initializes every key in attrTypes using ValueFromTerraform on a nil tftypes.Value,
// overlays entries from overrides, and returns types.ObjectValue(attrTypes, values).
//
// Parameters:
//   - ctx: context used by ValueFromTerraform
//   - t: active Go test handle
//   - attrTypes: schema attribute type map for the target object
//   - overrides: non-null attribute values to apply on top of typed nulls
//
// Returns:
//   - types.Object: valid Terraform object value conforming to attrTypes
func buildObjectFromDefaults(ctx context.Context, t *testing.T, attrTypes map[string]attr.Type, overrides map[string]attr.Value) types.Object {
	t.Helper()

	values := make(map[string]attr.Value, len(attrTypes))
	for k, attrType := range attrTypes {
		if override, exists := overrides[k]; exists {
			values[k] = override
			continue
		}
		nullVal, err := attrType.ValueFromTerraform(ctx, tftypes.NewValue(attrType.TerraformType(ctx), nil))
		require.NoError(t, err, "failed building null attr value for key %q", k)
		values[k] = nullVal
	}
	for k, v := range overrides {
		if _, exists := values[k]; !exists {
			values[k] = v
		}
	}

	obj, diags := types.ObjectValue(attrTypes, values)
	require.False(t, diags.HasError(), "failed constructing ObjectValue: %v", diags)
	return obj
}

// buildClearSecretInfoChoice constructs a SecretType Terraform object configured with clear_secret_info.url.
//
// Why: Avoids repeating deeply nested SecretType object construction across Route, HTTP LB,
// and CDN LB tests that exercise clear_secret_info.url state healing.
//
// How: Builds the clear_secret_info leaf object and wraps it inside the secret_info_choice
// and parent secret container maps.
//
// Parameters:
//   - ctx: context used for attribute conversion
//   - t: active Go test handle
//   - clearAttrMap: AttributeMap for clear_secret_info
//   - blindfoldAttrMap: AttributeMap for blindfold_secret_info (unused choice)
//   - secretOneofAttrMap: AttributeMap for secret_info_choice OneOf
//   - secretContainerAttrMap: AttributeMap for the outer secret container (e.g. secret_value)
//   - urlVal: types.String value for clear_secret_info.url
//
// Returns:
//   - types.Object: Secret container object holding secret_info_choice.clear_secret_info.url
func buildClearSecretInfoChoice(
	ctx context.Context,
	t *testing.T,
	clearAttrMap map[string]attr.Type,
	blindfoldAttrMap map[string]attr.Type,
	secretOneofAttrMap map[string]attr.Type,
	secretContainerAttrMap map[string]attr.Type,
	urlVal attr.Value,
) types.Object {
	t.Helper()

	clearObj := buildObjectFromDefaults(ctx, t, clearAttrMap, map[string]attr.Value{
		"url": urlVal,
	})
	oneofObj := buildObjectFromDefaults(ctx, t, secretOneofAttrMap, map[string]attr.Value{
		"clear_secret_info":     clearObj,
		"blindfold_secret_info": types.ObjectNull(blindfoldAttrMap),
	})
	return buildObjectFromDefaults(ctx, t, secretContainerAttrMap, map[string]attr.Value{
		"secret_info_choice": oneofObj,
	})
}

// buildBlindfoldSecretInfoChoice constructs a SecretType Terraform object configured with blindfold_secret_info.
//
// Why: WriteOnly blindfold_secret_info.location behavior must be verified across Plan, Config,
// and healed State in Route and CDN load balancer tests.
//
// How: Builds the blindfold_secret_info object with the provided location value (which may be
// null in Plan/State or set in Config) and wraps it in secret_info_choice and the secret container.
//
// Parameters:
//   - ctx: context used for attribute conversion
//   - t: active Go test handle
//   - clearAttrMap: AttributeMap for clear_secret_info (unused choice)
//   - blindfoldAttrMap: AttributeMap for blindfold_secret_info
//   - secretOneofAttrMap: AttributeMap for secret_info_choice OneOf
//   - secretContainerAttrMap: AttributeMap for the outer secret container
//   - locationVal: types.String value (known or StringNull) for location
//
// Returns:
//   - types.Object: Secret container object holding secret_info_choice.blindfold_secret_info
func buildBlindfoldSecretInfoChoice(
	ctx context.Context,
	t *testing.T,
	clearAttrMap map[string]attr.Type,
	blindfoldAttrMap map[string]attr.Type,
	secretOneofAttrMap map[string]attr.Type,
	secretContainerAttrMap map[string]attr.Type,
	locationVal types.String,
) types.Object {
	t.Helper()

	blindfoldObj := buildObjectFromDefaults(ctx, t, blindfoldAttrMap, map[string]attr.Value{
		"location": locationVal,
	})
	oneofObj := buildObjectFromDefaults(ctx, t, secretOneofAttrMap, map[string]attr.Value{
		"blindfold_secret_info": blindfoldObj,
		"clear_secret_info":     types.ObjectNull(clearAttrMap),
	})
	return buildObjectFromDefaults(ctx, t, secretContainerAttrMap, map[string]attr.Value{
		"secret_info_choice": oneofObj,
	})
}

// buildRouteTestState constructs a tfsdk.State for ResourceF5XCRoute with configurable match headers and header secrets.
//
// Why: Parameterizes Route state, plan, and config fixtures for drift detection, clear-secret
// state healing, and blindfold write-only tests without duplicating schema wiring.
//
// How: Populates a single Route element with optional match[0].headers, a redirect action, and
// an optional request_headers_to_add[0] entry using either clear_secret_info or blindfold_secret_info.
//
// Parameters:
//   - ctx: context used by TPF type conversion
//   - t: active Go test handle
//   - s: Route resource schema
//   - includeMatchHeaders: whether routes[0].match[0].headers contains a Host header matcher
//   - useBlindfold: true to configure blindfold_secret_info instead of clear_secret_info on request_headers_to_add
//   - secretValue: clear_secret_info.url or blindfold_secret_info.location string (null if isNullSecret is true)
//   - isNullSecret: true when setting a null leaf string (e.g. WriteOnly location in Plan)
//   - description: optional resource description to drive Update differences
//
// Returns:
//   - tfsdk.State: populated Route state ready to pass as State, Plan, or Config
func buildRouteTestState(
	ctx context.Context,
	t *testing.T,
	s schema.Schema,
	includeMatchHeaders bool,
	useBlindfold bool,
	secretValue string,
	isNullSecret bool,
	description string,
) tfsdk.State {
	t.Helper()

	pathMatchChoice := buildObjectFromDefaults(ctx, t, RouteRoutesMatchPathPathMatchModelAttributeMap, map[string]attr.Value{
		"prefix": types.StringValue("/"),
	})
	pathObj := buildObjectFromDefaults(ctx, t, RouteRoutesMatchPathModelAttributeMap, map[string]attr.Value{
		"path_match_choice": pathMatchChoice,
	})

	headersList := types.ListNull(types.ObjectType{AttrTypes: RouteRoutesMatchHeadersModelAttributeMap})
	if includeMatchHeaders {
		hdrMatchChoice := buildObjectFromDefaults(ctx, t, RouteRoutesMatchHeadersValueMatchModelAttributeMap, map[string]attr.Value{
			"exact": types.StringValue("app.example.com"),
		})
		hdrElem := buildObjectFromDefaults(ctx, t, RouteRoutesMatchHeadersModelAttributeMap, map[string]attr.Value{
			"name":               types.StringValue("Host"),
			"value_match_choice": hdrMatchChoice,
		})
		var diagsTmp = make([]attr.Value, 1)
		diagsTmp[0] = hdrElem
		lv, diags := types.ListValue(types.ObjectType{AttrTypes: RouteRoutesMatchHeadersModelAttributeMap}, diagsTmp)
		require.False(t, diags.HasError())
		headersList = lv
	}

	matchElem := buildObjectFromDefaults(ctx, t, RouteRoutesMatchModelAttributeMap, map[string]attr.Value{
		"path":    pathObj,
		"headers": headersList,
	})
	matchList, diags := types.ListValue(types.ObjectType{AttrTypes: RouteRoutesMatchModelAttributeMap}, []attr.Value{matchElem})
	require.False(t, diags.HasError())

	redirectChoice := buildObjectFromDefaults(ctx, t, RouteRoutesRouteActionRouteRedirectModelAttributeMap, map[string]attr.Value{
		"response_code":  types.Int64Value(301),
		"proto_redirect": types.StringValue("https"),
	})
	routeAction := buildObjectFromDefaults(ctx, t, RouteRoutesRouteActionModelAttributeMap, map[string]attr.Value{
		"route_redirect": redirectChoice,
	})

	routeOverrides := map[string]attr.Value{
		"match":               matchList,
		"route_action_choice": routeAction,
	}

	if secretValue != "" || isNullSecret {
		leafVal := types.StringNull()
		if !isNullSecret {
			leafVal = types.StringValue(secretValue)
		}

		var secretContainer types.Object
		if useBlindfold {
			secretContainer = buildBlindfoldSecretInfoChoice(
				ctx,
				t,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofClearSecretInfoModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofBlindfoldSecretInfoModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueModelAttributeMap,
				leafVal,
			)
		} else {
			secretContainer = buildClearSecretInfoChoice(
				ctx,
				t,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofClearSecretInfoModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofBlindfoldSecretInfoModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueSecretInfoOneofModelAttributeMap,
				RouteRoutesRequestHeadersToAddValueChoiceSecretValueModelAttributeMap,
				leafVal,
			)
		}

		valueChoice := buildObjectFromDefaults(ctx, t, RouteRoutesRequestHeadersToAddValueChoiceModelAttributeMap, map[string]attr.Value{
			"secret_value": secretContainer,
		})
		reqHdrElem := buildObjectFromDefaults(ctx, t, RouteRoutesRequestHeadersToAddModelAttributeMap, map[string]attr.Value{
			"name":         types.StringValue("X-State-Req"),
			"append":       types.BoolValue(false),
			"value_choice": valueChoice,
		})
		reqHdrList, reqHdrDiags := types.ListValue(types.ObjectType{AttrTypes: RouteRoutesRequestHeadersToAddModelAttributeMap}, []attr.Value{reqHdrElem})
		require.False(t, reqHdrDiags.HasError())
		routeOverrides["request_headers_to_add"] = reqHdrList
	}

	routeElem := buildObjectFromDefaults(ctx, t, RouteRoutesModelAttributeMap, routeOverrides)
	routesList, routesDiags := types.ListValue(types.ObjectType{AttrTypes: RouteRoutesModelAttributeMap}, []attr.Value{routeElem})
	require.False(t, routesDiags.HasError())

	state := newNullSchemaState(ctx, t, s)
	require.False(t, state.SetAttribute(ctx, path.Root("name"), types.StringValue("example-route")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("namespace"), types.StringValue("default")).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("uid"), types.StringValue("route-uid-1")).HasError())
	if description != "" {
		require.False(t, state.SetAttribute(ctx, path.Root("description"), types.StringValue(description)).HasError())
	}
	require.False(t, state.SetAttribute(ctx, path.Root("routes"), routesList).HasError())
	require.False(t, state.SetAttribute(ctx, path.Root("timeouts"), stateHealingTestTimeouts()).HasError())
	return state
}

// TestResourceF5XCRoute_OutOfBandHeaderMatchDeletionDrift verifies that deleting match[0].headers
// out-of-band in the F5 XC API causes Read() to clear headers to null instead of preserving ghost state.
//
// Why: Reproduces the WorkSafeBC regression where coarse IsSensitiveObject state restoration
// overwrote deleted route match conditions with prior state, hiding real out-of-band drift.
//
// How: Seeds prior state with a Host header matcher on routes[0].match[0].headers, configures the
// mock GET handler to return the route without headers, runs Read(), and asserts Headers is null.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCRoute_OutOfBandHeaderMatchDeletionDrift(t *testing.T) {
	ctx := context.Background()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		writeStateHealingProtoJSON(t, w, &ves_io_schema_route.GetResponse{
			Metadata: &ves_io_schema.ObjectGetMetaType{
				Name:      "example-route",
				Namespace: "default",
			},
			SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{
				Uid: "route-uid-1",
			},
			Spec: &ves_io_schema_route.GetSpecType{
				Routes: []*ves_io_schema_route.RouteType{
					{
						Match: []*ves_io_schema.RouteMatch{
							{
								Path: &ves_io_schema.PathMatcherType{
									PathMatch: &ves_io_schema.PathMatcherType_Prefix{Prefix: "/"},
								},
								Headers: nil,
							},
						},
						RouteAction: &ves_io_schema_route.RouteType_RouteRedirect{
							RouteRedirect: &ves_io_schema_route.RouteRedirect{
								ResponseCode:  301,
								ProtoRedirect: "https",
							},
						},
					},
				},
			},
		})
	})

	res := &ResourceF5XCRoute{client: newStateHealingMockClient(t, handler)}

	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	priorState := buildRouteTestState(ctx, t, schemaResp.Schema, true, false, "", false, "")
	var readResp resource.ReadResponse
	readResp.State = tfsdk.State{Schema: schemaResp.Schema}

	res.Read(ctx, resource.ReadRequest{State: priorState}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

	var headers types.List
	diags := readResp.State.GetAttribute(ctx, path.Root("routes").AtListIndex(0).AtName("match").AtListIndex(0).AtName("headers"), &headers)
	require.False(t, diags.HasError())
	assert.True(t, headers.IsNull(), "expected out-of-band deleted match[0].headers to become null after Read()")
}

// TestResourceF5XCRoute_SecretLeafAndContainerHealing verifies field-level state healing for
// Route secret leaves and SecretType containers across Create, Read, and Update.
//
// Why: Ensures redaction masks and stripped secret_info_choice containers never clobber user
// secret values during Create, Read, or Update, while genuine non-redacted values still take effect.
//
// How: Runs table-driven Create, Read, and Update calls against mock Route API handlers returning
// "Redacted", "[redacted]", "********", "", nil-stripped SecretInfoOneof, and a new server URL.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCRoute_SecretLeafAndContainerHealing(t *testing.T) {
	ctx := context.Background()
	initialSecretURL := "string:///" + base64.StdEncoding.EncodeToString([]byte("route-secret-v1"))
	updatedSecretURL := "string:///" + base64.StdEncoding.EncodeToString([]byte("route-secret-v2"))
	serverSecretURL := "string:///" + base64.StdEncoding.EncodeToString([]byte("route-secret-server"))

	cases := []struct {
		name              string
		stripSecretValue  bool
		apiSecretInfo     ves_io_schema.SecretType
		expectHealedValue bool
		expectedURL       string
	}{
		{
			name: "redacted-title-case",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: &ves_io_schema.SecretType_ClearSecretInfo{
					ClearSecretInfo: &ves_io_schema.ClearSecretInfoType{Url: "Redacted"},
				},
			},
			expectHealedValue: true,
		},
		{
			name: "redacted-bracketed",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: &ves_io_schema.SecretType_ClearSecretInfo{
					ClearSecretInfo: &ves_io_schema.ClearSecretInfoType{Url: "[redacted]"},
				},
			},
			expectHealedValue: true,
		},
		{
			name: "redacted-asterisks",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: &ves_io_schema.SecretType_ClearSecretInfo{
					ClearSecretInfo: &ves_io_schema.ClearSecretInfoType{Url: "********"},
				},
			},
			expectHealedValue: true,
		},
		{
			name: "redacted-empty-url",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: &ves_io_schema.SecretType_ClearSecretInfo{
					ClearSecretInfo: &ves_io_schema.ClearSecretInfoType{Url: ""},
				},
			},
			expectHealedValue: true,
		},
		{
			name:              "nil-stripped-secret-value-container",
			stripSecretValue:  true,
			expectHealedValue: true,
		},
		{
			name: "empty-secret-type-object",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: nil,
			},
			expectHealedValue: true,
		},
		{
			name: "server-returns-new-clear-url",
			apiSecretInfo: ves_io_schema.SecretType{
				SecretInfoOneof: &ves_io_schema.SecretType_ClearSecretInfo{
					ClearSecretInfo: &ves_io_schema.ClearSecretInfoType{Url: serverSecretURL},
				},
			},
			expectHealedValue: false,
			expectedURL:       serverSecretURL,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buildRouteResp := func(desc string) []*ves_io_schema_route.RouteType {
				hdr := &ves_io_schema.HeaderManipulationOptionType{
					Name:   "X-State-Req",
					Append: false,
				}
				if !tc.stripSecretValue {
					secretCopy := tc.apiSecretInfo
					hdr.ValueChoice = &ves_io_schema.HeaderManipulationOptionType_SecretValue{
						SecretValue: &secretCopy,
					}
				}
				return []*ves_io_schema_route.RouteType{
					{
						Match: []*ves_io_schema.RouteMatch{
							{
								Path: &ves_io_schema.PathMatcherType{
									PathMatch: &ves_io_schema.PathMatcherType_Prefix{Prefix: "/"},
								},
							},
						},
						RequestHeadersToAdd: []*ves_io_schema.HeaderManipulationOptionType{
							hdr,
						},
						RouteAction: &ves_io_schema_route.RouteType_RouteRedirect{
							RouteRedirect: &ves_io_schema_route.RouteRedirect{
								ResponseCode:  301,
								ProtoRedirect: "https",
							},
						},
					},
				}
			}

			var lastDesc string
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					lastDesc = "created"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_route.CreateResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-route", Namespace: "default", Description: lastDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "route-uid-1"},
						Spec:           &ves_io_schema_route.GetSpecType{Routes: buildRouteResp(lastDesc)},
					})
				case http.MethodPut:
					lastDesc = "updated"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_route.ReplaceResponse{})
				case http.MethodGet:
					writeStateHealingProtoJSON(t, w, &ves_io_schema_route.GetResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-route", Namespace: "default", Description: lastDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "route-uid-1"},
						Spec:           &ves_io_schema_route.GetSpecType{Routes: buildRouteResp(lastDesc)},
					})
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})

			res := &ResourceF5XCRoute{client: newStateHealingMockClient(t, handler)}
			var schemaResp resource.SchemaResponse
			res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			urlAttrPath := path.Root("routes").AtListIndex(0).AtName("request_headers_to_add").AtListIndex(0).AtName("value_choice").AtName("secret_value").AtName("secret_info_choice").AtName("clear_secret_info").AtName("url")

			// 1. Create heals from Plan.
			createPlan := buildRouteTestState(ctx, t, schemaResp.Schema, false, false, initialSecretURL, false, "created")
			var createResp resource.CreateResponse
			createResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Create(ctx, resource.CreateRequest{
				Plan:   tfsdk.Plan(createPlan),
				Config: tfsdk.Config(createPlan),
			}, &createResp)
			require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

			var gotCreateURL types.String
			require.False(t, createResp.State.GetAttribute(ctx, urlAttrPath, &gotCreateURL).HasError())
			expectedCreateURL := initialSecretURL
			if !tc.expectHealedValue {
				expectedCreateURL = tc.expectedURL
			}
			assert.Equal(t, expectedCreateURL, gotCreateURL.ValueString())

			// 2. Read heals from prior State.
			stateForRead := buildRouteTestState(ctx, t, schemaResp.Schema, false, false, initialSecretURL, false, "created")
			var readResp resource.ReadResponse
			readResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Read(ctx, resource.ReadRequest{State: stateForRead}, &readResp)
			require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

			var gotReadURL types.String
			require.False(t, readResp.State.GetAttribute(ctx, urlAttrPath, &gotReadURL).HasError())
			assert.Equal(t, expectedCreateURL, gotReadURL.ValueString())

			// 3. Update heals from updated Plan.
			updatePlan := buildRouteTestState(ctx, t, schemaResp.Schema, false, false, updatedSecretURL, false, "updated")
			var updateResp resource.UpdateResponse
			updateResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Update(ctx, resource.UpdateRequest{
				State:  stateForRead,
				Plan:   tfsdk.Plan(updatePlan),
				Config: tfsdk.Config(updatePlan),
			}, &updateResp)
			require.False(t, updateResp.Diagnostics.HasError(), "Update diagnostics: %v", updateResp.Diagnostics)

			var gotUpdateURL types.String
			require.False(t, updateResp.State.GetAttribute(ctx, urlAttrPath, &gotUpdateURL).HasError())
			expectedUpdateURL := updatedSecretURL
			if !tc.expectHealedValue {
				expectedUpdateURL = tc.expectedURL
			}
			assert.Equal(t, expectedUpdateURL, gotUpdateURL.ValueString())
		})
	}
}

// TestResourceF5XCRoute_BlindfoldWriteOnlyLocationStaysNull verifies that blindfold_secret_info.location
// is read from request.Config on Create and Update requests while remaining null in Terraform state.
//
// Why: WriteOnly attributes must transmit user-supplied ciphertext to the API without persisting it
// or echoed redaction placeholders in .tfstate.
//
// How: Passes null location in Plan/State and ciphertext in Config across Create, Read, and Update,
// captures outbound JSON bodies, and asserts both API transmission and null state values.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCRoute_BlindfoldWriteOnlyLocationStaysNull(t *testing.T) {
	ctx := context.Background()
	blindfoldLoc := "string:///" + base64.StdEncoding.EncodeToString([]byte("blindfold-mock-envelope"))

	var (
		mu       sync.Mutex
		requests []recordedStateHealingHTTPRequest
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var bodyBytes []byte
		if r.Body != nil {
			var err error
			bodyBytes, err = io.ReadAll(r.Body)
			require.NoError(t, err)
		}
		mu.Lock()
		requests = append(requests, recordedStateHealingHTTPRequest{
			method: r.Method,
			path:   r.URL.Path,
			body:   string(bodyBytes),
		})
		mu.Unlock()

		respSpec := &ves_io_schema_route.GetSpecType{
			Routes: []*ves_io_schema_route.RouteType{
				{
					Match: []*ves_io_schema.RouteMatch{
						{
							Path: &ves_io_schema.PathMatcherType{
								PathMatch: &ves_io_schema.PathMatcherType_Prefix{Prefix: "/"},
							},
						},
					},
					RequestHeadersToAdd: []*ves_io_schema.HeaderManipulationOptionType{
						{
							Name:   "X-State-Req",
							Append: false,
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
					RouteAction: &ves_io_schema_route.RouteType_RouteRedirect{
						RouteRedirect: &ves_io_schema_route.RouteRedirect{
							ResponseCode:  301,
							ProtoRedirect: "https",
						},
					},
				},
			},
		}

		switch r.Method {
		case http.MethodPost:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_route.CreateResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-route", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "route-uid-1"},
				Spec:           respSpec,
			})
		case http.MethodPut:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_route.ReplaceResponse{})
		case http.MethodGet:
			writeStateHealingProtoJSON(t, w, &ves_io_schema_route.GetResponse{
				Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-route", Namespace: "default"},
				SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "route-uid-1"},
				Spec:           respSpec,
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	res := &ResourceF5XCRoute{client: newStateHealingMockClient(t, handler)}
	var schemaResp resource.SchemaResponse
	res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	locPath := path.Root("routes").AtListIndex(0).AtName("request_headers_to_add").AtListIndex(0).AtName("value_choice").AtName("secret_value").AtName("secret_info_choice").AtName("blindfold_secret_info").AtName("location")

	planState := buildRouteTestState(ctx, t, schemaResp.Schema, false, true, "", true, "created")
	configState := buildRouteTestState(ctx, t, schemaResp.Schema, false, true, blindfoldLoc, false, "created")

	var createResp resource.CreateResponse
	createResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Create(ctx, resource.CreateRequest{
		Plan:   tfsdk.Plan(planState),
		Config: tfsdk.Config(configState),
	}, &createResp)
	require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

	var locAfterCreate types.String
	require.False(t, createResp.State.GetAttribute(ctx, locPath, &locAfterCreate).HasError())
	assert.True(t, locAfterCreate.IsNull(), "WriteOnly blindfold_secret_info.location must remain null after Create")

	var readResp resource.ReadResponse
	readResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Read(ctx, resource.ReadRequest{State: createResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

	var locAfterRead types.String
	require.False(t, readResp.State.GetAttribute(ctx, locPath, &locAfterRead).HasError())
	assert.True(t, locAfterRead.IsNull(), "WriteOnly blindfold_secret_info.location must remain null after Read")

	updatePlan := buildRouteTestState(ctx, t, schemaResp.Schema, false, true, "", true, "updated")
	updateConfig := buildRouteTestState(ctx, t, schemaResp.Schema, false, true, blindfoldLoc, false, "updated")
	var updateResp resource.UpdateResponse
	updateResp.State = tfsdk.State{Schema: schemaResp.Schema}
	res.Update(ctx, resource.UpdateRequest{
		State:  readResp.State,
		Plan:   tfsdk.Plan(updatePlan),
		Config: tfsdk.Config(updateConfig),
	}, &updateResp)
	require.False(t, updateResp.Diagnostics.HasError(), "Update diagnostics: %v", updateResp.Diagnostics)

	var locAfterUpdate types.String
	require.False(t, updateResp.State.GetAttribute(ctx, locPath, &locAfterUpdate).HasError())
	assert.True(t, locAfterUpdate.IsNull(), "WriteOnly blindfold_secret_info.location must remain null after Update")

	mu.Lock()
	defer mu.Unlock()
	require.GreaterOrEqual(t, len(requests), 2)

	var postBody map[string]any
	require.NoError(t, json.Unmarshal([]byte(requests[0].body), &postBody))
	assert.Contains(t, requests[0].body, blindfoldLoc, "POST body must carry Config blindfold location")
}
