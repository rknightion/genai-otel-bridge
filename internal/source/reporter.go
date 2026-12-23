// SPDX-License-Identifier: Apache-2.0

package source

import "time"

// Reporter sends a loop's operational signals with its configured identity.
// An unset hook, including in a zero Reporter, is a no-op.
type Reporter struct {
	loop, instance   string
	onAuthError      func(loop, source string)
	onDataIncomplete func(loop, source string, reason IncompleteReason)
	onCapability     func(loop, source, graph string, state CapabilityState)
	onBucketRevised  func(loop, source string, age time.Duration)
	onMetadata       func(loop, source string, stats MetadataStats)
}

// Reporter binds hooks to the bare loop name and configured source instance.
func (d Deps) Reporter(loop, instance string) Reporter {
	return Reporter{
		loop: loop, instance: instance,
		onAuthError: d.OnAuthError, onDataIncomplete: d.OnDataIncomplete,
		onCapability: d.OnCapability, onBucketRevised: d.OnBucketRevised,
		onMetadata: d.OnMetadata,
	}
}

// AuthError reports an upstream credential failure (401 or 403).
func (r Reporter) AuthError() {
	if r.onAuthError != nil {
		r.onAuthError(r.loop, r.instance)
	}
}

// DataIncomplete reports a gap for the given reason.
func (r Reporter) DataIncomplete(reason IncompleteReason) {
	if r.onDataIncomplete != nil {
		r.onDataIncomplete(r.loop, r.instance, reason)
	}
}

// Capability reports the state of an upstream graph or endpoint.
func (r Reporter) Capability(graph string, state CapabilityState) {
	if r.onCapability != nil {
		r.onCapability(r.loop, r.instance, graph, state)
	}
}

// BucketRevised reports the lateness of a revision to an already settled bucket.
func (r Reporter) BucketRevised(age time.Duration) {
	if r.onBucketRevised != nil {
		r.onBucketRevised(r.loop, r.instance, age)
	}
}

// Metadata reports metadata selection before delivery.
func (r Reporter) Metadata(stats MetadataStats) {
	if r.onMetadata != nil {
		r.onMetadata(r.loop, r.instance, stats)
	}
}
