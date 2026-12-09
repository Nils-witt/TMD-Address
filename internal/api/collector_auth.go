package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
)

// requireAdminGroup lets only members of group past it. With
// no group configured nobody does, and API tokens never do: they carry no
// groups.
func requireAdminGroup(group string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, _ := principalFrom(c.Request.Context())

		switch {
		case group == "":
			writeError(c, http.StatusForbidden, "managing collectors is disabled: set COLLECTOR_ADMIN_GROUP")
		case p.APITokenID != nil:
			writeError(c, http.StatusForbidden, "API tokens cannot manage collectors")
		case p.OIDC == nil || !p.OIDC.InGroup(group):
			writeError(c, http.StatusForbidden, fmt.Sprintf("managing collectors requires membership in the group %q", group))
		}
	}
}
