package server

import (
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
)

// smbios is the value the menu sends: maker, product, version, family, serial, maker and name of the mainboard.
func smbios(fields ...string) string {
	for i, f := range fields {
		fields[i] = hex.EncodeToString([]byte(f))
	}
	return strings.Join(fields, ".")
}

func TestReadMachine(t *testing.T) {
	for _, c := range []struct{ smbios, model, serial string }{
		{smbios("LENOVO", "10T8S0AB00", "ThinkCentre M720q", "ThinkCentre M720q", "PC0ABCDE", "LENOVO", "3136"), "Lenovo ThinkCentre M720q", "PC0ABCDE"},
		{smbios("LENOVO", "82JU", "Lenovo Legion 5 15ACH6H", "Legion 5 15ACH6H", "", "", ""), "Lenovo Legion 5 15ACH6H", ""},
		{smbios("LENOVO", "20XX", "None", "ThinkPad T14", "", "", ""), "Lenovo ThinkPad T14", ""},
		{smbios("LENOVO", "20XX", "", "", "", "", ""), "Lenovo 20XX", ""},
		{smbios("Dell Inc.", "OptiPlex 7050", "", "OptiPlex", "ABC1234", "Dell Inc.", "0NW6H5"), "Dell OptiPlex 7050", "ABC1234"},
		{smbios("Hewlett-Packard", "HP EliteDesk 800 G1 SFF", "", "", "", "", ""), "HP EliteDesk 800 G1 SFF", ""},
		{smbios("HPE", "ProLiant MicroServer Gen10 Plus", "", "", "", "", ""), "HPE ProLiant MicroServer Gen10 Plus", ""},
		{smbios("System manufacturer", "System Product Name", "System Version", "", "System Serial Number", "ASUSTeK COMPUTER INC.", "PRIME B450-PLUS"), "ASUS PRIME B450-PLUS", ""},
		{smbios("To Be Filled By O.E.M.", "To Be Filled By O.E.M.", "", "", "To Be Filled By O.E.M.", "ASRock", "B450M Pro4"), "ASRock B450M Pro4", ""},
		{smbios("Micro-Star International Co., Ltd.", "MS-7C91", "1.0", "", "Default string", "Micro-Star International Co., Ltd.", "MAG B550 TOMAHAWK (MS-7C91)"), "MSI MAG B550 TOMAHAWK (MS-7C91)", ""},
		{smbios("Supermicro", "Super Server", "0123456789", "", "0123456789", "Supermicro", "X11SSL-F"), "Supermicro X11SSL-F", ""},
		{smbios("QEMU", "Standard PC (Q35 + ICH9, 2009)", "pc-q35-9.2", "", "", "", ""), "", ""},
		{smbios("innotek GmbH", "VirtualBox", "1.2", "", "0", "", ""), "VirtualBox", ""},
		{smbios("Default string", "Default string", "", "", "", "Default string", "Default string"), "", ""},
		{smbios("Müller & Söhne GmbH", "  Büro\x00\x1b[31m\xe2\x80\xae  <b>#1</b> \xff", "", "", "", "", ""), "Müller & Söhne Büro[31m <b>#1</b>", ""},
		{smbios("Acme", strings.Repeat("ä", 500), "", "", "", "", ""), "Acme " + strings.Repeat("ä", 64), ""},
		{"......", "", ""}, {"", "", ""}, {"zz.4", "", ""}, {strings.Repeat(".", 50), "", ""},
	} {
		if model, serial, _ := readMachine(c.smbios); model != c.model || serial != c.serial {
			t.Errorf("got %q %q, want %q %q", model, serial, c.model, c.serial)
		}
	}
}

// The model comes with the menu, stays when an iPXE does not tell it, and is in the database.
func TestClientModel(t *testing.T) {
	ts := newTestApp(t)
	c := ts.loggedIn(t)
	if !strings.Contains(ts.menu(t), "&"+smbiosQuery+" ||") {
		t.Error("the menu does not send it")
	}
	for _, q := range []string{"&smbios=" + smbios("LENOVO", "10T8", "ThinkCentre M720q", "", "PC0", "", ""), "&smbios=......", ""} {
		ts.want(t, http.DefaultClient, "GET", "/client/next?mac="+mac1+"&platform=efi"+q, "", 200, noWish)
		ts.want(t, c, "GET", "/api/v1/machines", "", 200, `"maker":"QEMU","model":"Lenovo ThinkCentre M720q","serial":"PC0"`)
	}
	ts.app.clients.save()
	cs, err := newClients(ts.app.db, newEvents())
	if err != nil {
		t.Fatal(err)
	}
	if m := cs.byMAC[mac1]; m == nil || m.Model != "Lenovo ThinkCentre M720q" || m.Serial != "PC0" {
		t.Errorf("in the database: %+v", m)
	}
}
