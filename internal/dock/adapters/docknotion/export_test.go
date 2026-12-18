package docknotion

// Test-only views of a Workspace's opened secrets.

// TokenOf is the connection's token.
func TokenOf(w Workspace) string { return w.token }

// PendingToken is the verification token awaiting an admin (ok=false once
// confirmed or when none arrived).
func PendingToken(w Workspace) (string, bool) {
	return w.verification, w.verification != "" && !w.Verified()
}
