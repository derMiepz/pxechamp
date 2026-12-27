package server

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRestart(t *testing.T) {
	ts := withTool(t)
	c := ts.loggedIn(t)
	path := "/api/v1/machines/" + mac1
	ts.want(t, http.DefaultClient, "POST", path+"/restart", "", 401, "")
	http.Get(ts.URL + "/client/next?platform=efi&mac=" + mac1)
	ts.want(t, c, "POST", path+"/restart", "", 404, "no Linux")
	conn, _ := ts.typedLinux(t, mac1, "nas")
	ts.app.clients.mu.Lock()
	ts.app.clients.byMAC[mac1].pass.Sent = true
	ts.app.clients.mu.Unlock()
	ts.want(t, c, "PUT", path, `{"next":"tool"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"here":true`)
	ts.want(t, c, "POST", path+"/now", "", 409, "Linux runs there")
	ts.want(t, c, "POST", path+"/restart", "", 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"seen":true,"here":true,"restart":"network"}`)
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"next":{"id":"tool"`) // until the menu takes it
	ts.want(t, c, "GET", path+"/log", "", 200, "Rebooted in the web UI")
	ts.want(t, c, "POST", path+"/restart", "", 409, "already")
	conn.Close()
	for ts.app.consoles.get(mac1) != nil {
		time.Sleep(10 * time.Millisecond)
	}
	if got := ts.get(t, "/client/next?platform=efi&mac="+mac1); got != "#!ipxe\n"+loading+"set target tool\n" {
		t.Errorf("the next boot: %q", got)
	}
	ts.want(t, c, "GET", path+"/log", "", 200, "Rebooted in the web UI") // a new log, which begins with it
	if status, body := ts.call(t, c, "GET", "/api/v1/machines", ""); status != 200 || strings.Contains(body, `"restart"`) {
		t.Errorf("it is back: %s", body)
	}
}
