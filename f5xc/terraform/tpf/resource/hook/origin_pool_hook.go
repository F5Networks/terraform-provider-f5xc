//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-log/tflog"

	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/client"
)

// OriginPoolUnbindReferencingObjects parses an F5XC 409 conflict error raised when
// deleting an origin_pool, finds any referring load balancers (http_loadbalancer,
// tcp_loadbalancer, cdn_loadbalancer, etc.), and removes the origin pool from their
// spec on the F5XC API so the pool can subsequently be deleted.
//
// This fixes the case where, in a single `terraform apply`, a user deletes an
// origin_pool while updating a load balancer to stop referencing it. Terraform may
// attempt the origin_pool delete before/while the LB still references it, and the
// API rejects the delete with a 409 "is still being referred by" error. This reactive
// unbind hook detaches the pool reference from the LBs Terraform manages, allowing the
// delete to be retried successfully.
//
// An origin pool can be referenced from a load balancer spec in three places:
//   - spec.default_route_pools[].pool                 (default route pools)
//   - spec.default_pool_list.pools[].pool             (origin_pool_choice = default_pool_list)
//   - spec.routes[].simple_route.origin_pools[].pool  (per-route origin pools)
//
// The hook cannot see if Terraform changes the load balancer in the same apply, so it
// changes load balancers only when the pool and every referring load balancer carry
// OriginPoolUnbindLabelKey = OriginPoolUnbindLabelValue. It checks every referrer before
// any PUT; when one lacks the label, it changes no load balancer and returns
// ErrOriginPoolUnbindNotAllowed. It returns the load balancers it changed, also when a
// later PUT fails.
func OriginPoolUnbindReferencingObjects(
	ctx context.Context,
	apiClient *client.APIClient,
	poolNamespace, poolName string,
	errText string,
) ([]string, error) {
	if apiClient == nil || apiClient.RestClient == nil {
		return nil, fmt.Errorf("OriginPoolUnbindReferencingObjects: apiClient or RestClient is nil")
	}
	referringObjs := ParseReferringObjects(errText)
	if len(referringObjs) == 0 {
		tflog.Info(ctx, fmt.Sprintf("[hook] OriginPool: no referring objects found in error text: %s", errText))
		return nil, nil
	}
	baseURL := strings.TrimRight(apiClient.RestClient.URL, "/")
	pool, _, err := fetchOriginPoolObject(ctx, apiClient, baseURL, poolNamespace, "origin_pools", poolName)
	if err != nil {
		return nil, err
	}
	poolAllowed := hasOriginPoolUnbindLabel(pool)

	type update struct {
		id     string
		url    string
		object map[string]any
		change string
	}
	var updates []update
	var denied []string
	seen := map[string]bool{} // The 409 body names each referrer twice.
	for _, obj := range referringObjs {
		ns := obj.Namespace
		if ns == "" {
			ns = poolNamespace
		}
		id := fmt.Sprintf("%s %s/%s", obj.Kind, ns, obj.Name)
		if seen[id] {
			continue
		}
		seen[id] = true
		// The 409 error text repeats the pool being deleted in its "DeleteResource: ..."
		// prefix; the generic parser also picks that up.
		if !isLoadBalancerKind(obj.Kind) {
			tflog.Info(ctx, fmt.Sprintf("[hook] OriginPool: skipping non-load-balancer referrer %s", id))
			continue
		}
		parentObj, targetURL, err := fetchOriginPoolObject(ctx, apiClient, baseURL, ns, obj.Kind, obj.Name)
		if err != nil {
			return nil, err
		}
		spec, ok := parentObj["spec"].(map[string]any)
		if !ok || spec == nil {
			continue
		}
		routesBefore := originPoolRouteCount(spec)
		if !removeOriginPoolFromSpec(ctx, spec, obj.Kind, ns, obj.Name, poolName, poolNamespace) {
			// Terraform may already have updated this load balancer in the same apply.
			tflog.Info(ctx, fmt.Sprintf("[hook] OriginPool: pool %q not found in %s spec, nothing to unbind", poolName, id))
			continue
		}
		if !poolAllowed || !hasOriginPoolUnbindLabel(parentObj) {
			// spec was edited only in memory; it is discarded without a PUT.
			denied = append(denied, id)
			continue
		}
		change := id
		if dropped := routesBefore - originPoolRouteCount(spec); dropped > 0 {
			change += fmt.Sprintf(" (%d route(s) whose only origin pool was this pool removed)", dropped)
		}
		updates = append(updates, update{id: id, url: targetURL, object: parentObj, change: change})
	}

	if len(denied) > 0 {
		return nil, &originPoolUnbindNotAllowedError{msg: fmt.Sprintf(
			"origin pool %s/%s is still used by %s; set %s on the origin pool and these load balancers "+
				"to allow removing the reference, or add lifecycle { create_before_destroy = true } to the origin pool",
			poolNamespace, poolName, strings.Join(denied, ", "), OriginPoolUnbindLabelHint)}
	}

	changed := make([]string, 0, len(updates))
	for _, u := range updates {
		updatedBody, err := json.Marshal(u.object)
		if err != nil {
			return changed, fmt.Errorf("failed to marshal updated %s JSON: %w", u.id, err)
		}
		if _, err := apiClient.RestClient.Execute(ctx, http.MethodPut, u.url, updatedBody); err != nil {
			return changed, fmt.Errorf("failed to update %s: %w", u.id, err)
		}
		changed = append(changed, u.change)
		tflog.Info(ctx, fmt.Sprintf("[hook] OriginPool: successfully unbound pool %q from %s", poolName, u.id))
	}
	return changed, nil
}

// OriginPoolUnbindLabelKey and OriginPoolUnbindLabelValue grant
// OriginPoolUnbindReferencingObjects permission to edit a load balancer. The pool and
// the load balancer must both carry exactly this key and value.
const (
	OriginPoolUnbindLabelKey   = "f5xc-terraform/unbind-group"
	OriginPoolUnbindLabelValue = "true"
)

// OriginPoolUnbindLabelHint is the HCL snippet that messages show to users.
const OriginPoolUnbindLabelHint = `labels = { "` + OriginPoolUnbindLabelKey + `" = "` + OriginPoolUnbindLabelValue + `" }`

// OriginPoolDestroyPlanNote is appended to the destroy plan warning of origin pools.
const OriginPoolDestroyPlanNote = " If load balancers still use this origin pool, the provider removes the pool from them " +
	"(and drops any route whose only origin pool is this pool) only when the origin pool and those load balancers carry " +
	OriginPoolUnbindLabelHint + ". Otherwise the delete fails and no load balancer is changed. " +
	"A labeled load balancer loses the reference even when this apply does not change it, so label only " +
	"load balancers whose references to this pool you remove in the same apply, or use " +
	"lifecycle { create_before_destroy = true } on the origin pool. " +
	"If this origin pool is the only default origin pool of a load balancer, that load balancer has no default " +
	"pool until this apply updates it."

// ErrOriginPoolUnbindNotAllowed reports that a referring load balancer or the pool lacks
// the unbind label, so no load balancer was changed and a retry cannot succeed.
var ErrOriginPoolUnbindNotAllowed = errors.New("origin pool unbind not allowed")

// originPoolUnbindNotAllowedError carries the user message and matches
// ErrOriginPoolUnbindNotAllowed without adding its text to the message.
type originPoolUnbindNotAllowedError struct{ msg string }

func (e *originPoolUnbindNotAllowedError) Error() string { return e.msg }

func (e *originPoolUnbindNotAllowedError) Is(target error) bool {
	return target == ErrOriginPoolUnbindNotAllowed
}

// IsOriginPoolUnbindNotAllowed reports whether err comes from a missing unbind label,
// so the delete must fail at once instead of retrying.
func IsOriginPoolUnbindNotAllowed(err error) bool {
	return errors.Is(err, ErrOriginPoolUnbindNotAllowed)
}

// OriginPoolUnbindWarning returns the apply warning that lists the load balancers
// OriginPoolUnbindReferencingObjects changed.
func OriginPoolUnbindWarning(poolNamespace, poolName string, changed []string) string {
	return fmt.Sprintf("The provider removed origin pool %s/%s from these load balancers, because the origin pool "+
		"and the load balancers carry %s:\n  - %s\nIf this apply does not change these load balancers, "+
		"update their configuration to match.",
		poolNamespace, poolName, OriginPoolUnbindLabelHint, strings.Join(changed, "\n  - "))
}

// originPoolRouteCount returns the number of entries in spec["routes"].
func originPoolRouteCount(spec map[string]any) int {
	routes, _ := spec["routes"].([]any)
	return len(routes)
}

// hasOriginPoolUnbindLabel reports whether an API object carries the unbind label with
// the exact required value.
func hasOriginPoolUnbindLabel(object map[string]any) bool {
	metadata, _ := object["metadata"].(map[string]any)
	labels, _ := metadata["labels"].(map[string]any)
	value, _ := labels[OriginPoolUnbindLabelKey].(string)
	return value == OriginPoolUnbindLabelValue
}

// fetchOriginPoolObject GETs an object from the config API, falling back to the public
// API, and returns it with the URL that served it.
func fetchOriginPoolObject(ctx context.Context, apiClient *client.APIClient, baseURL, ns, kind, name string) (map[string]any, string, error) {
	var fetchErr error
	for _, api := range []string{"config", "public"} {
		u := fmt.Sprintf("%s/%s/namespaces/%s/%s/%s", baseURL, api, ns, kind, name)
		var respBytes []byte
		respBytes, fetchErr = apiClient.RestClient.Execute(ctx, http.MethodGet, u, nil)
		if fetchErr != nil {
			continue
		}
		var object map[string]any
		if err := json.Unmarshal(respBytes, &object); err != nil {
			return nil, "", fmt.Errorf("failed to parse %s %s/%s JSON: %w", kind, ns, name, err)
		}
		return object, u, nil
	}
	return nil, "", fmt.Errorf("failed to fetch %s %s/%s: %w", kind, ns, name, fetchErr)
}

// isLoadBalancerKind reports whether a referring-object kind (as produced by
// ParseReferringObjects, e.g. "http_loadbalancers") is a load balancer view that can
// carry origin pool references. This filters out the origin pool's own object type that
// the generic 409 error parser also picks up from the "DeleteResource: ..." prefix.
func isLoadBalancerKind(kind string) bool {
	switch kind {
	case "http_loadbalancers", "tcp_loadbalancers", "udp_loadbalancers", "cdn_loadbalancers":
		return true
	default:
		return false
	}
}

// removeOriginPoolFromSpec removes any reference to (poolNamespace/poolName) from a load
// balancer spec map, covering spec.default_route_pools, spec.default_pool_list.pools and
// each route's simple_route.origin_pools list. It returns true when at least one reference
// was removed.
//
// The comparison matches on pool name, and additionally on namespace when the reference
// carries one (references frequently omit namespace when they live in the same namespace
// as the load balancer).
func removeOriginPoolFromSpec(
	ctx context.Context,
	spec map[string]any,
	kind, lbNamespace, lbName string,
	poolName, poolNamespace string,
) bool {
	changed := false
	// 1) spec.default_route_pools[].pool
	if rawPools, ok := spec["default_route_pools"].([]any); ok && rawPools != nil {
		filtered, removed := filterOriginPoolWithWeightList(rawPools, poolName, poolNamespace)
		if removed {
			changed = true
			tflog.Debug(ctx, fmt.Sprintf("[hook] OriginPool: pool %q found in default_route_pools on %s %s/%s", poolName, kind, lbNamespace, lbName))
			if len(filtered) == 0 {
				delete(spec, "default_route_pools")
			} else {
				spec["default_route_pools"] = filtered
			}
		}
	}
	// 2) spec.default_pool_list.pools[].pool
	//    default_pool_list is one variant of the required origin_pool_choice oneof and is a
	//    very common way an LB references origin pools by name. We only prune the matching
	//    pool from the list; we never remove the default_pool_list container itself, because
	//    origin_pool_choice is required and has no empty variant.
	if defaultPoolList, ok := spec["default_pool_list"].(map[string]any); ok && defaultPoolList != nil {
		if rawPools, ok := defaultPoolList["pools"].([]any); ok && rawPools != nil {
			filtered, removed := filterOriginPoolWithWeightList(rawPools, poolName, poolNamespace)
			if removed {
				changed = true
				tflog.Debug(ctx, fmt.Sprintf("[hook] OriginPool: pool %q found in default_pool_list on %s %s/%s", poolName, kind, lbNamespace, lbName))
				defaultPoolList["pools"] = filtered
			}
		}
	}
	// 3) spec.routes[].simple_route.origin_pools[].pool
	if removeOriginPoolFromRoutes(ctx, spec, kind, lbNamespace, lbName, poolName, poolNamespace) {
		changed = true
	}
	return changed
}

// removeOriginPoolFromRoutes prunes references to (poolNamespace/poolName) from each
// route's simple_route.origin_pools list in spec["routes"].
//
// Why: RouteTypeSimple.origin_pools enforces min_items = 1 in the F5XC schema. Updating a
// load balancer with an empty origin_pools slice causes the PUT to be rejected and leaves
// the origin pool delete failing with HTTP 409. Dropping any simple_route whose last pool
// was removed (and deleting spec["routes"] when no routes remain) keeps the intermediate
// PUT valid until Terraform applies the remaining load balancer changes.
//
// How: It iterates spec["routes"], filters matching pools via filterOriginPoolWithWeightList,
// updates origin_pools when pools remain, drops the route entry when origin_pools empties,
// and removes spec["routes"] if no routes remain.
//
// Parameters:
//   - ctx: context used for structured tflog messages
//   - spec: load balancer spec map to mutate in place
//   - kind: pluralized referrer resource kind (e.g. "http_loadbalancers")
//   - lbNamespace: namespace of the referring load balancer
//   - lbName: name of the referring load balancer
//   - poolName: name of the origin_pool being deleted
//   - poolNamespace: namespace of the origin_pool being deleted
//
// Returns:
//   - bool: true when at least one route pool reference was removed
func removeOriginPoolFromRoutes(
	ctx context.Context,
	spec map[string]any,
	kind, lbNamespace, lbName string,
	poolName, poolNamespace string,
) bool {
	rawRoutes, hasRoutes := spec["routes"].([]any)
	if !hasRoutes || rawRoutes == nil {
		return false
	}
	keptRoutes := make([]any, 0, len(rawRoutes))
	changed := false
	for _, rawRoute := range rawRoutes {
		route, isRouteMap := rawRoute.(map[string]any)
		if !isRouteMap {
			keptRoutes = append(keptRoutes, rawRoute)
			continue
		}
		simpleRoute, isSimpleRoute := route["simple_route"].(map[string]any)
		if !isSimpleRoute || simpleRoute == nil {
			keptRoutes = append(keptRoutes, rawRoute)
			continue
		}
		rawOriginPools, hasOriginPools := simpleRoute["origin_pools"].([]any)
		if !hasOriginPools || rawOriginPools == nil {
			keptRoutes = append(keptRoutes, rawRoute)
			continue
		}
		filtered, removed := filterOriginPoolWithWeightList(rawOriginPools, poolName, poolNamespace)
		if !removed {
			keptRoutes = append(keptRoutes, rawRoute)
			continue
		}
		changed = true
		tflog.Debug(ctx, fmt.Sprintf("[hook] OriginPool: pool %q found in a route's origin_pools on %s %s/%s", poolName, kind, lbNamespace, lbName))
		if len(filtered) > 0 {
			simpleRoute["origin_pools"] = filtered
			keptRoutes = append(keptRoutes, rawRoute)
		} else {
			tflog.Debug(ctx, fmt.Sprintf("[hook] OriginPool: route would have no origin pools left on %s %s/%s", kind, lbNamespace, lbName))
		}
	}
	if changed {
		if len(keptRoutes) == 0 {
			delete(spec, "routes")
		} else {
			spec["routes"] = keptRoutes
		}
	}
	return changed
}

// filterOriginPoolWithWeightList returns a copy of pools with any entry whose
// .pool reference matches (poolName[/poolNamespace]) removed, plus a bool indicating
// whether anything was removed.
func filterOriginPoolWithWeightList(pools []any, poolName, poolNamespace string) ([]any, bool) {
	removed := false
	filtered := make([]any, 0, len(pools))
	for _, raw := range pools {
		entry, ok := raw.(map[string]any)
		if !ok {
			filtered = append(filtered, raw)
			continue
		}
		poolRef, ok := entry["pool"].(map[string]any)
		if !ok || poolRef == nil {
			filtered = append(filtered, raw)
			continue
		}
		refName, _ := poolRef["name"].(string)
		if refName != poolName {
			filtered = append(filtered, raw)
			continue
		}
		// Name matches. If the reference carries a namespace, require it to match too.
		if refNS, ok := poolRef["namespace"].(string); ok && refNS != "" && poolNamespace != "" && refNS != poolNamespace {
			filtered = append(filtered, raw)
			continue
		}
		removed = true
	}
	return filtered, removed
}
