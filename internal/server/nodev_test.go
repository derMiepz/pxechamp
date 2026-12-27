//go:build !dev

package server

import "testing"

// the dev page's endpoints exist only with -tags dev
func TestNoDevEndpoints(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	ts.want(t, c, "GET", "/api/dev", "", 404, "no such API endpoint")
	ts.want(t, c, "POST", "/api/dev/reset-password", "", 404, "no such API endpoint")
	ts.want(t, c, "GET", "/api/state", "", 200, `"dev":false`)
}
