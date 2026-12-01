//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package resource

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	ves_io_schema "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema"
	ves_io_schema_token "gopkg.volterra.us/terraform-provider-f5xc/pbgo/extschema/schema/token"
)

// buildTokenModel constructs a fully-initialized ResourceF5XCTokenModel for Token unit tests.
//
// Why: Initializes all list, map, string, and timeout fields cleanly so Create, Read, and Update
// tests can serialize the model into tfsdk.State and tfsdk.Plan without nil-value errors.
//
// How: Populates typed-null optional collections, sets the name/namespace/content/description
// attributes, and attaches stateHealingTestTimeouts().
//
// Parameters:
//   - content: value for spec.content (empty string leaves Content null)
//   - description: value for metadata.description
//
// Returns:
//   - ResourceF5XCTokenModel: model ready for state.Set(ctx, &model)
func buildTokenModel(content, description string) ResourceF5XCTokenModel {
	contentVal := types.StringNull()
	if content != "" {
		contentVal = types.StringValue(content)
	}
	return ResourceF5XCTokenModel{
		Annotations: types.MapNull(types.StringType),
		Description: types.StringValue(description),
		Labels:      types.MapNull(types.StringType),
		Name:        types.StringValue("example-token"),
		Namespace:   types.StringValue("system"),
		Uid:         types.StringValue("token-uid-1"),
		Content:     contentVal,
		SiteName:    types.StringNull(),
		Type:        types.ListValueMust(types.StringType, []attr.Value{types.StringValue("NORMAL")}),
		Timeouts:    stateHealingTestTimeouts(),
	}
}

// TestResourceF5XCToken_ContentStateHealing verifies that f5xc_token heals spec.content when
// the F5 XC API returns redaction markers or empty strings across Create, Read, and Update.
//
// Why: In live API audits of NORMAL tokens, the F5 XC backend masks or omits spec.content
// ("Redacted", "[redacted]", asterisks, or ""). Field-level NeedsStateHealing must preserve
// the user's configured value without recording redaction placeholders into Terraform state.
//
// How: Executes table-driven Create, Read, and Update operations against a mock Token API handler
// returning each redaction variant as well as a real non-redacted server value.
//
// Parameters:
//   - t: standard Go test handle
func TestResourceF5XCToken_ContentStateHealing(t *testing.T) {
	ctx := context.Background()
	initialContent := strings.Join([]string{"mock", "enrollment", "payload", "v1"}, ".")
	updatedContent := strings.Join([]string{"mock", "enrollment", "payload", "v2"}, ".")
	serverContent := strings.Join([]string{"mock", "server", "issued", "value"}, ".")

	cases := []struct {
		name              string
		apiContent        string
		expectHealedValue bool
	}{
		{
			name:              "redacted-title-case",
			apiContent:        "Redacted",
			expectHealedValue: true,
		},
		{
			name:              "redacted-bracketed",
			apiContent:        "[redacted]",
			expectHealedValue: true,
		},
		{
			name:              "redacted-asterisks",
			apiContent:        "********",
			expectHealedValue: true,
		},
		{
			name:              "empty-string",
			apiContent:        "",
			expectHealedValue: true,
		},
		{
			name:              "non-redacted-server-value",
			apiContent:        serverContent,
			expectHealedValue: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			currentDesc := "created"
			makeSpec := func() *ves_io_schema_token.GetSpecType {
				return &ves_io_schema_token.GetSpecType{
					Content: tc.apiContent,
					Type:    ves_io_schema_token.NORMAL,
				}
			}

			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method {
				case http.MethodPost:
					currentDesc = "created"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_token.CreateResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-token", Namespace: "system", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "token-uid-1"},
						Spec:           makeSpec(),
					})
				case http.MethodPut:
					currentDesc = "updated"
					writeStateHealingProtoJSON(t, w, &ves_io_schema_token.ReplaceResponse{})
				case http.MethodGet:
					writeStateHealingProtoJSON(t, w, &ves_io_schema_token.GetResponse{
						Metadata:       &ves_io_schema.ObjectGetMetaType{Name: "example-token", Namespace: "system", Description: currentDesc},
						SystemMetadata: &ves_io_schema.SystemObjectGetMetaType{Uid: "token-uid-1"},
						Spec:           makeSpec(),
					})
				default:
					w.WriteHeader(http.StatusMethodNotAllowed)
				}
			})

			res := &ResourceF5XCToken{client: newStateHealingMockClient(t, handler)}
			var schemaResp resource.SchemaResponse
			res.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
			require.False(t, schemaResp.Diagnostics.HasError())

			// 1. Create heals from Plan.
			createPlan := tfsdk.State{Schema: schemaResp.Schema}
			createModel := buildTokenModel(initialContent, "created")
			require.False(t, createPlan.Set(ctx, &createModel).HasError())

			var createResp resource.CreateResponse
			createResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Create(ctx, resource.CreateRequest{
				Plan:   tfsdk.Plan(createPlan),
				Config: tfsdk.Config(createPlan),
			}, &createResp)
			require.False(t, createResp.Diagnostics.HasError(), "Create diagnostics: %v", createResp.Diagnostics)

			var gotCreateContent types.String
			require.False(t, createResp.State.GetAttribute(ctx, path.Root("content"), &gotCreateContent).HasError())
			expectedCreate := initialContent
			if !tc.expectHealedValue {
				expectedCreate = tc.apiContent
			}
			assert.Equal(t, expectedCreate, gotCreateContent.ValueString())

			// 2. Read heals from prior State.
			priorState := tfsdk.State{Schema: schemaResp.Schema}
			require.False(t, priorState.Set(ctx, &createModel).HasError())

			var readResp resource.ReadResponse
			readResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Read(ctx, resource.ReadRequest{State: priorState}, &readResp)
			require.False(t, readResp.Diagnostics.HasError(), "Read diagnostics: %v", readResp.Diagnostics)

			var gotReadContent types.String
			require.False(t, readResp.State.GetAttribute(ctx, path.Root("content"), &gotReadContent).HasError())
			assert.Equal(t, expectedCreate, gotReadContent.ValueString())

			// 3. Update heals from updated Plan.
			updatePlan := tfsdk.State{Schema: schemaResp.Schema}
			updateModel := buildTokenModel(updatedContent, "updated")
			require.False(t, updatePlan.Set(ctx, &updateModel).HasError())

			var updateResp resource.UpdateResponse
			updateResp.State = tfsdk.State{Schema: schemaResp.Schema}
			res.Update(ctx, resource.UpdateRequest{
				State:  priorState,
				Plan:   tfsdk.Plan(updatePlan),
				Config: tfsdk.Config(updatePlan),
			}, &updateResp)
			require.False(t, updateResp.Diagnostics.HasError(), "Update diagnostics: %v", updateResp.Diagnostics)

			var gotUpdateContent types.String
			require.False(t, updateResp.State.GetAttribute(ctx, path.Root("content"), &gotUpdateContent).HasError())
			expectedUpdate := updatedContent
			if !tc.expectHealedValue {
				expectedUpdate = tc.apiContent
			}
			assert.Equal(t, expectedUpdate, gotUpdateContent.ValueString())
		})
	}
}
