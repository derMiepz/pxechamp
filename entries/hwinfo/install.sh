#!/bin/sh
# Shows what is in the machine and sends it to PXEChamp, again when something changes (a driver that needs a moment,
# a disk that is plugged in). Runs in the small Linux of installer/ (busybox sh), and writes to no disk.
arg() { sed -n "s/.*\b$1=\([^ ]*\).*/\1/p" /proc/cmdline; }
url=$(arg install.url)
server=${url%/files/*}
. "$(ls /run/net-*.conf | head -n 1)" # DEVICE
mac=$(cat "/sys/class/net/$DEVICE/address")
stty -echo -icanon
dmesg -n 1 # nothing of the kernel in the page
[ "$TERM" != linux ] || printf '\033]P3e8b020\033]PBe8b020' # the gold of PXEChamp
printf '\033[?25l\033[2J\033[H Reading the hardware'
[ ! -d /sys/firmware/efi ] || mount -t efivarfs efivarfs /sys/firmware/efi/efivars 2>/dev/null
until wget -q -T 5 -O /run/hardware "$url/hardware"; do sleep 3; done

read_rows() { timeout 60 sh -c 'sys=/sys; . /run/hardware; hardware'; }
send() { wget -q -T 5 -O - --post-data "mac $mac
$rows" "$server/client/hardware" >/dev/null 2>&1; }
page() {
	size=$(stty size 2>/dev/null)
	lines=${size% *} cols=${size#* }
	[ "${lines:-0}" -gt 0 ] || lines=25 cols=80
	printf '\033[1;33m PXEChamp\033[0m\n\n'
	{
		echo "model $(cat /sys/class/dmi/id/sys_vendor /sys/class/dmi/id/product_name 2>/dev/null | sed 's/To be filled by O\.E\.M\.//' | tr '\n' ' ')"
		echo "$rows"
	} | awk -v room=$((lines - 7)) -v wide=$((cols - 1)) '
		BEGIN {
			n = split("model:Machine,cpu:CPU,ram:RAM,slot:RAM slots,disk:Disks,graphics:Graphics,network:Network,board:Mainboard,bios:BIOS,secureboot:Secure Boot,tpm:TPM", all, ",")
			for (i = 1; i <= n; i++) { split(all[i], l, ":"); label[l[1]] = l[2] }
			n = 0
		}
		NF > 1 {
			value = substr($0, length($1) + 2)
			out[++n] = sprintf(" %-13s%s", $1 == last ? "" : label[$1], value)
			last = $1
		}
		END {
			for (i = 1; i <= n; i++) {
				if (i == room && n > room) { print "              and " n - i + 1 " more"; break }
				print substr(out[i], 1, wide)
			}
		}'
	if [ "$sent" ]; then
		printf '\n It is on the page of this machine now:\n %s\n' "$server/clients/$mac"
	else
		printf '\n PXEChamp does not answer, trying again.\n\n'
	fi
	printf ' \033[1mR\033[0m restarts the machine, \033[1mO\033[0m turns it off.'
}

rows='' sent='' seen=
while :; do
	new=$(read_rows)
	[ -z "$new" ] || [ "$new" = "$rows" ] || rows=$new sent=
	[ "$sent" ] || ! send || sent=1
	text=$(page)
	[ "$text" = "$seen" ] || printf '\033[2J\033[H%s' "$text"
	seen=$text key=
	read -r -s -n 1 -t 5 key
	case $key in
	r | R) reboot -f ;;
	o | O) poweroff -f ;;
	esac
done
