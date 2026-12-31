#!/bin/sh
# Quick install: writes the cloud image of a distribution to a disk and leaves the answers there for
# cloud-init. A whole disk (.img.xz) goes there as it is, and only the disk is asked for. Runs in the small Linux of installer/ (busybox sh, gum). The installed system never
# needs PXEChamp again: the seed of cloud-init is on its own disk.
set -u -o pipefail
arg() { sed -n "s/.*\b$1=\([^ ]*\).*/\1/p" /proc/cmdline; }
url=$(arg install.url)
. "$(ls /run/net-*.conf | head -n 1)" # DEVICE IPV4ADDR IPV4NETMASK IPV4GATEWAY IPV4DNS0
esc=$(printf '\033')

# the gold of PXEChamp. The console has 16 colours, but one can say what they are
gold=3 ink="$esc[33m"
case $TERM in
linux) printf '\033]P3e8b020\033]PBe8b020' ;;
*256color) gold='#e8b020' ink="$esc[38;5;178m" ;;
esac
for i in CHOOSE_CURSOR CHOOSE_SELECTED CHOOSE_HEADER INPUT_CURSOR INPUT_PROMPT INPUT_HEADER FILTER_INDICATOR FILTER_MATCH FILTER_PROMPT FILTER_HEADER WRITE_CURSOR WRITE_HEADER; do
	export "GUM_${i}_FOREGROUND=$gold"
done
for i in CHOOSE INPUT FILTER WRITE; do export "GUM_${i}_PADDING=1 2"; done
stty -echo -icanon

clear() { printf '\033[0m\033[2J\033[H'; }
again() { exec sh "$0"; }
box() { gum style --border normal --border-foreground "$gold" --padding "0 1" "$@"; }
bold() { CLICOLOR_FORCE=1 gum style --bold "$@"; } # for $(): without a terminal gum leaves the style out
# drain: what was typed before somebody could see what it is for does not count
drain() {
	stty min 0 time 0
	cat >/dev/null
	stty min 1
}
enter() {
	sleep 1
	drain
	read -r -s _
}
fail() {
	tell failed 0 "$1"
	umount /mnt 2>/dev/null
	clear
	box --width 76 "Installation failed" "" "$1"
	printf '\nPress Enter to start again.'
	enter
	again
}
fits() { echo "$1" | grep -qxE "$2"; }
# choose HEADER ANSWER...: one of them, as TEXT|VALUE. The cursor is on the first one
choose() {
	header=$1
	shift
	clear >&2
	gum choose --height 18 --label-delimiter '|' --header "$header" "$@"
}
# ask HEADER DEFAULT PATTERN: asks until the answer matches the pattern (grep -E)
ask() {
	a=$2 wrong=
	while :; do
		clear >&2
		a=$(gum input --char-limit 0 --width 70 --placeholder "" --header "$1$wrong" --value "$a") || return 1
		fits "$a" "$3" && echo "$a" && return
		wrong=" This does not look right:"
	done
}
# first VALUE, lines TEXT|VALUE on stdin: the same lines, that one on top
first() { awk -F '|' -v v="$1" '$2 == v {print; next} {rest = rest $0 "\n"} END {printf "%s", rest}'; }

ok_name='[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?'
ok_user='[a-z_][a-z0-9_-]{0,30}'
taken='root|bin|daemon|adm|sys|sudo|wheel|users'
ok_key="(ssh|ecdsa|sk)-[a-z0-9@.-]+ [A-Za-z0-9+/=]+( [^'\"]*)?"
ok_hash='\$6\$(rounds=[0-9]{4,6}\$)?[./A-Za-z0-9]{1,16}\$[./A-Za-z0-9]{86}'
ok_script='[A-Za-z0-9+/=]+ .*'
ok_ip='([0-9]{1,3}\.){3}[0-9]{1,3}'
ok_address="$ok_ip/([1-9]|[12][0-9]|3[0-2])"

prefix=0
for o in $(echo "$IPV4NETMASK" | tr . ' '); do
	while [ "$o" -gt 0 ]; do prefix=$((prefix + o % 2)) o=$((o / 2)); done
done
now=$IPV4ADDR/$prefix gateway=${IPV4GATEWAY#0.0.0.0} dns=${IPV4DNS0#0.0.0.0} address=
mac=$(cat "/sys/class/net/$DEVICE/address") # the card that the machine booted from

# disks: a line each, name|bytes|model|serial number|what Windows tells in its place for many NVMe disks
bytes() { echo $(($(cat "/sys/block/$1/size") * 512)); }
gb() { awk "BEGIN {printf \"%.0f GB\", $1 / 1e9}"; }
clean() { tr '\n|' '  ' | tr -cd '\040-\176' | tr -s ' ' | sed 's/^ //; s/ $//'; }
disks() {
	for d in /sys/block/*; do
		d=${d##*/}
		case $d in loop* | ram* | zram* | sr* | fd* | md* | dm-*) continue ;; esac
		[ "$(bytes "$d")" -gt 0 ] && [ "$(cat "/sys/block/$d/ro")" = 0 ] || continue
		serial=$({
			lsblk -dno SERIAL "/dev/$d"
			cat "/sys/block/$d/serial" 2>/dev/null # VirtIO
			tail -c +5 "/sys/block/$d/device/vpd_pg80" 2>/dev/null # of SATA and SAS, lsblk has that of NVMe
		} | tr -cd '\n\040-\176' | awk 'NF {print; exit}' | clean) # with udev lsblk has it, too
		ids=$(cat "/sys/block/$d/nguid" "/sys/block/$d/eui" 2>/dev/null | tr -cd '0-9a-fA-F\n' | grep '[1-9a-fA-F]' | clean)
		echo "$d|$(bytes "$d")|$(lsblk -dno MODEL,TRAN "/dev/$d" | clean)|$serial|$ids"
	done
}
# has DISK: what is on it, a line for each partition or file system. Nothing at all only when it is
# empty for sure
has() {
	on=$(lsblk -nrpo NAME,SIZE "/dev/$1" | while read -r p size; do
		type=$(blkid -p -o value -s TYPE "$p") label=$(blkid -p -o value -s LABEL "$p") # lsblk asks udev, which is not here
		[ "$p$type" = "/dev/$1" ] || echo "${p#/dev/} $size $type $label" | clean
		echo
	done | grep . | head -n 20)
	[ "$on" ] || on=$(unknown "$1")
	[ -z "$on" ] || echo "$on"
}
# unknown DISK: why it is not empty for sure. It is when wipefs and blkid know no signature on it and
# there are only zeros at both ends and in between: an encrypted disk may have no header at all
unknown() {
	[ -z "$(wipefs "/dev/$1" 2>&1)" ] && { blkid -p "/dev/$1" >/dev/null 2>&1; [ $? = 2 ]; } || {
		echo "A partition table or signature"
		return
	}
	last=$(($(bytes "$1") / 1048576 - 1))
	for at in 0 $((last / 4)) $((last / 2)) $((last * 3 / 4)) "$last"; do
		some=$(dd if="/dev/$1" bs=1M count=1 skip="$at" 2>/dev/null | tr -d '\000' | head -c 1 | od -An -tx1)
		ok=$?
		[ -z "$some" ] || { echo "Data that Linux does not know"; return; }
		[ $ok = 0 ] || { echo "It cannot be read"; return; }
	done
}
# offer DISKS: with what is on them, for PXEChamp
offer() {
	echo "$1" | cut -d '|' -f 1 | while read -r d; do
		echo "$1" | grep "^$d|"
		has "$d" | sed 's/^/\t/'
	done | hex
}

# PXEChamp knows of this installer by a random token: it gets what is saved in the web UI, and while
# nobody has changed anything here, the web UI can answer everything instead (the QR code).
token=$(tr -dc A-Za-z0-9 </dev/random | head -c 22)
server() { wget -q -T 5 -O - --post-data "token=$token&$1" "${url%/files/*}/client/install" 2>/dev/null; }
hex() { od -An -v -tx1 | tr -d ' \n'; }
tell() { server "state=$1&percent=$2&text=$(printf %s "$3" | hex)" >/dev/null; } # STATE PERCENT TEXT
# get TEXT NAME: the values of NAME=. From the network, and this runs as root: only what fits a pattern is used
get() { echo "$1" | tr -cd '\n\040-\176' | sed -n "s/^$2=//p"; }
get_scripts() { get "$1" script | grep -xE "$ok_script"; } # lines BASE64 NAME
get_keys() { get "$1" key | while read -r k; do ! fits "$k" "$ok_key" || echo "$k"; done; }
machine() { for i in sys_vendor product_name product_version product_family product_serial board_vendor board_name; do
	printf %s. "$(printf %s "$(cat /sys/class/dmi/id/$i 2>/dev/null)" | hex)"
done; }

efi=/sys/firmware/efi/efivars
efivars() { [ -d /sys/firmware/efi ] && { grep -q " $efi " /proc/mounts || mount -t efivarfs efivarfs "$efi" 2>/dev/null; }; }
# What is in the machine, once for PXEChamp, beside everything else. The drivers of the disks need a moment
[ -e /run/hardware ] || {
	touch /run/hardware
	efivars
	{
		sleep 5
		wget -q -T 5 -O /run/hardware "$url/hardware"
		wget -q -T 5 -O - --post-data "mac $mac
$(timeout 60 sh -c 'sys=/sys; . /run/hardware; hardware')" "${url%/files/*}/client/hardware"
	} >/dev/null 2>&1 &
}

dmesg -n 1 # nothing of the kernel in the pages
clear
table=$(disks)
until saved=$(server "new=1&mac=$mac&machine=$(machine)&image=$(arg install.image)&address=$now&gateway=$gateway&dns=$dns&keymaps=$(ls /keymaps)&zones=$(cat /zones)&disks=$(offer "$table")") && [ "$saved" ]; do
	echo "No answer from ${url%/files/*}, trying again"
	sleep 3
done
systems=$(get "$saved" system) # lines ID|NAME, those that are picked in the web UI and downloaded
[ "$systems" ] || fail "There is no system to install. Add one in the web UI, on the page Install."
timezone=$(get "$saved" timezone)
[ "$timezone" ] || timezone=$(wget -q -T 15 -O - "${url%/files/*}/client/timezone") # PXEChamp asks on the internet where it is
grep -qxF "$timezone" /zones || timezone=Etc/UTC
keymap=$(get "$saved" keymap)
[ -e "/keymaps/$keymap" ] && [ "$keymap" ] || keymap=us
loadkmap <"/keymaps/$keymap" 2>/dev/null
saved_user=$(get "$saved" user)
fits "$saved_user" "$ok_user" && ! fits "$saved_user" "$taken" || saved_user=
# scripts: the post-install scripts that are always on. Now only their names, the texts come like the
# hash of the password, at the start of the installation, and stay in /run for another try
names=$(get "$saved" script)
[ ! -e /run/scripts ] || names=$(cut -d ' ' -f 2- /run/scripts)
keys=$(get_keys "$saved")

# password: the one of the web UI, of which only the hash comes, and only at the start of the
# installation. Else three words and two digits, which nobody has seen yet
password='' secret=random hash=
if [ -e /run/hash ] || [ "$(get "$saved" password)" = saved ]; then
	secret=saved
else
	words=$(wget -q -O - "$url/words")
	[ "$(echo "$words" | wc -l)" = 256 ] || fail "The list of words for the password did not load."
	for i in 1 2 3; do password=$password$(echo "$words" | sed -n "$(($(od -An -N1 -tu1 /dev/random) + 1))p")-; done
	password=$password$(($(od -An -N2 -tu2 /dev/random) % 90 + 10))
fi

# use SYSTEM: with the name and the user that go with it, unless they were typed
suffix=$(cut -c 1-4 /proc/sys/kernel/random/uuid)
typed_name='' typed_user=
use() {
	image=$1 name=$(echo "$systems" | sed -n "s/^$1|//p")
	[ "$name" ] || fail "There is no system $1."
	whole=$(get "$saved" whole | grep -xF "$1")
	[ "$whole" ] && file=$1.img.xz || file=$1.qcow2
	[ "$typed_name" ] || hostname=${image%%-*}-$suffix
	[ "$typed_user" ] || user=${saved_user:-${image%%-*}}
}
image=$(get "$saved" image) # the one that was installed last
fits "$image" '[a-z0-9.-]+' && echo "$systems" | grep -q "^$image|" || image=$(echo "$systems" | head -n 1 | cut -d '|' -f 1)
use "$image"

# look: takes in the disks. A single one is filled in, several have to be picked
disk='' held='' picked=
look() {
	[ -z "$disk" ] || echo "$table" | grep -qxF "$line" || disk='' picked=
	[ "$picked" ] || { [ "$table" ] && [ "$(echo "$table" | wc -l)" = 1 ] && disk=${table%%|*} || disk=; }
	held=
	[ -z "$disk" ] || { line=$(echo "$table" | grep "^$disk|") held=$(has "$disk"); }
	home
}
# home: where the cursor stands. Nothing is erased by pressing Enter only
home() {
	at=install
	[ -z "$held" ] || at=stop
	[ "$disk" ] || at=disk
}
about() { echo "$1" | awk -F '|' '{printf "%s  %.0f GB  %s", $1, $2 / 1e9, $3}'; } # LINE OF disks

# the overview: the lines on the left, the QR code on the right
code=$(echo "$saved" | sed '1,/^$/d')
cols=$(stty size 2>/dev/null | cut -d ' ' -f 2)
left=76
high=$(echo "$code" | wc -l) # two dots of the code are one line, its width is 2 * high - 1
[ -z "$code" ] || left=$((${cols:-80} - 2 * high - 1))
[ "$left" -le 76 ] || left=76
put() { printf '\033[%d;1H%s%-*.*s\033[0m' "$1" "$2" "$left" "$left" "$3"; } # LINE COLOUR TEXT
row() { # ID LABEL VALUE
	n=$((n + 1)) c='' v="$esc[1m" m=' '
	[ "$at" != "$1" ] || c="$esc[1m$ink" v='' m='>'
	put "$n" "$c" "$m $2"
	[ -z "$3" ] || printf '\033[%d;14H%s%.*s\033[0m' "$n" "$c$v" $((left - 13)) "$3"
}
show_password() { case $secret in random) echo "$password" ;; saved) echo "saved in the web UI" ;; *) echo "as typed" ;; esac; }
# paint_plan: what goes on by itself, for somebody who stands here
paint_plan() {
	n=5
	IFS='|' read -r p_disk p_image p_name p_user p_zone p_keymap <<-END
		$plan
	END
	row - System "$(echo "$systems" | awk -F '|' -v i="$p_image" '$1 == i {print $2}')"
	row - Disk "$(about "$(echo "$table" | grep "^$p_disk|" | head -n 1)")"
	row - Name "$p_name"
	row - User "$p_user"
	row - "Time zone" "$p_zone"
	row - Keyboard "$(sed -n "s/^$p_keymap //p" /layouts)"
	for i in $(seq $((n + 1)) 23); do put "$i" '' ''; done
	p_held=$(has "$p_disk")
	[ -z "$p_held" ] || put $((n + 2)) '' "  $p_disk holds:"
	n=$((n + 2))
	echo "$p_held" | head -n 3 | while read -r i; do n=$((n + 1)) && put "$n" '' "    $i"; done
	i=${cols:-80} # the whole line: nothing is beside it, and the name of a disk can be long
	printf '\033[22;1H%s%-*.*s\033[0m' "$esc[1m$ink" "$i" "$i" "  Erases ${erases:-$p_disk}"
	shown=
	count
}
# count: the seconds that are left, big. From the clock, as the loop is not exact
clock() { read -r now _ </proc/uptime && now=${now%.*}${now#*.}; }
count() {
	clock
	i=$(((end - now + 99) / 100))
	[ "$i" -ge 0 ] || i=0
	[ "$i" != "$shown" ] || return
	shown=$i
	awk -v s="$(printf %3d "$i")" -v ink="$ink" 'BEGIN {
		split("75557 26227 71747 71717 55711 74717 74757 71111 75757 75717", font, " ")
		for (y = 1; y <= 5; y++) {
			line = ""
			for (i = 1; i <= 3; i++) {
				c = substr(s, i, 1)
				b = c == " " ? 0 : substr(font[c + 1], y, 1)
				for (x = 4; x >= 1; x /= 2) line = line (int(b / x) % 2 ? "\033[7m  \033[27m" : "  ")
				line = line "  "
			}
			if (substr(s, 1, 1) == " ") line = substr(line, 9)
			printf "\033[%d;3H\033[1m%s%s\033[0m", 16 + y, ink, line
		}
	}'
	put 23 "$esc[1m" "  in $i s. Press any key to cancel."
}
# take_left: what the server says is right. A second more or less is the way there
take_left() {
	erases=$(get "$1" erases | head -n 1)
	i=$(get "$1" left | head -n 1)
	fits "$i" '0|[1-9][0-9]{0,2}' || return
	clock
	i=$((now + i * 100 - end))
	[ "$i" -ge -100 ] && [ "$i" -le 100 ] || end=$((end + i))
}
paint() {
	[ "$state" != auto ] || [ -z "$plan" ] || { paint_plan; return; }
	n=5
	[ "$whole" ] || row system System "$name" # it is an image of its own
	if [ "$disk" ]; then row disk Disk "$(about "$line")"
	elif [ "$table" ]; then row disk Disk "Pick one of $(echo "$table" | wc -l)"
	else row disk Disk "None that Linux sees"; fi
	[ "$whole" ] || {
		row name Name "$hostname"
		row user User "$user"
		row password Password "$(show_password)"
		i=$(echo "$keys" | grep -c .)
		row keys "SSH keys" "$([ "$i" = 0 ] && echo none || echo "$i")"
		row network Network "${address:-DHCP}"
		row zone "Time zone" "$timezone"
		row keyboard Keyboard "$(sed -n "s/^$keymap //p" /layouts)"
		[ -z "$names" ] || row scripts Scripts "$(echo "$names" | wc -l): $(echo "$names" | tr '\n' ',' | sed 's/,$//; s/,/, /g')" # no line to pick
	}
	n=$((n + 1))
	for i in $(seq $n 22); do put "$i" '' ''; done
	if [ "$held" ]; then
		put $((n + 1)) '' "  $disk holds:"
		end=$((n + 4))
		i=$(echo "$held" | wc -l)
		{ [ "$i" -le 3 ] && echo "$held" || { echo "$held" | head -n 2 && echo "and $((i - 2)) more"; }; } |
			while read -r i; do n=$((n + 1)) && put $((n + 1)) '' "    $i"; done
		n=$end
		row stop Stop ""
		row install "Overwrite $disk ($(gb "$(bytes "$disk")"))" ""
	else
		row install Install ""
		row stop Stop ""
	fi
	put 23 '' "  ${note:-Up and Down, Enter to change a line}"
}
# side: what the web UI does, below the QR code
side() {
	[ "$code" ] || return
	case $state in
	open) set -- "The web UI has the questions now," "answer them there." "" ;;
	conflict) set -- "Two installers say that they are" "this machine, so the web UI" "answers neither of them." ;;
	auto) set -- "Nobody has to answer: somebody" "did that in the web UI." "" ;;
	keyboard) set -- "Somebody goes on here, so the" "web UI starts nothing any more." "" ;;
	*) set -- "Or scan the code to go on with" "your phone: all of this, and" "how far it is." ;;
	esac
	i=$((high + 1))
	for s in "$@"; do
		printf '\033[%d;%dH%-36s' $i $((left + 3)) "$s"
		i=$((i + 1))
	done
}
draw() {
	clear
	printf '\033[?25l'
	if [ "$whole" ]; then box --width $((left - 1)) "$(bold "$name")" "IP $IPV4ADDR"
	else box --width $((left - 1)) "$(bold "PXEChamp Quick install")" "$name, IP $IPV4ADDR"; fi
	i=1
	[ -z "$code" ] || echo "$code" | while read -r s; do
		printf '\033[%d;%dH\033[97;40m%s\033[0m' $i $((left + 2)) "$s"
		i=$((i + 1))
	done
	side
	paint
	fetched || fetch
}
order() {
	[ "$whole" ] && echo disk || echo "system disk name user password keys network zone keyboard"
	[ "$held" ] && echo "stop install" || echo "install stop"
}
move() { # 1 or -1
	at=$(order | tr ' ' '\n' | awk -v at="$at" -v by="$1" '{l[NR] = $0} $0 == at {i = NR} END {print l[(i - 1 + by + NR) % NR + 1]}')
}
# claim: somebody changes something here, so from now on the web UI starts nothing. No when it was first
claim() {
	[ -z "$mine" ] || return 0
	web=$(server "keyboard=1")
	case $web in state=start*) return 1 ;; esac
	web='' mine=1 state=keyboard
}

change_password() {
	while :; do
		clear
		p=$(gum input --password --char-limit 200 --width 70 --placeholder "" --header "Password of $user, empty to keep the one there is") && [ "$p" ] || return
		clear
		[ "$p" = "$(gum input --password --char-limit 200 --width 70 --placeholder "" --header "The same password again")" ] || {
			note="The two were not the same"
			return
		}
		password=$p secret=typed
		return
	done
}
change_keys() {
	clear
	k=$(gum write --prompt "| " --width 76 --height 12 --char-limit 0 --header "Public SSH keys of $user, one per line. With a key, SSH takes no password" --value "$keys") || return
	k=$(echo "$k" | grep .)
	[ "$(echo "$k" | grep -cxE "$ok_key")" = "$(echo "$k" | grep -c .)" ] || {
		note="A public key starts with ssh-ed25519"
		return
	}
	keys=$k
}
change_network() {
	i=$(choose "Address of the new machine (card $mac)" "From the router (DHCP)|dhcp" "A fixed address|static") || return
	[ "$i" = static ] || {
		address=
		return
	}
	a=$(ask "Fixed address with the length of the network. Take one that the router does not hand out." "${address:-$now}" "$ok_address") &&
		g=$(ask "Gateway (the router), or empty." "$gateway" "($ok_ip)?") &&
		s=$(ask "DNS server, or empty." "${dns:-$g}" "($ok_ip)?") && address=$a gateway=$g dns=$s
}
change_disk() {
	set -- "Back|"
	while IFS= read -r l; do
		h=$(has "${l%%|*}" | head -n 2 | tr '\n' ',' | sed 's/,$//; s/,/, /')
		set -- "$@" "$(about "$l")  (${h:-empty})|${l%%|*}"
	done <<-END
		$table
	END
	i=$(choose "Where to install $name" "$@") && [ "$i" ] || return
	disk=$i picked=1 line=$(echo "$table" | grep "^$i|")
	look
}
# change LINE: asks for it. What is not answered (Esc) stays as it was
change() {
	case $1 in
	system)
		oldifs=$IFS IFS='
'
		# shellcheck disable=SC2046
		i=$(choose "What to install" $(echo "$systems" | awk -F '|' '{print $2 "|" $1}' | first "$image")) && use "$i"
		IFS=$oldifs
		;;
	disk) [ -z "$table" ] && note="Set SATA to AHCI in the firmware setup" || change_disk ;;
	name) i=$(ask "Name of the new machine." "$hostname" "$ok_name") && hostname=$i typed_name=1 ;;
	user)
		i=$(ask "Name of the user, who may use sudo." "$user" "$ok_user") || return
		if fits "$i" "$taken"; then note="The system has a user or group $i"; else user=$i typed_user=1; fi
		;;
	password) change_password ;;
	keys) change_keys ;;
	network) change_network ;;
	zone)
		clear
		i=$(gum filter --height 18 --indicator ">" --no-fuzzy --header "Time zone, type to search" --placeholder "$timezone" </zones) && grep -qxF "$i" /zones && timezone=$i
		;;
	keyboard)
		oldifs=$IFS IFS='
'
		# shellcheck disable=SC2046
		i=$(choose "Keyboard, also of the new system" $(sed 's/^\([a-z]*\) \(.*\)/\2|\1/' /layouts | first "$keymap")) && keymap=$i && loadkmap <"/keymaps/$i" 2>/dev/null
		IFS=$oldifs
		;;
	esac
}

# drop: the image in RAM, also one that is still on its way
drop() {
	while [ -e /run/loading ]; do
		killall wget
		sleep 0.1
	done 2>/dev/null
	rm -f /image/file /run/loaded /run/image
}
# fetch: starts to load the whole image into RAM, so that nothing is erased when the server fails. No
# with a reason in $why. The HTTP driver of qemu-img would save the RAM, but now and then it hangs.
fetch() {
	drop
	echo "$image" >/run/image
	size=$(wget -T 5 -S --spider "$url/$file" 2>&1 | sed -n 's/.*Content-Length: *\([0-9]*\).*/\1/p' | tail -n 1)
	why="The server has no $file."
	[ "$size" ] || return
	why="Too little memory: $name needs $((size / 1024 / 1024 + 500)) MB of RAM."
	[ "$(awk '/^MemAvailable/ {print $2}' /proc/meminfo)" -ge $((size / 1024 + 150000)) ] || return
	mkdir -p /image
	grep -q ' /image ' /proc/mounts || mount -t tmpfs -o size=100% tmpfs /image
	echo "$size" >/run/size
	touch /run/loading
	{
		wget -q -T 60 -O /image/file "$url/$file" && touch /run/loaded
		rm /run/loading
	} 2>/dev/null &
}
fetched() { [ "$(cat /run/image 2>/dev/null)" = "$image" ]; } # or tried: while somebody reads the overview, once is enough

look
note='' mine='' web='' said=''
state=waiting
stops="Installs by itself in a moment. Press any key to cancel."
end=0 shown='' erases='' polled=
[ -z "$(get "$saved" auto)" ] || state=auto said=$stops note=$stops
plan=$(get "$saved" plan | head -n 1) # disk|system|name|user|time zone|keyboard
take_left "$saved"
i=$(echo "$plan" | cut -d '|' -f 2)
! fits "$i" '[a-z0-9.-]+' || ! echo "$systems" | grep -q "^$i|" || use "$i" # so this one loads
[ "$state" != auto ] || drain # before the screen says that a key stops it: none is thrown away after that
draw
[ "$state" = auto ] || drain
while :; do
	wait=2
	[ "$state" != auto ] || { # until the next second, and it asks at once: the time counts from there
		clock
		i=$(((end - now) % 100))
		[ "$i" -gt 5 ] || i=50
		[ "$polled" ] || i=5
		wait=$(printf '0.%02d' "$i")
	}
	if ! IFS= read -r -s -n 1 -t "$wait" k; then
		[ "$state" != auto ] || {
			[ -z "$plan" ] || count
			[ "$shown" = 0 ] || [ "$polled" != 1 ] || { polled=2; continue; } # every other second
			polled=1
		}
		new=$(disks) # a driver or a slow disk may come later
		[ "$state" != auto ] || ! read -r -t 0 || continue # a key: first of all
		[ "$new" = "$table" ] && web=$(server "") || web=$(server "disks=$(offer "$new")")
		before=$state state=$(get "$web" state | head -n 1)
		[ "$state" != start ] || [ "$before" != auto ] || ! read -r -t 0 || fail "Somebody pressed a key. Nothing was erased."
		[ "$state" != start ] || break # its disk is one of the old table, which the page has shown
		text=$(get "$web" note)
		[ "$state" != auto ] || { text=$stops plan=$(get "$web" plan | head -n 1); take_left "$web"; }
		[ "$new" = "$table" ] && [ "$text" = "$said" ] || {
			table=$new said=$text note=$text
			look
			paint
		}
		web=
		[ "$state" != gone ] || [ "$mine" ] || again # PXEChamp has restarted, say: a new code
		[ "$state" = "$before" ] || side
		continue
	fi
	[ "$state" != auto ] || { # whoever stands here comes first
		claim || break
		sleep 1
		drain
		said='' note="Cancelled. Nothing was erased."
		draw
		continue
	}
	case $k in
	"$esc")
		read -r -s -n 1 -t 1 _ && read -r -s -n 1 -t 1 k
		case $k in
		A) move -1 ;;
		B) move 1 ;;
		*) continue ;;
		esac
		paint
		continue
		;;
	'') ;;
	*) continue ;;
	esac
	note=
	[ "$at" = stop ] || claim || break
	case $at in
	install) break ;;
	stop)
		case $(choose "Nothing was erased." "Back|" "Start again|again" "Restart the machine|reboot" "Turn it off|poweroff") in
		again) again ;;
		reboot) reboot -f ;;
		poweroff) poweroff -f ;;
		esac
		;;
	*) change "$at" && home ;;
	esac
	draw
done

auto=
wait= # for somebody who has read the password: it is on this screen and nowhere else
if [ "$web" ]; then
	one() { get "$web" "$1" | head -n 1; }
	keymap=$(one keymap) image=$(one image) disk=$(one disk) hostname=$(one hostname) user=$(one user) hash=$(one hash) keys=$(get_keys "$web")
	auto=$(one auto) # nobody is here
	address=$(one address) gateway=$(one gateway) dns=$(one dns) timezone=$(one timezone) scripts=$(get_scripts "$web")
	wrong="The answers from the web UI do not look right. Nothing was erased."
	fits "$image" '[a-z0-9.-]+' && fits "$disk" '[a-z0-9]+' && fits "$hostname" "$ok_name" || fail "$wrong"
	typed_name=1 typed_user=1 picked=1
	use "$image"
	[ "$whole" ] || { fits "$keymap" '[a-z]{2,5}' && fits "$user" "$ok_user" && ! fits "$user" "$taken" && fits "$hash" "$ok_hash" &&
		[ "$(get "$web" script | wc -l)" = "$(get_scripts "$web" | wc -l)" ] &&
		[ "$(get "$web" key | wc -l)" = "$(get_keys "$web" | wc -l)" ] && fits "$address" "($ok_address)?" && fits "$gateway" "($ok_ip)?" && fits "$dns" "($ok_ip)?" &&
		grep -qxF "$timezone" /zones; } || fail "$wrong"
	line=$(echo "$table" | grep "^$disk|") || fail "There is no disk $disk. Nothing was erased."
	held=$(has "$disk")
elif [ "$whole" ]; then
	hostname=$image
	server "start=$image&hostname=$hostname" >/dev/null
else
	reply=$(server "start=$image&hostname=$hostname&address=$address")
	scripts=$(get_scripts "$reply")
	[ -z "$scripts" ] || echo "$scripts" >/run/scripts
	scripts=$(cat /run/scripts 2>/dev/null)
	while [ "$(echo "$names" | grep -c .)" != "$(echo "$scripts" | grep -c .)" ]; do
		case $(choose "PXEChamp did not hand out the post-install scripts.
It does so once after each start of the machine. Nothing was erased." "Restart the machine|reboot" "Install without the scripts|without") in
		reboot) reboot -f ;;
		without) names='' scripts='' ;;
		esac
	done
	case $secret in
	saved)
		[ -e /run/hash ] || get "$reply" hash >/run/hash
		hash=$(cat /run/hash)
		fits "$hash" "$ok_hash" || {
			rm /run/hash
			fail "PXEChamp did not hand out the saved password. Nothing was erased."
		}
		;;
	*)
		hash=$(printf %s "$password" | mkpasswd -s -m sha512) || fail "mkpasswd failed."
		[ "$secret" = typed ] || wait=1
		;;
	esac
fi

clear
box --width 76 "$(bold "Installing $name")" "$hostname, on $disk"
echo
# gauge TEXT: a bar of the percents on stdin, after the number: the web UI on a phone shows the left half
gauge() {
	bar=$(printf '%50s' '')
	while read -r n; do
		[ "$n" -le 100 ] 2>/dev/null || continue
		full=$(echo "$bar" | cut -c 1-$((n / 2)) | tr ' ' '#')
		[ "$n" -ge 2 ] || full=
		rest=$(echo "$bar" | cut -c 1-$((50 - n / 2)) | tr ' ' '-')
		[ "$n" -lt 100 ] || rest=
		printf '\r  %-16.16s %3d %% %s%s\033[0m%s' "$1" "$n" "$ink" "$(echo "$full" | sed 's/#/█/g')" "$(echo "$rest" | sed 's/-/░/g')"
	done
	echo
}
percent() { while read -r n; do echo $((n * 100 / $1)); done; }
# report STATE: passes the percents on, and every 2 seconds and at the end to the web UI, until PXEChamp does not answer
report() {
	next=0
	while read -r n; do
		[ "$n" ] || continue
		echo "$n"
		now=$(cut -d. -f1 /proc/uptime)
		[ -z "$next" ] || { [ "$now" -lt "$next" ] && [ "$n" != 100 ]; } || { tell "$1" "$n" "" && next=$((now + 2)) || next=; }
	done
	return 0
}

# UEFI: a boot entry for the new system, behind the network. Without one the firmware starts the disk by
# the path that all systems share; then the shim makes the entry and restarts once more, and it may come
# before the network. A variable is a file, 4 bytes of attributes and the value, which is hex here.
var_file() { echo "$efi/$1-8be4df61-93ca-11d2-aa0d-00e098032b8c"; }
get_var() { cat "$(var_file "$1")" 2>/dev/null | hex | cut -c 9-; }
set_var() { # NAME VALUE
	printf "$(echo "07000000$2" | sed 's/../\\x&/g')" 2>/dev/null >"$(var_file "$1")"
	[ "$(get_var "$1")" = "$2" ]
}
le() { printf "%0$(($2 * 2))x" "$1" | fold -w 2 | tac | tr -d '\n'; } # NUMBER BYTES, the lowest byte first
utf16() { printf %s "$1" | hex | sed 's/../&00/g; s/$/0000/'; }
entry_name() { echo "Boot$(echo "$1" | sed 's/\(..\)\(..\)/\2\1/' | tr a-f A-F)"; } # of a number in BootOrder
part() { blkid -p -o value -s "PART_ENTRY_$1" "$2"; }
# guids: of the partitions on stdin, as they are in a boot entry
guids() {
	while read -r p; do part UUID "$p"; done | grep -x '.\{36\}' | tr -d - |
		sed 's/^\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)\(..\)/\4\3\2\1\6\5\8\7/'
}
parts() { lsblk -nrpo NAME,PKNAME | awk -v d="/dev/$disk" "\$2 $1 d {print \$1}"; } # == this disk, != the others
# from_disk ENTRY: it is on and starts from a disk. Its device path is a list of nodes: type, length, data
from_disk() {
	[ $((0x0${1:0:2} & 1)) = 1 ] || return
	case $1 in *440056004400*) return 1 ;; esac # a DVD drive, else it looks like a disk
	p=${1:12} node=
	while [ "$p" ] && [ "${p:0:4}" != 0000 ]; do p=${p:4}; done # the name
	p=${p:4}
	while [ "${#p}" -gt 8 ]; do
		node=${p:0:4}
		case $node in 0401 | 0302 | 0312 | 0317 | 031a | 031d) return 0 ;; esac # partition, SCSI, SATA, NVMe, SD, eMMC
		size=$((0x${p:6:2}${p:4:2} * 2))
		[ "$size" -ge 8 ] || return 1
		p=${p:size}
	done
	[ "$node" = 0101 ] # only a PCI device: VirtIO
}
# new_entry: that of the system on this disk, with the loader and the name that the shim takes
new_entry() {
	esp=$(parts == | while read -r p; do [ "$(part TYPE "$p")" != c12a7328-f81f-11d2-ba4b-00a0c93ec93b ] || echo "$p"; done | head -n 1)
	[ "$esp" ] && mount -t vfat -o ro "$esp" /mnt 2>/dev/null || return
	for f in /mnt/EFI/*/BOOTX64.CSV /mnt/EFI/*/shimx64.efi /mnt/EFI/*/grubx64.efi; do [ ! -e "$f" ] || break; done
	text=$(tr -cd '\n\040-\176' <"$f" 2>/dev/null | head -n 1) # LOADER,NAME,,TEXT in UTF-16
	[ -z "$whole" ] || f=/mnt/EFI/BOOT/BOOTX64.EFI text=$name
	umount /mnt
	[ "$text" ] || return
	dir=${f%/*} loader=${f##*/} title=${image%%-*}
	[ "$loader" != BOOTX64.CSV ] || { loader=${text%%,*} title=${text#*,} && title=${title%%,*}; }
	at=/sys/class/block/${esp##*/} sector=$(($(blockdev --getss "/dev/$disk") / 512))
	loader=$(utf16 "\\EFI\\${dir##*/}\\$loader")
	path=04012a00$(le "$(cat "$at/partition")" 4)$(le $(($(cat "$at/start") / sector)) 8)$(le $(($(cat "$at/size") / sector)) 8)$(echo "$esp" | guids)0202
	path=${path}0404$(le $((${#loader} / 2 + 4)) 2)${loader}7fff0400
	echo "01000000$(le $((${#path} / 2)) 2)$(utf16 "$title")$path"
}
# set_order: removes the entries of the erased system ($gone: its partitions) and puts the new one right
# behind the one that the machine has started from, the network. When that is behind a disk or not in the
# order, the owner has set it so: then the new one comes where the old one was, else last.
set_order() {
	efivars || return
	new=$(new_entry) network=$(get_var BootCurrent) before=$(get_var BootOrder | fold -w 4)
	hint="Next boot needs the network first in the boot order of the firmware."
	for i in $before; do
		[ "$i" != "$network" ] || { hint='' && break; }
		! from_disk "$(get_var "$(entry_name "$i")")" || break
	done
	gone=$({ echo "$gone" && parts == | guids; } | grep -vxF "$(parts != | guids)") # not those of a copy of this disk
	old='' number=
	for f in "$efi"/Boot[0-9A-F][0-9A-F][0-9A-F][0-9A-F]-*; do
		i=${f##*/Boot} && i=${i%%-*} && v=$(get_var "Boot$i")
		i=$(le "0x$i" 2) p=$(echo "$v" | sed -n 's/.*04012a00.\{40\}\(.\{32\}\)0202.*/\1/p')
		if [ "$p" ] && echo "$gone" | grep -qxF "$p"; then
			rm -f "$f"
			old="$old $i"
		elif [ "$new" ] && [ "$v" = "$new" ]; then
			number=$i
		fi
	done
	if [ "$new" ] && [ -z "$number" ]; then
		n=0
		while [ -e "$(var_file "$(printf Boot%04X $n)")" ]; do n=$((n + 1)); done
		number=$(le $n 2)
		set_var "$(entry_name "$number")" "$new" || { rm -f "$(var_file "$(entry_name "$number")")" && number=; }
	fi
	after='' put=$number
	for i in $before; do
		case " $old $number " in
		*" $i "*) [ -z "$hint" ] || { after=$after$put && put=; } ;;
		*)
			after=$after$i
			[ "$hint" ] || [ "$i" != "$network" ] || { after=$after$put && put=; }
			;;
		esac
	done
	after=$after$put
	[ "$after" = "$(echo "$before" | tr -d '\n')" ] || set_var BootOrder "$after"
}

# finish: the new system is on the disk
ran= # the names of the post-install scripts whose report will come
finish() {
	set_order # when that fails, the system starts all the same
	sync
	server "state=done&percent=100${hint:+&network=late}${ran:+&scripts=$ran}" >/dev/null
	took=$(($(cut -d. -f1 /proc/uptime) - started))
	clear
	if [ -z "$wait" ]; then
		page=$(get "$saved" page) # some time to read it
		box --width 76 "$name is on $disk, in $took seconds." "" "Let the machine boot from its disk." ${page:+"Some minutes later, open $page"} ${hint:+"$hint"}
		for i in ${page:+10 9 8 7 6 5 4} 3 2 1; do
			printf '\r  It restarts in %2s ' "$i"
			sleep 1
		done
		reboot -f
	fi
	box --width 76 --padding "2 6" "$(bold "$name is on $disk, in $took seconds.")" "" \
		"User        $(bold --foreground "$gold" "$user")" "" "Password    $(bold --foreground "$gold" "$password")" "" \
		"Note them down: the password is shown only here." "The new system shows its address on its login screen." ${hint:+"$hint"}
	printf '\n  Press Enter to restart the machine.'
	enter
	reboot -f
}

# load: waits for what is left of the image
load() {
	{
		while [ -e /run/loading ]; do
			stat -c %s /image/file 2>/dev/null
			sleep 1
		done
		[ ! -e /run/loaded ] || cat /run/size
	} | percent "$(cat /run/size)" | report loading | gauge "Loading"
	[ -e /run/loaded ]
}
# unpacked: the bytes in the .xz. Its last block, the index, has two numbers for each block, the second is that size
unpacked() {
	index=$((($(tail -c 8 /image/file | head -c 4 | od -An -tu4) + 1) * 4))
	tail -c $((index + 12)) /image/file | head -c $index | od -An -v -tu1 | tr -s ' ' '\n' | grep . | awk '
		NR == 1 {m = 1; next}
		{v += $1 % 128 * m; m *= 128}
		$1 < 128 {n++; if (n == 1) last = 2 * v + 1; else if (n <= last && n % 2) sum += v; v = 0; m = 1}
		END {printf "%.0f", sum}'
}
# write_whole: as it is. How far it is, the disk tells
write_whole() {
	sectors() { awk '{print $7}' "/sys/block/$disk/stat"; }
	before=$(sectors)
	rm -f /run/written
	touch /run/writing
	{
		{ xzcat /image/file | dd of="/dev/$disk" bs=1M iflag=fullblock conv=fsync; } 2>/run/write.log && touch /run/written
		rm /run/writing
	} &
	{
		while [ -e /run/writing ]; do
			echo $((($(sectors) - before) * 512))
			sleep 1
		done
		[ ! -e /run/written ] || echo "$need"
	} | percent "$need" | report writing | gauge "Writing to $disk"
	[ -e /run/written ]
}
[ -z "$whole" ] || {
	efivars || fail "$name needs UEFI. Turn off Legacy or CSM in the firmware setup. Nothing was erased."
	[ "$(get_var SecureBoot)" != 01 ] || fail "$name does not start with Secure Boot. Turn it off in the firmware setup. Nothing was erased."
}
started=$(cut -d. -f1 /proc/uptime)
{ fetched && { [ -e /run/loading ] || [ -e /run/loaded ]; } && load; } || {
	fetch || fail "$why"
	load || fail "Loading $file failed. Nothing was erased."
}
if [ "$whole" ]; then need=$(unpacked)
else need=$(qemu-img info --output=json /image/file | sed -n 's/.*"virtual-size": \([0-9]*\).*/\1/p' | sort -n | tail -n 1); fi
[ "${need:-0}" -gt 0 ] || fail "$file cannot be read. Nothing was erased."
[ "$(bytes "$disk")" -ge "$need" ] || fail "The disk is too small: $name needs $(gb "$need"). Nothing was erased."

# write, when it is still the disk that was picked
[ "$(disks | grep "^$disk|")" = "$line" ] && [ "$(has "$disk")" = "$held" ] || fail "$disk is not the disk that you picked any more. Nothing was erased."
[ "$picked" ] || [ "$(disks | wc -l)" = 1 ] || fail "There is another disk now, so pick the one to install on. Nothing was erased."
[ -z "$auto" ] || [ "$(disks)" = "$table" ] || fail "The machine has other disks now. Nothing was erased."
[ -z "$auto" ] || { # somebody may have taken it back while the image came
	for _ in 1 2 3 4 5; do
		may=$(get "$(server erase=1)" erase)
		[ -z "$may" ] || break
		sleep 2
	done
	case $may in
	yes) ;;
	no) fail "It was cancelled in the web UI. Nothing was erased." ;;
	*) fail "PXEChamp does not answer. Nothing was erased." ;;
	esac
}
gone=$(parts == | guids) hint=
# shellcheck disable=SC2046
wipefs -af $(lsblk -nrpo NAME "/dev/$disk" | sed 1d) "/dev/$disk" >/dev/null 2>/run/write.log || fail "$disk is in use. $(cat /run/write.log)"
if [ "$whole" ]; then
	write_whole
else
	qemu-img convert -p -n -W -f qcow2 -O host_device /image/file "/dev/$disk" 2>/run/write.log |
		tr '\r' '\n' | while IFS='(.' read -r _ percent _; do echo "$percent"; done | report writing | gauge "Writing to $disk"
fi || fail "Writing to $disk failed. $(tail -n 3 /run/write.log)"
rm /image/file /run/image
sync
blockdev --rereadpt "/dev/$disk"
[ -z "$whole" ] || finish

# the root file system is the one with cloud-init, wherever it is
root=
mkdir -p /mnt
for p in $(lsblk -nrpo NAME "/dev/$disk" | sed 1d); do
	type=$(blkid -o value -s TYPE "$p") # without it, mount only tries what the kernel has loaded
	mount -t "$type" "$p" /mnt 2>/dev/null || continue
	[ -e /mnt/usr/lib/os-release ] && [ -d /mnt/etc/cloud ] && root=$p && break
	umount /mnt
done
[ "$root" ] || fail "There is no system with cloud-init on $disk."

seed=/mnt/var/lib/cloud/seed/nocloud
mkdir -p $seed
admin=sudo
! grep -q '^wheel:' /mnt/etc/group || admin=wheel
[ "$keys" ] && pwauth=false || pwauth=true
printf 'instance-id: pxechamp-%s\nlocal-hostname: %s\n' "$(cat /proc/sys/kernel/random/uuid)" "$hostname" >$seed/meta-data
keyboard='' packages=
if [ -e /mnt/usr/bin/setupcon ]; then
	keyboard="keyboard: {layout: $keymap}"
elif [ -e /mnt/etc/vconsole.conf ]; then # AlmaLinux, Rocky: cloud-init says it did, and changes nothing
	conf=$(sed "s/^KEYMAP=.*/KEYMAP=$keymap/" /mnt/etc/vconsole.conf)
	echo "$conf" >/mnt/etc/vconsole.conf # the same file, it keeps its SELinux label
elif [ "$keymap" != us ]; then # Debian: its image has no keymaps, the package reads this file
	echo "XKBLAYOUT=$keymap" >/mnt/etc/default/keyboard
	packages=console-setup
fi
case $(cat /sys/class/dmi/id/sys_vendor /sys/class/dmi/id/product_name 2>/dev/null) in
*VMware*) ls /mnt/usr/bin/vmtoolsd >/dev/null 2>&1 || packages="$packages open-vm-tools" ;;
*QEMU* | *KVM*) ls /mnt/usr/*bin/qemu-ga >/dev/null 2>&1 || packages="$packages qemu-guest-agent" ;;
esac
# shellcheck disable=SC2086
packages=$(echo $packages | sed 's/ /, /') # at most two
# cloud-init reads a mail: each post-install script as it is, then our part. The lists of all add up
# (users, packages), of a single value the first one counts. A part that it cannot read, it leaves out.
merge='Merge-Type: dict(no_replace,recurse_list)+list(append)'
{
	printf 'MIME-Version: 1.0\nContent-Type: multipart/mixed; boundary="pxechamp"\n\n'
	[ -z "$scripts" ] || echo "$scripts" | while read -r text _; do
		printf -- '--pxechamp\nContent-Type: text/plain; charset="utf-8"\nContent-Transfer-Encoding: base64\n%s\n\n%s\n' "$merge" "$(echo "$text" | fold -w 76)"
	done
	cat <<END
--pxechamp
Content-Type: text/cloud-config
$merge

#cloud-config
manage_etc_hosts: true
timezone: $timezone
$keyboard
ssh_pwauth: $pwauth
users:
  - name: $user
    groups: [$admin]
    shell: /bin/bash
    lock_passwd: false
    passwd: '$hash'
    sudo: ['ALL=(ALL) ALL']
${keys:+    ssh_authorized_keys:
$(echo "$keys" | sed "s/.*/      - '&'/")}
${packages:+packages: [$packages]}
--pxechamp--
END
} >$seed/user-data
{
	printf 'version: 2\nethernets:\n  eth0:\n    match: {macaddress: "%s"}\n' "$mac"
	# a fixed name: cloud-init of AlmaLinux 9 and Rocky Linux 9 finds the card only by its name. Not with
	# netplan: the initrd of Ubuntu has the card up already, then the new name fails and with it the address
	[ -e /mnt/usr/sbin/netplan ] || echo "    set-name: eth0"
	if [ "$address" ]; then
		echo "    addresses: [$address]"
		[ -z "$gateway" ] || echo "    routes: [{to: 0.0.0.0/0, via: $gateway}]"
		[ -z "$dns" ] || echo "    nameservers: {addresses: [$dns]}"
	else
		echo "    dhcp4: true"
	fi
} >$seed/network-config
chmod 600 $seed/*
# SELinux: files from outside have no label, the policy of the new system says which one they get
label=$(sed -n 's|^/var/lib/cloud(/\.\*)?[[:space:]]*||p' /mnt/etc/selinux/*/contexts/files/file_contexts 2>/dev/null)
[ -z "$label" ] || setfattr -n security.selinux -v "$label" /mnt/var/lib/cloud /mnt/var/lib/cloud/seed $seed $seed/*
# the address on the login screen
mkdir -p /mnt/etc/issue.d
printf 'IP: \\4\n\n' >/mnt/etc/issue.d/pxechamp.issue
[ -z "$label" ] || setfattr -n security.selinux -v system_u:object_r:etc_t:s0 /mnt/etc/issue.d /mnt/etc/issue.d/pxechamp.issue
# variables for the post-install scripts: cloud-init-main.service runs them, in older versions
# cloud-final.service. That one removes the folder, so nothing of it stays, and starts the report from /run:
# it waits for the end of cloud-init and tells PXEChamp once, with the output only when something failed
if [ "$scripts" ]; then
	env=/mnt/etc/systemd/system/cloud-.service.d
	[ -e /mnt/usr/bin/apt ] && manager=apt || manager=dnf
	mkdir -p $env
	{
		echo "url=${url%/files/*}/client/report token=$token"
		cat <<'END'
umask 077
mkdir -p /run/pxechamp && cd /run/pxechamp || exit
send() { # SECONDS
	cat /run/cloud-init/result.json >result 2>/dev/null && state=done || state=restarted
	grep -qF '"errors": []' result && : >output || tail -c 32768 /var/log/cloud-init-output.log >output
	curl -sf -m "$1" -o /dev/null -d "token=$token&state=$state" --data-urlencode result@result --data-urlencode output@output "$url"
	case $? in 0 | 22) ;; *) return 1 ;; esac # 22: it wants no report
}
pause() { sleep "$1" & wait $!; }  # so that the trap does not wait
trap 'send 5; exit' TERM # a script restarts the machine
until [ -e /run/cloud-init/result.json ]; do pause 2; done
for _ in $(seq 60); do ! send 20 || break; pause 60; done
cd / && rm -r /run/pxechamp /run/pxechamp-report
END
	} >$env/report
	ran=$(echo "$scripts" | cut -d ' ' -f 2- | hex)
	cat >$env/pxechamp.conf <<END
[Service]
Environment=DISTRO=${image%%-*} DISTRO_VERSION=${image#*-} PKG_MANAGER=$manager
Environment=INSTALL_USER=$user INSTALL_HOSTNAME=$hostname PXECHAMP_URL=${url%/files/*}
ExecStartPre=-/bin/sh -c '[ %n != cloud-final.service ] || { cp ${env#/mnt}/report /run/pxechamp-report; rm -r ${env#/mnt}; systemd-run --no-block --collect --unit=pxechamp-report -p After=network-online.target /bin/sh /run/pxechamp-report; }'
END
	[ -z "$label" ] || setfattr -n security.selinux -v system_u:object_r:systemd_unit_file_t:s0 $env $env/*
fi
umount /mnt || fail "Unmounting $root failed."
finish
