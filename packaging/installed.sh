# The package in a container with systemd, looked at by release.sh rehearse at each state of it: $1.
# The network has no way out: a server that starts here never answers in the LAN.
set -eu
trap 'echo "line $LINENO: $BASH_COMMAND"; journalctl -u pxechamp --no-pager -n 30' ERR
pid() { systemctl show -P MainPID pxechamp; }
listens() { ss -lntuH "sport = :$1" | grep -q .; }
case $1 in
before)
	ip route add default dev eth0 # nothing is there; serve takes the interface of this route
	# a port is taken: installed all the same, the service does not run
	systemd-run -q --unit=other systemd-socket-activate -l 7930 /bin/cat
	;;
installed)
	[ "$(systemctl is-active pxechamp)" != active ]
	systemctl stop other
	systemctl restart pxechamp

	systemctl is-enabled pxechamp
	[ "$(stat -c %U "/proc/$(pid)")" = pxechamp ]
	for p in 67 69 7930 4011; do listens $p; done
	[ "$(curl -s -o /dev/null -w '%{http_code}' -H 'Accept: text/html' http://127.0.0.1:7930/)" = 200 ]
	man -w pxechamp pxechamp-serve pxechamp-network
	[ -s /usr/share/bash-completion/completions/pxechamp ]

	# an ISO that root copied can be deleted in the web UI
	echo x >/var/lib/pxechamp/custom/isos/some.iso
	systemd-run -q --wait -p User=pxechamp rm /var/lib/pxechamp/custom/isos/some.iso

	# root changes data: it stays the service's
	echo secret-password | pxechamp passwd --stdin
	[ -z "$(find /var/lib/pxechamp ! -user pxechamp)" ]

	echo 'OPTIONS="--listen :8080"' >/etc/default/pxechamp
	pid >/tmp/pid
	;;
upgraded) # restarted, with the options
	[ "$(pid)" != "$(cat /tmp/pid)" ]
	systemctl is-active pxechamp
	! listens 7930
	listens 8080
	;;
removed) # stopped, the data stays
	! listens 67
	[ -f /var/lib/pxechamp/pxechamp.db ]
	;;
again) systemctl is-active pxechamp ;;
purged)
	[ ! -e /var/lib/pxechamp ]
	[ ! -e /etc/default/pxechamp ]
	;;
esac
