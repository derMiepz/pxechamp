package server

import (
	"bufio"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/wubbl0rz/pxechamp/internal/dhcp"
)

const serveUsage = `Usage: pxechamp serve [options]

Serve ProxyDHCP, TFTP, the boot files and the web UI until stopped.
Needs root or CAP_NET_BIND_SERVICE for the ports below 1024.

Options:
  --data DIR          keep data in DIR (default /var/lib/pxechamp)
  --listen ADDR       serve HTTP on ADDR (default :7930)
  --interface NAME    answer machines on NAME
                      (default: the interface of the default route)
  --daemon            the same as pxechamp start
  -h, --help          show this help

Downloads the images that you have added, and updates them daily (04:00,
set in the web UI).

Examples:
  sudo pxechamp serve
  sudo pxechamp serve --interface eth1 --listen 192.168.1.10:8080
`

const startUsage = `Usage: pxechamp start [options]

Run the server in the background until pxechamp stop. The log is in
DATA/pxechamp.log.

Options:
  --data DIR          keep data in DIR (default /var/lib/pxechamp)
  --listen ADDR       serve HTTP on ADDR (default :7930)
  --interface NAME    answer machines on NAME
                      (default: the interface of the default route)
  -h, --help          show this help

Examples:
  sudo pxechamp start
  sudo pxechamp start --interface eth1 --listen 192.168.1.10:8080
`

func serve(args []string) error { return serveAs("serve", serveUsage, args) }

func start(args []string) error {
	return serveAs("start", startUsage, append([]string{"--daemon"}, args...))
}

func serveAs(cmd, usage string, args []string) error {
	var data, listen, ifname, dir *string
	var daemon *bool
	rest, err := parseFlags(os.Stdout, cmd, usage, args, func(fs *flag.FlagSet) {
		data = fs.String("data", "", "")
		listen = fs.String("listen", defaultListen, "")
		ifname = fs.String("interface", "", "")
		dir = fs.String("entries", "", "") // for us, not in --help: other images instead of the built-in ones
		daemon = fs.Bool("daemon", false, "")
	})
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{cmd, cmd + " takes no arguments, not " + rest[0]}
	}
	if !*daemon { // the one in the background does
		logBuild()
	}
	entries, err := loadEntries(*dir)
	if err != nil {
		return err
	}
	if _, _, err := net.SplitHostPort(*listen); err != nil {
		return fmt.Errorf("--listen %s: %w", *listen, err)
	}
	hint := dataHint(*data)
	*data = cmp.Or(*data, defaultData)
	if *daemon {
		for _, d := range []*string{data, dir} { // the daemon runs in /
			if *d != "" {
				if *d, err = filepath.Abs(*d); err != nil {
					return err
				}
			}
		}
		return daemonize(*data, []string{"serve", "--data", *data, "--listen", *listen, "--interface", *ifname, "--entries", *dir}, hint)
	}
	if err := lockData(*data); err != nil {
		return err
	}
	pxe := *ifname != "" || !devBuild // dev builds: PXE only on an interface given on purpose
	app, err := newWebApp(about{*listen, *data, pxe}, entries, devPassword)
	if err != nil {
		return err
	}
	app.flagIface = *ifname
	if err := app.applyInterface(); err != nil {
		return err
	}
	n := app.net.Load()
	slog.Info("starting", "interface", n.Interface, "ip", n.IP, "http", *listen, "data", *data, "pxe", pxe)
	app.printData(os.Stderr, hint)
	app.printSetup(os.Stderr)
	app.startDev()
	go app.secureKey() // made now, so that the first boot does not wait for it
	app.takeBackLost()
	go app.upd.run()
	go app.isos.run()
	go app.plugins.run()
	go app.upd.schedule(func() string { return settingOr(app.db, "update_time", "04:00") }, func() {
		app.upd.enqueueEnabled(false)
		go app.lookForRelease()
	})
	go app.firstLook()
	app.upd.enqueueEnabled(true)
	go func() {
		for range time.Tick(30 * time.Second) {
			app.followAddress()
		}
	}()
	if pxe { // else nothing goes into the network
		go app.searchAlways()
	}
	go app.saveClients()
	go func() {
		for range time.Tick(time.Minute) {
			if err := limitLog(*data, 10<<20); err != nil {
				slog.Error("log", "err", err)
			}
		}
	}()
	go app.followShare()
	return serveHTTP(*listen, app)
}

// dataHint says where the data goes, "" when that is normal: with --data, in a service and in a container.
func dataHint(data string) string {
	if data != "" || managed() {
		return ""
	}
	return "Images and settings are in " + defaultData + ". Another folder? Start with --data DIR.\n"
}

// printData writes the hint of dataHint above the link for the first setup.
func (app *webApp) printData(w io.Writer, hint string) {
	if app.auth.setupCode != "" && hint != "" {
		fmt.Fprint(w, "\n"+hint)
	}
}

// printSetup writes the link for the first setup: no slog, that would put it in quotes. The code is behind #, so
// that no server or proxy gets it. A line of its own, as journalctl cuts long ones off.
func (app *webApp) printSetup(w io.Writer) {
	if code := app.auth.setupCode; code != "" {
		fmt.Fprintf(w, "\nOpen this link to set the admin password:\n%s/#setup=%s\n\n", app.net.Load().base, code)
	}
}

// saveClients writes the clients twice a minute, and when the process is told to stop.
func (app *webApp) saveClients() {
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	for tick := time.Tick(30 * time.Second); ; {
		select {
		case <-tick:
			app.clients.save()
			app.clients.saveLogs(false)
		case <-stop:
			app.clients.save()
			app.clients.saveLogs(true)
			os.Exit(0)
		}
	}
}

// startPXE starts ProxyDHCP and TFTP on an interface and returns how to stop them.
func startPXE(name string, ip net.IP, base string, uefi func() string, own func() []byte, cs *clients) (func(), error) {
	d67, err := dhcp.New(name, 67, ip, base, uefi, cs.sawDHCP)
	if err != nil {
		return nil, err
	}
	d4011, err := dhcp.New(name, 4011, ip, base, uefi, cs.sawDHCP)
	if err != nil {
		d67.Close()
		return nil, err
	}
	conn, err := net.ListenPacket("udp4", net.JoinHostPort(ip.String(), "69"))
	if err != nil {
		d67.Close()
		d4011.Close()
		return nil, err
	}
	t := tftpServer(own, cs)
	for _, serve := range []func() error{d67.Serve, d4011.Serve, func() error { return t.Serve(conn) }} {
		go func() {
			if err := serve(); err != nil {
				slog.Error("pxe", "interface", name, "err", err)
			}
		}()
	}
	return func() { d67.Close(); d4011.Close(); t.Shutdown() }, nil
}

// defaultInterface reads the interface of the IPv4 default route.
func defaultInterface() (string, error) {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if f := strings.Fields(s.Text()); len(f) > 2 && f[1] == "00000000" {
			return f[0], nil
		}
	}
	return "", errors.New("no default route, so no interface to serve on\n  pxechamp serve --interface NAME")
}

func interfaceIP(name string) (net.IP, error) {
	n, err := interfaceNet(name)
	if err != nil {
		return nil, err
	}
	return n.IP, nil
}

func interfaceNet(name string) (*net.IPNet, error) {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("interface %s: %w", name, err)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return &net.IPNet{IP: n.IP.To4(), Mask: n.Mask}, nil
		}
	}
	return nil, fmt.Errorf("interface %s has no IPv4 address", name)
}
