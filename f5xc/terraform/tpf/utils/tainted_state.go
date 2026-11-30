//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package utils

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// httpStatusCodeRE matches "status code <NNN>" segments emitted by the F5 XC REST client.
var httpStatusCodeRE = regexp.MustCompile(`(?i)status code (\d{3})`)

// IsServerError reports whether err represents an HTTP 5xx server or gateway error.
//
// Why: Post-delete existence checks must only run when a delete request failed with an
// ambiguous upstream 5xx error (500..599, e.g. 502 Bad Gateway) where the backend may
// have already committed the deletion. Client errors such as 400, 403, or 409 actively
// reject deletion and must never be masked by a follow-up read or list check.
//
// How: Scans err.Error() for "status code <NNN>" using httpStatusCodeRE, parses the last
// matched three-digit status code, and checks whether it lies within 500..599 inclusive.
//
// Parameters:
//   - err: error returned by an F5 XC client call; nil always returns false.
//
// Returns:
//   - bool: true when err encodes an HTTP status code in the 500..599 range; false otherwise.
//
// Example:
//
//	if utils.IsServerError(deleteErr) {
//	    // Safe to verify whether the backend deleted the object before the 5xx failure.
//	}
func IsServerError(err error) bool {
	if err == nil {
		return false
	}

	matches := httpStatusCodeRE.FindAllStringSubmatch(err.Error(), -1)
	if len(matches) == 0 {
		return false
	}

	last := matches[len(matches)-1]
	if len(last) < 2 {
		return false
	}

	code, convErr := strconv.Atoi(last[1])
	if convErr != nil {
		return false
	}

	return code >= 500 && code <= 599
}

// SanitizeTaintedCreateState returns a copy of state suitable for persisting a tainted
// resource when a post-Create Read fails after the backend Create RPC already succeeded.
//
// Why: Terraform Core rejects any ApplyResourceChange NewState containing Unknown values
// with "Provider returned invalid result object after apply", yet leaving CreateResponse.State
// null loses track of the newly created remote object. Additionally, when Create returns error
// diagnostics, Terraform Plugin Framework skips its post-apply NullifyWriteOnlyAttributes pass,
// so any WriteOnly attributes overlaid from Config must also be cleared to null before returning.
//
// How: Clones state and recursively walks state.Raw alongside state.Schema, replacing every
// Unknown value and every WriteOnly schema attribute with a typed null tftypes.Value while
// preserving all known identifier and configuration attributes and deduplicating Set elements.
//
// Parameters:
//   - ctx:   request context used for structured warning logs if a fallback is needed.
//   - state: temporary state populated from the Create model prior to Read; may be nil or null.
//
// Returns:
//   - tfsdk.State: sanitized state with zero Unknown and zero non-null WriteOnly values.
//
// Example:
//
//	if response.Diagnostics.HasError() {
//	    response.State = utils.SanitizeTaintedCreateState(ctx, &tempState)
//	    return
//	}
func SanitizeTaintedCreateState(ctx context.Context, state *tfsdk.State) tfsdk.State {
	if state == nil {
		return tfsdk.State{}
	}

	out := *state
	if out.Raw.Type() == nil || out.Raw.IsNull() {
		return out
	}

	sanitized, err := sanitizeTaintedValue(out.Schema, tftypes.NewAttributePath(), out.Raw)
	if err != nil {
		tflog.Warn(ctx, fmt.Sprintf("Failed to sanitize tainted create state, falling back to null state: %s", err))
		out.Raw = tftypes.NewValue(out.Raw.Type(), nil)
		return out
	}

	out.Raw = sanitized
	return out
}

// isWriteOnlySchemaPath reports whether path resolves to a WriteOnly attribute in schemaStepper.
//
// Why: WriteOnly attributes must always be null in persisted Terraform state, and TPF skips its
// built-in write-only nullification pass whenever Create returns error diagnostics.
//
// How: Uses tftypes.WalkAttributePath on schemaStepper for non-root paths and checks whether the
// resolved schema node implements IsWriteOnly() bool returning true.
//
// Parameters:
//   - schemaStepper: resource schema implementing tftypes.AttributePathStepper (may be nil).
//   - p:             current attribute path inside state.Raw.
//
// Returns:
//   - bool: true when the schema attribute at p has WriteOnly enabled; false otherwise.
//
// Example:
//
//	wo := isWriteOnlySchemaPath(state.Schema, tftypes.NewAttributePath().WithAttributeName("password"))
func isWriteOnlySchemaPath(schemaStepper tftypes.AttributePathStepper, p *tftypes.AttributePath) bool {
	if schemaStepper == nil || p == nil || len(p.Steps()) == 0 {
		return false
	}

	stepResult, _, err := tftypes.WalkAttributePath(schemaStepper, p)
	if err != nil || stepResult == nil {
		return false
	}

	woAttr, ok := stepResult.(interface{ IsWriteOnly() bool })
	return ok && woAttr.IsWriteOnly()
}

// sanitizeTaintedValue recursively replaces Unknown and WriteOnly values in val with typed nulls.
//
// Why: Composite containers (Object, Map, List, Tuple, Set) may hold a mix of known identifiers
// that Terraform needs for taint tracking and Unknown/WriteOnly leaves that must be cleared.
//
// How: Checks WriteOnly and IsKnown at the current path first, then recurses into collection or
// object children, deduplicating Set elements in case multiple unknowns collapse to equal nulls.
//
// Parameters:
//   - schemaStepper: resource schema stepper used to detect WriteOnly attributes.
//   - p:             current tftypes.AttributePath within the state tree.
//   - val:           current tftypes.Value to sanitize.
//
// Returns:
//   - tftypes.Value: sanitized value of the identical tftypes.Type.
//   - error:         non-nil if unmarshaling or value validation fails.
//
// Example:
//
//	cleanVal, err := sanitizeTaintedValue(state.Schema, tftypes.NewAttributePath(), state.Raw)
func sanitizeTaintedValue(
	schemaStepper tftypes.AttributePathStepper,
	p *tftypes.AttributePath,
	val tftypes.Value,
) (tftypes.Value, error) {
	if isWriteOnlySchemaPath(schemaStepper, p) {
		return tftypes.NewValue(val.Type(), nil), nil
	}
	if !val.IsKnown() {
		return tftypes.NewValue(val.Type(), nil), nil
	}
	if val.IsNull() {
		return val, nil
	}

	switch val.Type().(type) {
	case tftypes.Object:
		var attrs map[string]tftypes.Value
		if err := val.As(&attrs); err != nil {
			return tftypes.Value{}, err
		}
		sanitized := make(map[string]tftypes.Value, len(attrs))
		for k, child := range attrs {
			cleanChild, err := sanitizeTaintedValue(schemaStepper, p.WithAttributeName(k), child)
			if err != nil {
				return tftypes.Value{}, err
			}
			sanitized[k] = cleanChild
		}
		if err := tftypes.ValidateValue(val.Type(), sanitized); err != nil {
			return tftypes.Value{}, err
		}
		return tftypes.NewValue(val.Type(), sanitized), nil

	case tftypes.Map:
		var elems map[string]tftypes.Value
		if err := val.As(&elems); err != nil {
			return tftypes.Value{}, err
		}
		sanitized := make(map[string]tftypes.Value, len(elems))
		for k, child := range elems {
			cleanChild, err := sanitizeTaintedValue(schemaStepper, p.WithElementKeyString(k), child)
			if err != nil {
				return tftypes.Value{}, err
			}
			sanitized[k] = cleanChild
		}
		if err := tftypes.ValidateValue(val.Type(), sanitized); err != nil {
			return tftypes.Value{}, err
		}
		return tftypes.NewValue(val.Type(), sanitized), nil

	case tftypes.List, tftypes.Tuple:
		var elems []tftypes.Value
		if err := val.As(&elems); err != nil {
			return tftypes.Value{}, err
		}
		sanitized := make([]tftypes.Value, 0, len(elems))
		for i, child := range elems {
			cleanChild, err := sanitizeTaintedValue(schemaStepper, p.WithElementKeyInt(i), child)
			if err != nil {
				return tftypes.Value{}, err
			}
			sanitized = append(sanitized, cleanChild)
		}
		if err := tftypes.ValidateValue(val.Type(), sanitized); err != nil {
			return tftypes.Value{}, err
		}
		return tftypes.NewValue(val.Type(), sanitized), nil

	case tftypes.Set:
		var elems []tftypes.Value
		if err := val.As(&elems); err != nil {
			return tftypes.Value{}, err
		}
		sanitized := make([]tftypes.Value, 0, len(elems))
		for _, child := range elems {
			cleanChild, err := sanitizeTaintedValue(schemaStepper, p.WithElementKeyValue(child), child)
			if err != nil {
				return tftypes.Value{}, err
			}
			sanitized = append(sanitized, cleanChild)
		}
		deduped := deduplicateTftypesSlice(sanitized)
		if err := tftypes.ValidateValue(val.Type(), deduped); err != nil {
			return tftypes.Value{}, err
		}
		return tftypes.NewValue(val.Type(), deduped), nil

	default:
		return val, nil
	}
}

// deduplicateTftypesSlice removes duplicate tftypes.Value entries while preserving order.
//
// Why: Converting multiple Unknown elements inside a tftypes.Set into null (or nullifying
// unknown fields inside set objects) can produce identical elements that would violate Set
// uniqueness invariants when marshaled over the Terraform protocol.
//
// How: Compares each candidate against previously retained elements using tftypes.Value.Equal.
//
// Parameters:
//   - elems: slice of sanitized set elements.
//
// Returns:
//   - []tftypes.Value: slice containing only unique elements in first-seen order.
//
// Example:
//
//	unique := deduplicateTftypesSlice(elems)
func deduplicateTftypesSlice(elems []tftypes.Value) []tftypes.Value {
	if len(elems) <= 1 {
		return elems
	}

	unique := make([]tftypes.Value, 0, len(elems))
	for _, candidate := range elems {
		alreadyPresent := false
		for _, existing := range unique {
			if existing.Equal(candidate) {
				alreadyPresent = true
				break
			}
		}
		if !alreadyPresent {
			unique = append(unique, candidate)
		}
	}
	return unique
}
