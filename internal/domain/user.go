package domain

import "time"

// User is someone who signed in with the OpenID provider, as their newest
// access token described them. A client certificate acts as the user it names.
type User struct {
	// Subject is the OIDC "sub".
	Subject  string   `db:"subject"`
	Username string   `db:"username"`
	Email    string   `db:"email"`
	Name     string   `db:"name"`
	Groups   []string `db:"groups"`
	// SignedInAt is when that token was issued.
	SignedInAt time.Time `db:"signed_in_at"`
}
