package deploy

import "errors"

// ReadOnly, when set, refuses every change to a server: admin calls that
// would be audited, runs that change something, and sign-up tokens. Reads
// go on as ever.
var ReadOnly bool

// ErrReadOnly is what a change gets in read-only mode.
var ErrReadOnly = errors.New("read-only mode: interzone changes nothing on the server")

// masReads are the MAS commands that change nothing a person would see:
// listing, and the session interzone signs in with to read.
var masReads = map[string]bool{"list-admin-users": true, "issue-compatibility-token": true}
