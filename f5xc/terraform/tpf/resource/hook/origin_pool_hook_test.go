//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package hook

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// poolEntry builds an OriginPoolWithWeight-shaped map with a pool reference.
func poolEntry(namespace, name string, weight int) map[string]any {
	pool := map[string]any{"name": name}
	if namespace != "" {
		pool["namespace"] = namespace
	}
	return map[string]any{
		"pool":   pool,
		"weight": weight,
	}
}

// poolNamesInList extracts the referenced pool names from a []any of
// OriginPoolWithWeight-shaped maps, for easy assertions.
func poolNamesInList(t *testing.T, raw any) []string {
	t.Helper()
	list, ok := raw.([]any)
	if !ok {
		t.Fatalf("expected []any, got %T", raw)
	}
	var names []string
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("expected map[string]any list entry, got %T", item)
		}
		ref, ok := entry["pool"].(map[string]any)
		if !ok {
			t.Fatalf("expected pool ref map, got %T", entry["pool"])
		}
		names = append(names, ref["name"].(string))
	}
	return names
}

func TestFilterOriginPoolWithWeightList_RemovesMatchByName(t *testing.T) {
	pools := []any{
		poolEntry("", "pool1", 1),
		poolEntry("", "pool2", 1),
	}

	filtered, removed := filterOriginPoolWithWeightList(pools, "pool1", "default")
	if !removed {
		t.Fatalf("expected removed=true")
	}
	got := poolNamesInList(t, filtered)
	if len(got) != 1 || got[0] != "pool2" {
		t.Fatalf("expected only pool2 to remain, got %v", got)
	}
}

func TestFilterOriginPoolWithWeightList_NoMatch(t *testing.T) {
	pools := []any{
		poolEntry("", "poolA", 1),
		poolEntry("", "poolB", 1),
	}

	filtered, removed := filterOriginPoolWithWeightList(pools, "pool1", "default")
	if removed {
		t.Fatalf("expected removed=false when pool is absent")
	}
	if len(filtered) != 2 {
		t.Fatalf("expected list to be unchanged (2 entries), got %d", len(filtered))
	}
}

func TestFilterOriginPoolWithWeightList_NamespaceMismatchKeepsEntry(t *testing.T) {
	pools := []any{
		poolEntry("other-ns", "pool1", 1),
	}

	filtered, removed := filterOriginPoolWithWeightList(pools, "pool1", "default")
	if removed {
		t.Fatalf("expected removed=false: same name but different namespace must not match")
	}
	if len(filtered) != 1 {
		t.Fatalf("expected entry to be preserved, got %d entries", len(filtered))
	}
}

func TestFilterOriginPoolWithWeightList_NamespaceOmittedMatches(t *testing.T) {
	// When the reference omits namespace, name match alone is sufficient.
	pools := []any{
		poolEntry("", "pool1", 1),
	}

	filtered, removed := filterOriginPoolWithWeightList(pools, "pool1", "default")
	if !removed {
		t.Fatalf("expected removed=true when reference omits namespace")
	}
	if len(filtered) != 0 {
		t.Fatalf("expected empty list, got %d entries", len(filtered))
	}
}

func TestRemoveOriginPoolFromSpec_DefaultRoutePools(t *testing.T) {
	spec := map[string]any{
		"default_route_pools": []any{
			poolEntry("", "pool1", 1),
			poolEntry("", "pool2", 1),
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	got := poolNamesInList(t, spec["default_route_pools"])
	if len(got) != 1 || got[0] != "pool2" {
		t.Fatalf("expected only pool2 to remain in default_route_pools, got %v", got)
	}
}

func TestRemoveOriginPoolFromSpec_DefaultRoutePoolsRemovedWhenEmpty(t *testing.T) {
	spec := map[string]any{
		"default_route_pools": []any{
			poolEntry("", "pool1", 1),
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}
	if _, ok := spec["default_route_pools"]; ok {
		t.Fatalf("expected default_route_pools key to be deleted when it becomes empty")
	}
}

func TestRemoveOriginPoolFromSpec_RouteOriginPools(t *testing.T) {
	spec := map[string]any{
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("", "pool1", 1),
						poolEntry("", "pool3", 1),
					},
				},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	routes := spec["routes"].([]any)
	simpleRoute := routes[0].(map[string]any)["simple_route"].(map[string]any)
	got := poolNamesInList(t, simpleRoute["origin_pools"])
	if len(got) != 1 || got[0] != "pool3" {
		t.Fatalf("expected only pool3 to remain in route origin_pools, got %v", got)
	}
}

func TestRemoveOriginPoolFromSpec_DefaultPoolList(t *testing.T) {
	spec := map[string]any{
		"default_pool_list": map[string]any{
			"pools": []any{
				poolEntry("default", "pool1", 1),
				poolEntry("default", "pool2", 1),
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	dpl := spec["default_pool_list"].(map[string]any)
	got := poolNamesInList(t, dpl["pools"])
	if len(got) != 1 || got[0] != "pool2" {
		t.Fatalf("expected only pool2 to remain in default_pool_list.pools, got %v", got)
	}
}

func TestRemoveOriginPoolFromSpec_DefaultPoolListKeptWhenEmpty(t *testing.T) {
	// origin_pool_choice is a required oneof; even if the pool list becomes empty we must
	// NOT delete the default_pool_list container. (The LB update from Terraform will supply
	// a valid replacement; corrupting the required choice here would break the LB.)
	spec := map[string]any{
		"default_pool_list": map[string]any{
			"pools": []any{
				poolEntry("default", "pool1", 1),
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	dpl, ok := spec["default_pool_list"].(map[string]any)
	if !ok {
		t.Fatalf("expected default_pool_list container to be preserved (required oneof)")
	}
	pools := dpl["pools"].([]any)
	if len(pools) != 0 {
		t.Fatalf("expected pools list to be emptied, got %d", len(pools))
	}
}

func TestRemoveOriginPoolFromSpec_BothLocations(t *testing.T) {
	spec := map[string]any{
		"default_route_pools": []any{
			poolEntry("", "pool1", 1),
			poolEntry("", "pool2", 1),
		},
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("", "pool1", 1),
					},
				},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	drp := poolNamesInList(t, spec["default_route_pools"])
	if len(drp) != 1 || drp[0] != "pool2" {
		t.Fatalf("expected only pool2 in default_route_pools, got %v", drp)
	}

	_, hasRoutes := spec["routes"]
	assert.False(t, hasRoutes, "expected routes key to be deleted when its only route lost its last origin pool")
}

func TestRemoveOriginPoolFromSpec_NoMatchReturnsFalse(t *testing.T) {
	spec := map[string]any{
		"default_route_pools": []any{
			poolEntry("", "poolX", 1),
		},
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("", "poolY", 1),
					},
				},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if changed {
		t.Fatalf("expected changed=false when the pool is not referenced anywhere")
	}
}

func TestOriginPoolUnbindReferencingObjects_NilClient(t *testing.T) {
	_, err := OriginPoolUnbindReferencingObjects(context.Background(), nil, "default", "pool1", "some error")
	if err == nil {
		t.Fatalf("expected an error when apiClient is nil")
	}
}

// TestOriginPoolUnbind_ParsesReferringObjects verifies that the 409 error string produced
// by the F5XC API for a referenced origin_pool is parsed into the referring load balancers,
// which drives the unbind logic.
func TestOriginPoolUnbind_ParsesReferringObjects(t *testing.T) {
	errText := "DeleteResource: ves.io.schema.views.origin_pool.Object tenant/default/pool1 " +
		"is still being referred by 1 objects - [ves.io.schema.views.http_loadbalancer.Object default/lb1]"

	refs := ParseReferringObjects(errText)
	if len(refs) != 1 {
		t.Fatalf("expected 1 referring object, got %d: %+v", len(refs), refs)
	}
	if refs[0].Kind != "http_loadbalancers" {
		t.Fatalf("expected kind http_loadbalancers, got %q", refs[0].Kind)
	}
	if refs[0].Namespace != "default" || refs[0].Name != "lb1" {
		t.Fatalf("expected default/lb1, got %s/%s", refs[0].Namespace, refs[0].Name)
	}
}

// TestRemoveOriginPoolFromSpec_RoundTripJSON makes sure that a spec unmarshalled from JSON
// (as it would be fetched from the API) is correctly mutated and can be re-marshalled.
func TestRemoveOriginPoolFromSpec_RoundTripJSON(t *testing.T) {
	raw := `{
      "spec": {
        "default_route_pools": [
          {"pool": {"name": "pool1", "namespace": "default"}, "weight": 1},
          {"pool": {"name": "pool2", "namespace": "default"}, "weight": 1}
        ]
      }
    }`

	var parent map[string]any
	if err := json.Unmarshal([]byte(raw), &parent); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	spec := parent["spec"].(map[string]any)

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	if !changed {
		t.Fatalf("expected changed=true")
	}

	out, err := json.Marshal(parent)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if got := string(out); got == "" {
		t.Fatalf("expected non-empty marshalled output")
	}

	got := poolNamesInList(t, spec["default_route_pools"])
	if len(got) != 1 || got[0] != "pool2" {
		t.Fatalf("expected only pool2 to remain, got %v", got)
	}
}

// TestIsLoadBalancerKind_FiltersReferrers locks in the referrer filtering behind the
// XC-3073 fix. The origin_pool unbind no longer gates on an in-memory managed-object
// registry (Terraform can run the pool destroy before the referring LB's
// create/update/read in the same apply, leaving such a registry empty and skipping the
// unbind). Instead it only acts on referrers that are load balancers, and the generic
// 409 parser also picks the pool itself out of the "DeleteResource: ..." prefix, which
// must be ignored.
func TestIsLoadBalancerKind_FiltersReferrers(t *testing.T) {
	loadBalancers := []string{
		"http_loadbalancers",
		"tcp_loadbalancers",
		"udp_loadbalancers",
		"cdn_loadbalancers",
	}
	for _, kind := range loadBalancers {
		if !isLoadBalancerKind(kind) {
			t.Fatalf("expected %q to be treated as a load balancer referrer", kind)
		}
	}

	notLoadBalancers := []string{
		"origin_pools", // the pool being deleted, echoed back in the 409 prefix
		"origin_pool",
		"routes",
		"",
		"http_loadbalancer", // singular form is not what ParseReferringObjects emits
	}
	for _, kind := range notLoadBalancers {
		if isLoadBalancerKind(kind) {
			t.Fatalf("expected %q NOT to be treated as a load balancer referrer", kind)
		}
	}
}

const (
	testPoolNS   = "default"
	testPoolName = "pool1"
	testLBName   = "lb1"
)

// lbConflictText returns a 409 text for the test pool that lists refs as referrers.
func lbConflictText(refs ...string) string {
	w := unbindWrapper{selfSchema: "views.origin_pool"}
	return w.conflictText(refs...)
}

func lbPath(prefix, ns, name string) string {
	return objectPath(prefix, ns, "http_loadbalancers", name)
}

func lbWithPools(names ...string) map[string]any {
	pools := make([]any, 0, len(names))
	for _, n := range names {
		pools = append(pools, poolEntry(testPoolNS, n, 1))
	}
	return map[string]any{
		"metadata": unbindMetadata(testLBName, OriginPoolUnbindLabelValue),
		"spec":     map[string]any{"default_route_pools": pools},
	}
}

// unbindMetadata returns metadata with OriginPoolUnbindLabelKey set to value, or no
// labels when value is empty.
func unbindMetadata(name, value string) map[string]any {
	metadata := map[string]any{"name": name, "namespace": testPoolNS}
	if value != "" {
		metadata["labels"] = map[string]any{OriginPoolUnbindLabelKey: value}
	}
	return metadata
}

// servePool registers the test pool, labeled with value, on the /config path.
func servePool(t *testing.T, f *fakeConfigServer, value string) {
	t.Helper()
	pool := map[string]any{"metadata": unbindMetadata(testPoolName, value), "spec": map[string]any{}}
	f.on(http.MethodGet, objectPath("config", testPoolNS, "origin_pools", testPoolName), http.StatusOK, mustJSON(t, pool))
}

func callOriginPoolUnbind(t *testing.T, f *fakeConfigServer, errText string) error {
	t.Helper()
	c := startFakeConfigServer(t, f)
	_, err := OriginPoolUnbindReferencingObjects(context.Background(), c, testPoolNS, testPoolName, errText)
	return err
}

// An error text without referrers makes no API calls.
func TestOriginPoolUnbind_NoReferrers(t *testing.T) {
	f := newFakeConfigServer()
	require.NoError(t, callOriginPoolUnbind(t, f, "some unrelated error"))
	reqs, _ := f.snapshot()
	assert.Empty(t, reqs)
}

// The hook removes only the deleted pool from a load balancer and PUTs the result
// to the /config path that served the GET.
func TestOriginPoolUnbind_RemovesPoolAndKeepsOthers(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	cfgPath := lbPath("config", testPoolNS, testLBName)
	f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lbWithPools(testPoolName, "pool2")))
	f.on(http.MethodPut, cfgPath, http.StatusOK, `{}`)

	require.NoError(t, callOriginPoolUnbind(t, f, lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName))))

	_, bodies := f.snapshot()
	spec := decodePutSpec(t, bodies, cfgPath)
	assert.Equal(t, []string{"pool2"}, poolNamesInList(t, spec["default_route_pools"]))
}

// The hook falls back to the /public path when the /config GET fails, and a
// referrer without a namespace uses the pool namespace.
func TestOriginPoolUnbind_PublicFallbackAndDefaultNamespace(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	pubPath := lbPath("public", testPoolNS, testLBName)
	f.on(http.MethodGet, pubPath, http.StatusOK, mustJSON(t, lbWithPools(testPoolName)))
	f.on(http.MethodPut, pubPath, http.StatusOK, `{}`)

	// "ves.io.schema.views.http_loadbalancer.Object /lb1" parses to an empty namespace.
	errText := lbConflictText("ves.io.schema.views.http_loadbalancer.Object /" + testLBName)
	require.NoError(t, callOriginPoolUnbind(t, f, errText))

	reqs, bodies := f.snapshot()
	assert.Contains(t, reqs, "GET "+lbPath("config", testPoolNS, testLBName))
	spec := decodePutSpec(t, bodies, pubPath)
	_, hasPools := spec["default_route_pools"]
	assert.False(t, hasPools, "an emptied default_route_pools must be removed")
}

// Non-load-balancer referrers, objects without a spec, and load balancers that do
// not reference the pool are skipped without a PUT.
func TestOriginPoolUnbind_SkipsWithoutPut(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	f.on(http.MethodGet, lbPath("config", testPoolNS, "nospec"), http.StatusOK, `{"metadata":{}}`)
	f.on(http.MethodGet, lbPath("config", testPoolNS, "other"), http.StatusOK, mustJSON(t, lbWithPools("pool9")))

	errText := lbConflictText(
		schemaRef("views.origin_pool", testPoolNS, "x"),
		schemaRef("views.http_loadbalancer", testPoolNS, "nospec"),
		schemaRef("views.http_loadbalancer", testPoolNS, "other"),
	)
	require.NoError(t, callOriginPoolUnbind(t, f, errText))

	reqs, bodies := f.snapshot()
	assert.Empty(t, bodies)
	assert.NotContains(t, reqs, "GET "+objectPath("config", testPoolNS, "origin_pools", "x"))
}

// Fetch, parse, and update failures are returned as errors.
func TestOriginPoolUnbind_Errors(t *testing.T) {
	ref := lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName))
	cfgPath := lbPath("config", testPoolNS, testLBName)

	t.Run("fetch", func(t *testing.T) {
		f := newFakeConfigServer()
		servePool(t, f, OriginPoolUnbindLabelValue)
		require.ErrorContains(t, callOriginPoolUnbind(t, f, ref), "failed to fetch")
	})
	t.Run("parse", func(t *testing.T) {
		f := newFakeConfigServer()
		servePool(t, f, OriginPoolUnbindLabelValue)
		f.on(http.MethodGet, cfgPath, http.StatusOK, `not-json`)
		require.ErrorContains(t, callOriginPoolUnbind(t, f, ref), "JSON")
	})
	t.Run("update", func(t *testing.T) {
		f := newFakeConfigServer()
		servePool(t, f, OriginPoolUnbindLabelValue)
		f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lbWithPools(testPoolName)))
		f.on(http.MethodPut, cfgPath, http.StatusInternalServerError, `{"error":"x"}`)
		require.ErrorContains(t, callOriginPoolUnbind(t, f, ref), "failed to update")
	})
}

// Malformed route and pool entries are kept unchanged.
func TestRemoveOriginPoolFromSpec_SkipsMalformedEntries(t *testing.T) {
	spec := map[string]any{
		"routes": []any{
			"not-a-map",
			map[string]any{"redirect_route": map[string]any{}},
			map[string]any{"simple_route": map[string]any{"path": "/"}},
			map[string]any{"simple_route": map[string]any{"origin_pools": []any{
				"not-a-map",
				map[string]any{"cluster": map[string]any{}},
			}}},
		},
	}
	assert.False(t, removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", testPoolNS, testLBName, testPoolName, testPoolNS))
}

func TestRemoveOriginPoolFromSpec_RouteDroppedWhenLastPoolRemoved(t *testing.T) {
	spec := map[string]any{
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("sanjeet-ns", "xc14163-op-route", 1),
					},
				},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "sanjeet-ns", "xc14163-lb", "xc14163-op-route", "sanjeet-ns")
	require.True(t, changed)
	_, hasRoutes := spec["routes"]
	assert.False(t, hasRoutes, "routes key must be deleted when the only route had its last origin pool removed")
}

func TestRemoveOriginPoolFromSpec_RouteDroppedKeepsOtherRoutes(t *testing.T) {
	spec := map[string]any{
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("default", "pool1", 1),
					},
				},
			},
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("default", "pool2", 1),
					},
				},
			},
			map[string]any{
				"redirect_route": map[string]any{},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	require.True(t, changed)

	routes, ok := spec["routes"].([]any)
	require.True(t, ok)
	require.Len(t, routes, 2)
	secondSimple := routes[0].(map[string]any)["simple_route"].(map[string]any)
	assert.Equal(t, []string{"pool2"}, poolNamesInList(t, secondSimple["origin_pools"]))
	_, isRedirect := routes[1].(map[string]any)["redirect_route"]
	assert.True(t, isRedirect)
}

func TestRemoveOriginPoolFromSpec_RouteNamespaceMismatchPreserved(t *testing.T) {
	spec := map[string]any{
		"routes": []any{
			map[string]any{
				"simple_route": map[string]any{
					"origin_pools": []any{
						poolEntry("other-ns", "pool1", 1),
					},
				},
			},
		},
	}

	changed := removeOriginPoolFromSpec(context.Background(), spec, "http_loadbalancers", "default", "lb1", "pool1", "default")
	assert.False(t, changed)
	routes, ok := spec["routes"].([]any)
	require.True(t, ok)
	require.Len(t, routes, 1)
}

func TestOriginPoolUnbind_RouteLastPoolDropsRoutesInPut(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	cfgPath := lbPath("config", testPoolNS, testLBName)
	lbBody := map[string]any{
		"metadata": unbindMetadata(testLBName, OriginPoolUnbindLabelValue),
		"spec": map[string]any{
			"routes": []any{
				map[string]any{
					"simple_route": map[string]any{
						"origin_pools": []any{
							poolEntry(testPoolNS, testPoolName, 1),
						},
					},
				},
			},
		},
	}
	f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lbBody))
	f.on(http.MethodPut, cfgPath, http.StatusOK, `{}`)

	require.NoError(t, callOriginPoolUnbind(t, f, lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName))))

	_, bodies := f.snapshot()
	spec := decodePutSpec(t, bodies, cfgPath)
	_, hasRoutes := spec["routes"]
	assert.False(t, hasRoutes, "PUT spec must omit routes when the only route is dropped")
}

// TestOriginPoolUnbind_LabelPermission verifies that a load balancer is changed only
// when the pool and the load balancer both carry the unbind label with value "true".
func TestOriginPoolUnbind_LabelPermission(t *testing.T) {
	ref := lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName))
	cfgPath := lbPath("config", testPoolNS, testLBName)

	tests := []struct {
		name      string
		poolValue string
		lbValue   string
		allowed   bool
	}{
		{name: "both-true", poolValue: "true", lbValue: "true", allowed: true},
		{name: "lb-without-label", poolValue: "true"},
		{name: "pool-without-label", lbValue: "true"},
		{name: "no-labels"},
		{name: "lb-value-no", poolValue: "true", lbValue: "no"},
		{name: "both-false", poolValue: "false", lbValue: "false"},
		{name: "both-yes", poolValue: "yes", lbValue: "yes"},
		{name: "both-True", poolValue: "True", lbValue: "True"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeConfigServer()
			servePool(t, f, tc.poolValue)
			lb := lbWithPools(testPoolName, "pool2")
			lb["metadata"] = unbindMetadata(testLBName, tc.lbValue)
			f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lb))
			f.on(http.MethodPut, cfgPath, http.StatusOK, `{}`)

			err := callOriginPoolUnbind(t, f, ref)

			_, bodies := f.snapshot()
			if tc.allowed {
				require.NoError(t, err)
				assert.Equal(t, []string{"pool2"}, poolNamesInList(t, decodePutSpec(t, bodies, cfgPath)["default_route_pools"]))
				return
			}
			// Without the exact label on both objects the load balancer stays unchanged.
			require.ErrorIs(t, err, ErrOriginPoolUnbindNotAllowed)
			assert.True(t, IsOriginPoolUnbindNotAllowed(err))
			assert.True(t, strings.HasPrefix(err.Error(), "origin pool default/pool1 is still used by"), err.Error())
			assert.Contains(t, err.Error(), "http_loadbalancers default/lb1")
			assert.Contains(t, err.Error(), OriginPoolUnbindLabelHint)
			assert.Empty(t, bodies)
		})
	}
}

// TestOriginPoolUnbind_MixedReferrersChangeNothing verifies that one load balancer
// without the label blocks the PUT to every load balancer.
func TestOriginPoolUnbind_MixedReferrersChangeNothing(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	console := lbWithPools(testPoolName)
	console["metadata"] = unbindMetadata("console-lb", "")
	f.on(http.MethodGet, lbPath("config", testPoolNS, testLBName), http.StatusOK, mustJSON(t, lbWithPools(testPoolName)))
	f.on(http.MethodGet, lbPath("config", testPoolNS, "console-lb"), http.StatusOK, mustJSON(t, console))
	f.on(http.MethodPut, lbPath("config", testPoolNS, testLBName), http.StatusOK, `{}`)

	err := callOriginPoolUnbind(t, f, lbConflictText(
		schemaRef("views.http_loadbalancer", testPoolNS, testLBName),
		schemaRef("views.http_loadbalancer", testPoolNS, "console-lb"),
	))

	require.ErrorIs(t, err, ErrOriginPoolUnbindNotAllowed)
	assert.Contains(t, err.Error(), "http_loadbalancers default/console-lb")
	assert.NotContains(t, err.Error(), "default/lb1")
	_, bodies := f.snapshot()
	assert.Empty(t, bodies)
}

// TestOriginPoolUnbind_DuplicateReferrerUpdatedOnce verifies that a load balancer named
// twice in the 409 body is updated once.
func TestOriginPoolUnbind_DuplicateReferrerUpdatedOnce(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	cfgPath := lbPath("config", testPoolNS, testLBName)
	f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lbWithPools(testPoolName, "pool2")))
	f.on(http.MethodPut, cfgPath, http.StatusOK, `{}`)
	ref := schemaRef("views.http_loadbalancer", testPoolNS, testLBName)

	require.NoError(t, callOriginPoolUnbind(t, f, lbConflictText(ref, ref)))

	reqs, _ := f.snapshot()
	puts := 0
	for _, r := range reqs {
		if r == http.MethodPut+" "+cfgPath {
			puts++
		}
	}
	assert.Equal(t, 1, puts)
}

// TestOriginPoolUnbind_ReturnsChangedLoadBalancers verifies that the hook reports each
// load balancer it changed, with the dropped routes, for the apply warning.
func TestOriginPoolUnbind_ReturnsChangedLoadBalancers(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, OriginPoolUnbindLabelValue)
	cfgPath := lbPath("config", testPoolNS, testLBName)
	lb := lbWithPools("pool2")
	lb["spec"].(map[string]any)["routes"] = []any{
		map[string]any{"simple_route": map[string]any{"origin_pools": []any{poolEntry(testPoolNS, testPoolName, 1)}}},
	}
	f.on(http.MethodGet, cfgPath, http.StatusOK, mustJSON(t, lb))
	f.on(http.MethodPut, cfgPath, http.StatusOK, `{}`)
	c := startFakeConfigServer(t, f)

	changed, err := OriginPoolUnbindReferencingObjects(context.Background(), c, testPoolNS, testPoolName,
		lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName)))

	require.NoError(t, err)
	assert.Equal(t, []string{"http_loadbalancers default/lb1 (1 route(s) whose only origin pool was this pool removed)"}, changed)
}

// TestOriginPoolUnbind_DeniedReturnsNoChanges verifies that a denied unbind reports no
// changed load balancers, so no apply warning is shown.
func TestOriginPoolUnbind_DeniedReturnsNoChanges(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, "")
	f.on(http.MethodGet, lbPath("config", testPoolNS, testLBName), http.StatusOK, mustJSON(t, lbWithPools(testPoolName)))
	c := startFakeConfigServer(t, f)

	changed, err := OriginPoolUnbindReferencingObjects(context.Background(), c, testPoolNS, testPoolName,
		lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName)))

	require.ErrorIs(t, err, ErrOriginPoolUnbindNotAllowed)
	assert.Empty(t, changed)
}

func TestOriginPoolUnbindWarning(t *testing.T) {
	msg := OriginPoolUnbindWarning("ns", "op", []string{"http_loadbalancers ns/lb1", "tcp_loadbalancers ns/lb2"})

	assert.Contains(t, msg, "removed origin pool ns/op from these load balancers")
	assert.Contains(t, msg, OriginPoolUnbindLabelHint)
	assert.Contains(t, msg, "\n  - http_loadbalancers ns/lb1\n  - tcp_loadbalancers ns/lb2\n")
}

// TestOriginPoolUnbind_DetachedLoadBalancerDoesNotBlock verifies that a load balancer
// without the label that no longer references the pool (Terraform already updated it in
// the same apply) does not block the delete.
func TestOriginPoolUnbind_DetachedLoadBalancerDoesNotBlock(t *testing.T) {
	f := newFakeConfigServer()
	servePool(t, f, "")
	lb := lbWithPools("pool2")
	lb["metadata"] = unbindMetadata(testLBName, "")
	f.on(http.MethodGet, lbPath("config", testPoolNS, testLBName), http.StatusOK, mustJSON(t, lb))

	err := callOriginPoolUnbind(t, f, lbConflictText(schemaRef("views.http_loadbalancer", testPoolNS, testLBName)))

	require.NoError(t, err)
	_, bodies := f.snapshot()
	assert.Empty(t, bodies)
}
