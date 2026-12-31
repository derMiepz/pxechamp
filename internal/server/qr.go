package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log/slog"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/wubbl0rz/pxechamp/internal/qrcode"
)

// webURL is where a person opens the web UI: the setting, for a proxy with https, else the address
// that the machines use. Machines never get it, they stay on netInfo.base.
func (app *webApp) webURL() string {
	return settingOr(app.db, "web_address", app.net.Load().base)
}

// maxWebAddress is the longest address whose code fits beside the overview of Quick install on a
// console of 80x25: with /install/MAC that is a code of version 4, 41x21 characters.
const maxWebAddress = 78 - len("/install/00:00:00:00:00:00")

var webHost = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?)*\.?$`)

// cleanWebAddress checks the setting and returns it in small letters and without a slash at the end.
func cleanWebAddress(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", nil
	}
	u, err := url.Parse(s)
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		return "", errors.New("the address starts with https:// or http://")
	}
	if err != nil {
		return "", errors.New("this is no address like https://pxechamp.example.com")
	}
	if strings.ContainsAny(s, "?#@") || u.Path != "" && u.Path != "/" {
		return "", errors.New("only the name and the port, nothing after them and no user")
	}
	ip, err := netip.ParseAddr(strings.Trim(u.Hostname(), "[]"))
	if err != nil && !webHost.MatchString(u.Hostname()) || ip.Zone() != "" {
		return "", errors.New("the name has only the letters a to z, digits, dots and hyphens")
	}
	if port, err := strconv.Atoi(u.Port()); strings.HasSuffix(u.Host, ":") || u.Port() != "" && (err != nil || port < 1 || port > 65535) {
		return "", errors.New("the port is not 1 to 65535")
	}
	if s = u.Scheme + "://" + u.Host; len(s) > maxWebAddress {
		return "", fmt.Errorf("the address has %d characters, the QR code at a machine has room for %d", len(s), maxWebAddress)
	}
	return s, nil
}

// paintAhead paints the picture for the machine at ip, which has just loaded the menu and asks for it next: that
// takes a Raspberry Pi some tenths of a second.
func (app *webApp) paintAhead(ip string) {
	name, ahead := app.randomSplash(), make(chan []byte, 1)
	app.clients.mu.Lock()
	c := app.clients.at(ip)
	if c == nil {
		app.clients.mu.Unlock()
		return
	}
	c.splash, c.ahead = name, ahead
	mac := c.MAC
	app.clients.mu.Unlock()
	ahead <- app.paintMenu(name, mac)
}

// splashFor returns a picture for the boot menu of mac, with a QR code that opens its page. again: the one it had.
func (app *webApp) splashFor(mac string, again bool) []byte {
	name := app.randomSplash()
	if mac = parseMAC(mac); mac == "" {
		return app.splashFile(name)
	}
	var ahead chan []byte
	app.clients.mu.Lock()
	if c := app.clients.byMAC[mac]; c != nil {
		ahead, c.ahead = c.ahead, nil
		if (again || ahead != nil) && c.splash != "" {
			name = c.splash
		}
		c.splash = name
	}
	app.clients.mu.Unlock()
	if ahead != nil {
		return <-ahead
	}
	return app.paintMenu(name, mac)
}

func (app *webApp) paintMenu(name, mac string) []byte {
	pic := app.splashFile(name)
	b, err := paint(pic, app.webURL()+"/clients/"+mac, false)
	if err != nil {
		slog.Warn("no QR code in the splash picture", "err", err)
		return pic
	}
	return b
}

// loadingFor returns the picture of the menu of mac with Pixie, who conjures up the QR code while an image loads.
func (app *webApp) loadingFor(mac string) ([]byte, error) {
	name, url := "", ""
	if mac = parseMAC(mac); mac != "" {
		url = app.webURL() + "/clients/" + mac
		app.clients.mu.Lock()
		if c := app.clients.byMAC[mac]; c != nil {
			name = c.splash
		}
		app.clients.mu.Unlock()
	}
	if name == "" {
		name = app.randomSplash()
	}
	return paint(app.splashFile(name), url, hasPixie(name))
}

// hasPixie: in Weeb she sits on the roof already, in Cats she would sit on the cats.
func hasPixie(name string) bool { return name != "Weeb" && name != "Cats" }

// textMode: a machine with so many columns is in text mode, as without a monitor. The smallest picture leaves 84.
func textMode(cols int) bool { return cols == 80 || cols == 100 }

// splashOn returns the name of the picture behind the text of mac, "" = none. The machine tells only how much text
// fits: with the picture that is what pictureMargins leave, a character is 9 pixels wide. In text mode it has none
// itself and fetches none, the page shows one all the same.
func (app *webApp) splashOn(mac string, cols int) string {
	name, random := "", app.randomSplash()
	app.clients.mu.Lock()
	if c := app.clients.byMAC[mac]; c != nil {
		if c.splash == "" && textMode(cols) {
			c.splash = random
		}
		name = c.splash
	}
	app.clients.mu.Unlock()
	if name == "" || textMode(cols) {
		return name
	}
	pic, err := png.DecodeConfig(bytes.NewReader(app.splashFile(name)))
	if err != nil || cols != (max(pic.Width, 1024)-32-232)/9 {
		return ""
	}
	return name
}

// loadingLine has iPXE show Pixie while it loads the image id, "" when that has no files to load or
// asks first. She is fetched before the screen changes, so without her everything stays as it is.
// ${scan} is set where the menu has a picture; ${pixie} has the menu get its own back.
func (app *webApp) loadingLine(id string, t target) string {
	base, _, _ := strings.Cut(id, "/")
	if e := app.upd.entry(base); e == nil || len(t.files) == 0 && (!e.Windows || id == base && e.unattends()) {
		return ""
	}
	return "isset ${scan} && imgfetch --timeout 2000 --name pixie ${server}/loading.png?mac=${netX/mac} && set pixie 1 && console --picture pixie " + pictureMargins + " ||\n"
}

// paint puts url as a QR code at the top right of pic, on a light card, and Pixie above the logo, with
// a trail of stars from her wand up to the code. The menu leaves that side free (--right in menu.go), so no line of it covers them. A small picture gets
// a black border up to the 1024x768 of the menu.
func paint(pic []byte, url string, pixie bool) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(pic))
	if err != nil {
		return nil, err
	}
	size := img.Bounds().Size()
	to := image.NewRGBA(image.Rect(0, 0, max(size.X, 1024), max(size.Y, 768)))
	draw.Draw(to, to.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(to, image.Rectangle{Max: size}.Add(to.Bounds().Size().Sub(size).Div(2)), img, img.Bounds().Min, draw.Over)
	if url != "" {
		if err := paintCode(to, url); err != nil {
			return nil, err
		}
	}
	if pixie {
		img, err := png.Decode(bytes.NewReader(builtinPic("pixie")))
		if err != nil {
			return nil, err
		}
		// her left wing is where the text is, behind its last 4 columns
		at := to.Bounds().Max.Sub(image.Pt(282, 92+img.Bounds().Dy()))
		if url != "" { // the stars start beside the lower corners of the card
			stars, err := png.Decode(bytes.NewReader(builtinPic("stars")))
			if err != nil {
				return nil, err
			}
			for y := 216; y < at.Y; y += stars.Bounds().Dy() {
				draw.Draw(to, stars.Bounds().Add(image.Pt(at.X+50, y)), stars, image.Point{}, draw.Over)
			}
		}
		draw.Draw(to, img.Bounds().Add(at), img, image.Point{}, draw.Over)
	}
	return encodePNG(to)
}

func paintCode(to draw.Image, url string) error {
	card, err := png.Decode(bytes.NewReader(builtinPic("card")))
	if err != nil {
		return err
	}
	at := card.Bounds().Add(image.Pt(to.Bounds().Dx()-32-card.Bounds().Dx(), 32))
	draw.Draw(to, at, card, image.Point{}, draw.Over)
	return qrcode.Draw(to, at, url)
}
