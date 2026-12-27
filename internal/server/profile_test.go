package server

import (
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
)

func TestClientName(t *testing.T) {
	ts := newTestApp(t)
	c, path := ts.loggedIn(t), "/api/v1/machines/"+mac1
	ts.next(t, mac1, "efi")
	ts.want(t, c, "PUT", path, `{}`, 400, "is missing")
	ts.want(t, ts.browser(), "PUT", path, `{"name":"x"}`, 401, "")
	ts.want(t, c, "PUT", path, `{"name":" Living \n room\b ","notes":" Disk 2 \r\n\n is dead\b "}`, 204, "")
	ts.want(t, c, "PUT", path, `{"next":"local"}`, 204, "") // the name stays
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"name":"Living room","notes":"Disk 2\n\nis dead"`)
	again, err := newClients(ts.app.db, newEvents())
	if err != nil || again.byMAC[mac1].Name != "Living room" {
		t.Errorf("after a restart: %v", err)
	}
	ts.want(t, c, "PUT", path, `{"name":"","notes":"`+strings.Repeat("n", 1100)+`"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"name":"","notes":"`+strings.Repeat("n", 1000)+`"`)
}

const uuid1, uuid2 = "4c4c4544003510528051b4c04f473432", "8f2b6c1e90d74a35b1e67c0d5fa92e48"

// menu asks as a machine with this mainboard does in the menu.
func (ts *testApp) menuOf(t *testing.T, mac, serial, uuid string) {
	t.Helper()
	ts.want(t, http.DefaultClient, "GET", "/client/next?platform=efi&mac="+mac+"&smbios="+smbios("Dell Inc.", "OptiPlex 7050", "", "", serial, "", "")+"."+uuid, "", 200, "#!ipxe")
}

func TestRealUUID(t *testing.T) {
	for id, want := range map[string]bool{
		uuid1: true, uuid2: true, "": false, "zz": false, uuid1[2:]: false,
		"00000000000000000000000000000000": false, "ffffffffffffffffffffffffffffffff": false,
		"03000200040005000006000700080009": false, "00020003000400050006000700080009": false,
		"12345678123456789012123456789012": false, "000102030405060708090a0b0c0d0e0f": false,
	} {
		if realUUID(id) != want {
			t.Errorf("%s: want %v", id, want)
		}
	}
}

// The same machine with another network card is one in the list, under the MAC that it booted from last.
func TestNetworkCards(t *testing.T) {
	const mac2, mac3 = "52:54:00:99:00:02", "52:54:00:99:00:03"
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.menuOf(t, mac1, "ABC1234", uuid1)
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"name":"NAS","next":"local"}`, 204, "")
	ts.want(t, http.DefaultClient, "GET", "/client/next?platform=efi&mac="+mac2+"&smbios="+smbios("Dell Inc.", "OptiPlex 7050", "", "", "ABC1234", "", "")+"."+uuid1, "", 200, "set target local")
	if m := cs.byMAC[mac2]; len(cs.byMAC) != 1 || m == nil || m.Name != "NAS" || !slices.Equal(m.MACs, []string{mac1}) {
		t.Fatalf("not one machine: %+v", cs.byMAC)
	}
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac1, `{"notes":"by its other MAC"}`, 204, "")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"macs":["`+mac1+`"]`)

	// the card moves on to another machine, the wish stays with the first one
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac2, `{"next":"local"}`, 204, "")
	ts.menuOf(t, mac2, "XYZ9876", uuid2)
	if a, b := cs.byMAC[mac1], cs.byMAC[mac2]; len(cs.byMAC) != 2 || a.Name != "NAS" || a.Next != "local" || a.Serial != "ABC1234" || b.Name != "" || b.Next != "" || b.Serial != "XYZ9876" {
		t.Fatalf("the card took something along: %+v %+v", a, b)
	}
	cs.save()
	if again, err := newClients(ts.app.db, newEvents()); err != nil || len(again.byMAC) != 2 || again.byMAC[mac1].ID != uuid1+" ABC1234" {
		t.Errorf("after a restart: %v", err)
	}

	// not certain: no serial number, a UUID of many boards, another name
	for _, m := range [][3]string{{"52:54:00:99:01:01", "To be filled by O.E.M.", uuid1}, {"52:54:00:99:01:02", "ABC1234", "03000200040005000006000700080009"}} {
		ts.menuOf(t, m[0], m[1], m[2])
	}
	if len(cs.byMAC) != 4 {
		t.Errorf("%d machines, want 4", len(cs.byMAC))
	}
	ts.next(t, mac3, "efi")
	ts.want(t, c, "PUT", "/api/v1/machines/"+mac3, `{"name":"other"}`, 204, "")
	ts.menuOf(t, mac3, "ABC1234", uuid1)
	if len(cs.byMAC) != 5 {
		t.Errorf("%d machines, want 5", len(cs.byMAC))
	}
}

// Turning on wakes every network card, and whichever boots is this machine.
func TestWakeNetworkCards(t *testing.T) {
	const mac2 = "52:54:00:99:00:02"
	ts := newTestApp(t)
	c, cs := ts.loggedIn(t), ts.app.clients
	ts.menuOf(t, mac2, "ABC1234", uuid1)
	ts.menuOf(t, mac1, "ABC1234", uuid1)
	var sent []string
	ts.app.about.PXE, ts.app.sendWake = true, func(_ string, macs ...string) error {
		sent = macs
		return nil
	}
	ts.want(t, c, "POST", "/api/v1/machines/"+mac2+"/wake", "", 204, "") // the one from before
	if !slices.Equal(sent, []string{mac1, mac2}) {
		t.Errorf("sent to %v", sent)
	}
	hw, _ := net.ParseMAC(mac2)
	req, _ := dhcpv4.NewDiscovery(hw, dhcpv4.WithOption(dhcpv4.OptClassIdentifier("PXEClient:Arch:00007")))
	cs.sawDHCP(req, "snponly.efi")
	ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"came":"network"`)
	ts.want(t, http.DefaultClient, "GET", "/client/next?platform=efi&mac="+mac2+"&smbios="+smbios("Dell Inc.", "OptiPlex 7050", "", "", "ABC1234", "", "")+"."+uuid1, "", 200, "set hold 600000")
	if len(cs.byMAC) != 1 {
		t.Errorf("%d machines, want 1", len(cs.byMAC))
	}
}

// Two that run at the same time are two, whatever their firmware says, also later.
func TestSharedID(t *testing.T) {
	const mac2 = "52:54:00:99:00:02"
	ts := newTestApp(t)
	cs := ts.app.clients
	ts.menuOf(t, mac1, "ABC1234", uuid1)
	cs.consoles.byMAC[mac1] = &console{scr: &screen{linux: &linuxState{seen: time.Now()}}}
	ts.menuOf(t, mac2, "ABC1234", uuid1)
	delete(cs.consoles.byMAC, mac1)
	ts.menuOf(t, mac1, "ABC1234", uuid1)
	if len(cs.byMAC) != 2 {
		t.Errorf("%d machines, want 2", len(cs.byMAC))
	}
}

// The page shows the last five boots: the last one, and those before it.
func TestHistory(t *testing.T) {
	ts := withTool(t)
	c, path := ts.loggedIn(t), "/api/v1/machines/"+mac1
	ts.want(t, c, "GET", path, "", 404, "no machine")
	ts.next(t, mac1, "efi")
	ts.want(t, c, "GET", path, "", 200, `{"boots":[],"installed":null`)
	boot := func(labels ...string) {
		for _, l := range labels {
			ts.app.clients.mu.Lock()
			ts.app.clients.starts(ts.app.clients.byMAC[mac1], target{label: l})
			ts.app.clients.mu.Unlock()
		}
	}
	boot("Hardware test", "Hardware test · 1 min", "A", "A", "B", "C", "D", "E")
	var got []string
	for _, b := range ts.app.clients.byMAC[mac1].Boots {
		got = append(got, b.Entry)
	}
	if strings.Join(got, " ") != "D C B A" {
		t.Errorf("boots before the last one: %v", got)
	}
	ts.want(t, c, "GET", path, "", 200, `{"boots":[{"label":"D","at":"`)
}
