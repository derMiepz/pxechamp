//go:build !dev

package server

import "net/http"

// devBuild: see dev.go.
const (
	devBuild      = false
	devPassword   = ""
	defaultData   = "/var/lib/pxechamp"
	defaultListen = ":7930"
)

func (app *webApp) registerDev(mux, api *http.ServeMux) {}

func (app *webApp) startDev() {}
