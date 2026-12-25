// Package update defines the closed, pull-only node maintenance protocol.
package update

import "regexp"

var Stable = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)
var Digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Version and digest are observations only. They never flow into an install request.
type Version struct {
	Version, Boot, Platform string
}
type Report struct {
	Enrollment, Job, Phase, Latest, Digest string
}
type Reply struct {
	Job, Operation     string
	Expires            int64
	Version, Boot, Hub string
}
