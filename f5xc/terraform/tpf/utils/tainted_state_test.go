//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package utils_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/utils"
)

func TestIsServerError(t *testing.T) {
	t.Run("nil-error", func(t *testing.T) {
		assert.False(t, utils.IsServerError(nil))
	})

	t.Run("matches-5xx-status-codes", func(t *testing.T) {
		for _, msg := range []string{
			`POST https://tenant.console.ves.volterra.io/api: status code 500, body {"code":13,"message":"internal"}`,
			`GET https://tenant.console.ves.volterra.io/api: Status Code 502, body {"message":"bad gateway"}`,
			`DELETE https://tenant.console.ves.volterra.io/api: status code 503`,
			`DELETE https://tenant.console.ves.volterra.io/api: status code 504`,
		} {
			assert.True(t, utils.IsServerError(errors.New(msg)), msg)
		}
	})

	t.Run("rejects-4xx-even-when-body-mentions-500", func(t *testing.T) {
		for _, msg := range []string{
			`POST https://tenant.console.ves.volterra.io/api: status code 400, body {"code":500,"message":"bad request"}`,
			`POST https://tenant.console.ves.volterra.io/api: status code 403, body {"code":5001,"message":"role-500 forbidden"}`,
			`DELETE https://tenant.console.ves.volterra.io/api: status code 404, body {"message":"not found"}`,
			`DELETE https://tenant.console.ves.volterra.io/api: status code 409, body {"message":"still being referred by pool-500"}`,
			`context deadline exceeded`,
		} {
			assert.False(t, utils.IsServerError(errors.New(msg)), msg)
		}
	})
}

func TestSanitizeTaintedCreateState(t *testing.T) {
	ctx := context.Background()
	testSchema := schema.Schema{
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Required: true,
			},
			"namespace": schema.StringAttribute{
				Required: true,
			},
			"credential_name": schema.StringAttribute{
				Computed: true,
			},
			"uid": schema.StringAttribute{
				Computed: true,
			},
			"secret_token": schema.StringAttribute{
				Optional:  true,
				WriteOnly: true,
			},
			"labels": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
			},
			"nested": schema.SingleNestedAttribute{
				Optional: true,
				Attributes: map[string]schema.Attribute{
					"known_child": schema.StringAttribute{
						Optional: true,
					},
					"unknown_child": schema.StringAttribute{
						Computed: true,
					},
					"wo_password": schema.StringAttribute{
						Optional:  true,
						WriteOnly: true,
					},
				},
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
			},
		},
	}
	schemaTfType := testSchema.Type().TerraformType(ctx)

	t.Run("nil-and-null-state-safe", func(t *testing.T) {
		nilOut := utils.SanitizeTaintedCreateState(ctx, nil)
		assert.Nil(t, nilOut.Raw.Type())

		nullState := tfsdk.State{
			Schema: testSchema,
			Raw:    tftypes.NewValue(schemaTfType, nil),
		}
		nullOut := utils.SanitizeTaintedCreateState(ctx, &nullState)
		assert.True(t, nullOut.Raw.IsNull())
	})

	t.Run("nullifies-unknowns-and-write-only-preserving-known-siblings", func(t *testing.T) {
		nestedType := tftypes.Object{
			AttributeTypes: map[string]tftypes.Type{
				"known_child":   tftypes.String,
				"unknown_child": tftypes.String,
				"wo_password":   tftypes.String,
			},
		}
		rawInput := tftypes.NewValue(schemaTfType, map[string]tftypes.Value{
			"name":            tftypes.NewValue(tftypes.String, "dev-role"),
			"namespace":       tftypes.NewValue(tftypes.String, "default"),
			"credential_name": tftypes.NewValue(tftypes.String, "ves-io-cred-123"),
			"uid":             tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			"secret_token":    tftypes.NewValue(tftypes.String, "s3cr3t-value"),
			"labels":          tftypes.NewValue(tftypes.Map{ElementType: tftypes.String}, tftypes.UnknownValue),
			"nested": tftypes.NewValue(nestedType, map[string]tftypes.Value{
				"known_child":   tftypes.NewValue(tftypes.String, "keep-me"),
				"unknown_child": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"wo_password":   tftypes.NewValue(tftypes.String, "top-secret-pw"),
			}),
			"tags": tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{
				tftypes.NewValue(tftypes.String, "known-tag"),
				tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			}),
		})

		inState := tfsdk.State{
			Schema: testSchema,
			Raw:    rawInput,
		}
		got := utils.SanitizeTaintedCreateState(ctx, &inState)
		require.NotNil(t, got.Raw.Type())
		assert.False(t, got.Raw.IsNull())

		// Every value in the sanitized state must be wholly known (zero Unknown values).
		walkErr := tftypes.Walk(got.Raw, func(p *tftypes.AttributePath, v tftypes.Value) (bool, error) {
			assert.True(t, v.IsKnown(), "expected known value at path %s", p.String())
			return true, nil
		})
		require.NoError(t, walkErr)

		var rootAttrs map[string]tftypes.Value
		require.NoError(t, got.Raw.As(&rootAttrs))

		var gotName, gotNamespace, gotCredName string
		require.NoError(t, rootAttrs["name"].As(&gotName))
		require.NoError(t, rootAttrs["namespace"].As(&gotNamespace))
		require.NoError(t, rootAttrs["credential_name"].As(&gotCredName))
		assert.Equal(t, "dev-role", gotName)
		assert.Equal(t, "default", gotNamespace)
		assert.Equal(t, "ves-io-cred-123", gotCredName)

		assert.True(t, rootAttrs["uid"].IsNull(), "unknown uid must become null")
		assert.True(t, rootAttrs["secret_token"].IsNull(), "write-only secret_token must become null")
		assert.True(t, rootAttrs["labels"].IsNull(), "unknown labels map must become null")

		var nestedAttrs map[string]tftypes.Value
		require.NoError(t, rootAttrs["nested"].As(&nestedAttrs))
		var gotKnownChild string
		require.NoError(t, nestedAttrs["known_child"].As(&gotKnownChild))
		assert.Equal(t, "keep-me", gotKnownChild)
		assert.True(t, nestedAttrs["unknown_child"].IsNull(), "unknown nested child must become null")
		assert.True(t, nestedAttrs["wo_password"].IsNull(), "write-only nested password must become null")

		var gotTags []tftypes.Value
		require.NoError(t, rootAttrs["tags"].As(&gotTags))
		require.Len(t, gotTags, 2, "duplicate collapsed null elements in Set must be deduplicated")
		assert.False(t, gotTags[0].IsNull())
		assert.True(t, gotTags[1].IsNull())
	})
}
