// The screen of a booting Linux in the web UI (linuxscreen.go). iPXE puts this program into the
// initramfs as /init, so the kernel starts it first. It leaves a copy of itself in the background, puts
// the real /init back and becomes it at once. The copy lives in a small root of its own, in RAM, so it
// does not matter what the system does with its own. It waits until the system has a network, or lends
// the card the address of iPXE where the image needs that (network). Then it connects to PXEChamp and
// runs dropbear on that connection. The only shell there is this program again: it sends the text
// console and types the keys that come back (stream), starts a shell for somebody in the system as
// it is then (shell), takes a file (file), or restarts the machine (restart).
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <linux/kd.h>
#include <linux/rtnetlink.h>
#include <linux/tcp.h>
#include <linux/vt.h>
#include <net/if.h>
#include <poll.h>
#include <pwd.h>
#include <sched.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/klog.h>
#include <sys/mount.h>
#include <sys/prctl.h>
#include <sys/reboot.h>
#include <sys/sendfile.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/statvfs.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <sys/xattr.h>
#include <termios.h>
#include <time.h>
#include <unistd.h>
#include "picture.h"

#define CELLS (500 * 200)
#define CONFIG 256 // bytes at the end of this file, written by the server: IP PORT SECONDS TOKEN SIZES [MAC ADDRESS GATEWAY LEASE]
// SIZES: PROGRAM/DROPBEAR/KEY, what the file has before that, KEY is that of PXEChamp
// MAC and so on: what iPXE had, for a system that has no network, or a late one (network). GATEWAY 0.0.0.0: not needed


static uint16_t raw[2 + CELLS]; // of vcsa: 4 bytes (lines, cols, x, y), then glyph and colors
static uint32_t now[CELLS], sent[CELLS];
static uint8_t out[sizeof(struct frame) + CELLS * 4 + 200 * 2];
static int dropbear;
static struct frame shown;
static uint16_t glyphs[512]; // glyph to Unicode, for kernels without vcsu (before 4.19)

static int64_t usec(void) {
	struct timespec t;
	clock_gettime(CLOCK_MONOTONIC, &t);
	return t.tv_sec * 1000000LL + t.tv_nsec / 1000;
}

static time_t uptime(void) { return usec() / 1000000; }

static void read_glyphs(int tty) {
	static struct unipair pairs[4096];
	struct unimapdesc map = {4096, pairs};
	if (ioctl(tty, GIO_UNIMAP, &map))
		return;
	memset(glyphs, 0, sizeof glyphs);
	for (int i = 0; i < map.entry_ct; i++)
		if (pairs[i].fontpos < 512 && (!glyphs[pairs[i].fontpos] || pairs[i].unicode < 0x7f))
			glyphs[pairs[i].fontpos] = pairs[i].unicode;
}

int send_all(int s, const uint8_t *b, size_t n) {
	while (n) {
		ssize_t w = write(s, b, n);
		if (w <= 0)
			return -1;
		b += w, n -= w;
	}
	return 0;
}

// grab reads the active console into now.
static struct frame grab(int vcsa, int vcsu) {
	struct frame f = {'S'};
	struct winsize ws;
	struct vt_stat vt;
	unsigned short himask = 0;
	int mode = KD_TEXT, keys = K_OFF, tty = open("tty0", O_RDWR | O_NOCTTY | O_NONBLOCK);
	if (tty < 0)
		return f;
	if (!ioctl(tty, VT_GETSTATE, &vt))
		f.tty = vt.v_active;
	ioctl(tty, KDGETMODE, &mode);
	ioctl(tty, KDGKBMODE, &keys);
	ioctl(tty, VT_GETHIFONTMASK, &himask);
	f.graphics = mode == KD_TEXT ? 0 : keys == K_XLATE || keys == K_UNICODE ? 2 : 1; // 2: it reads the console, as the Debian installer
	int ok = !ioctl(tty, TIOCGWINSZ, &ws), n = ws.ws_row * ws.ws_col;
	if (ok && !f.graphics && n > 0 && n <= CELLS && ws.ws_row <= 200) {
		int unicode = vcsu >= 0 && pread(vcsu, now, n * 4, 0) == n * 4;
		static int fonts; // the font is only read when somebody needs it
		if (!unicode || !fonts++)
			read_glyphs(tty);
		if (pread(vcsa, raw, 4 + n * 2, 0) == 4 + n * 2) {
			f.cols = ws.ws_col, f.lines = ws.ws_row;
			f.x = ((uint8_t *)raw)[2], f.y = ((uint8_t *)raw)[3];
			for (int i = 0; i < n; i++) {
				uint16_t c = raw[2 + i];
				uint32_t color = himask ? c >> 9 & 0x7f : c >> 8;
				if (!unicode)
					now[i] = glyphs[(c & 0xff) | (himask && c & himask ? 256 : 0)];
				else if (now[i] >= '_' && now[i] <= '~' && (c & 0xff) != now[i] && glyphs[c & 0xff] > '~')
					now[i] = glyphs[c & 0xff]; // the line drawing of a VT100: the kernel says q for ─
				now[i] = (now[i] & 0xffffff) | color << 24;
			}
		}
	}
	close(tty);
	return f;
}

// send_screen sends the rows that changed, or only a sign of life. all: every row.
static int send_screen(int s, int vcsa, int vcsu, int all) {
	static struct frame old;
	struct frame f = grab(vcsa, vcsu);
	all |= f.cols != old.cols || f.lines != old.lines || f.graphics != old.graphics;
	uint8_t *p = out + sizeof f;
	for (uint16_t y = 0; y < f.lines; y++) {
		size_t row = f.cols * 4;
		if (!all && !memcmp(now + y * f.cols, sent + y * f.cols, row))
			continue;
		memcpy(p, &y, 2);
		memcpy(p + 2, now + y * f.cols, row);
		memcpy(sent + y * f.cols, now + y * f.cols, row);
		p += 2 + row;
		f.rows++;
	}
	old = shown = f;
	memcpy(out, &f, sizeof f);
	return send_all(s, out, p - out);
}

// type_keys types what a terminal would send. 0xff and a number switch to that console.
static void type_keys(const uint8_t *b, int n) {
	int tty = open("tty0", O_RDWR | O_NOCTTY | O_NONBLOCK);
	for (int i = 0; tty >= 0 && i < n; i++) {
		if (b[i] == 0xff && i + 1 < n)
			ioctl(tty, VT_ACTIVATE, b[++i]);
		else
			ioctl(tty, TIOCSTI, b + i);
	}
	close(tty);
}

// connect_server returns a connection that the server accepted, -1: try again, -2: it refused.
static int connect_server(const char *ip, const char *port, const char *token) {
	struct sockaddr_in to = {AF_INET, htons(atoi(port)), {inet_addr(ip)}};
	struct timeval limit = {uptime() > 60 ? 5 : 1}; // the first try may come before the link is up, and TCP repeats it later and later
	char b[256] = "GET /client/linux?token=";
	int s = socket(AF_INET, SOCK_STREAM | SOCK_CLOEXEC, 0), n = 0;
	setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, &limit, sizeof limit); // connect(), too
	limit.tv_sec = 5;
	setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, &limit, sizeof limit);
	int gone = 8000; // a row goes out every second; the kernel alone waits for a quarter of an hour
	setsockopt(s, IPPROTO_TCP, TCP_USER_TIMEOUT, &gone, sizeof gone);
	strcat(strcat(strcat(strcat(b, token), " HTTP/1.1\r\nHost: "), ip), "\r\n\r\n");
	if (connect(s, (void *)&to, sizeof to) || send_all(s, (void *)b, strlen(b)))
		goto fail;
	memset(b, 0, sizeof b);
	while (!strstr(b, "\r\n\r\n"))
		if (n == sizeof b - 1 || recv(s, b + n++, 1, 0) != 1)
			goto fail;
	if (!strncmp(b + 9, "101", 3)) {
		limit.tv_sec = 0; // not for dropbear
		setsockopt(s, SOL_SOCKET, SO_SNDTIMEO, &limit, sizeof limit);
		setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, &limit, sizeof limit);
		return s;
	}
	close(s);
	return !strncmp(b + 9, "403", 3) ? -2 : -1;
fail:
	close(s);
	return -1;
}

#define SEARCH "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

static void run(char **argv) {
	signal(SIGCHLD, SIG_DFL);
	char *env[] = {SEARCH, "HOME=/", 0};
	syscall(SYS_execveat, dropbear, "", argv, env, AT_EMPTY_PATH);
	_exit(1);
}

static int64_t cpu(void) {
	struct timespec t;
	clock_gettime(CLOCK_PROCESS_CPUTIME_ID, &t);
	return t.tv_sec * 1000000LL + t.tv_nsec / 1000;
}

static int looking, fresh = 1; // somebody has the page open; all of the picture is new
static int64_t used;            // when somebody last typed or moved the mouse

// take_keys: keys as a terminal sends them, 0xff and a number for a console, and 0xfe with 5 bytes: v
// (looking) or what input() takes.
static void take_keys(const uint8_t *b, int n) {
	static uint8_t part[6];
	static int have;
	for (int i = 0, end; i < n; i = end) {
		end = i + 1;
		if (have || b[i] == 0xfe) {
			part[have++] = b[i];
			if (have < 6)
				continue;
			have = 0;
			uint16_t x = part[2] | part[3] << 8, y = part[4] | part[5] << 8;
			if (part[1] == 'v') {
				looking = x, fresh = 1;
				if (!looking)
					close_input(), close_egl();
			} else
				input(part[1], x, y), used = usec();
			continue;
		}
		while (end < n && b[end] != 0xfe)
			end++;
		type_keys(b + i, end - i), used = usec();
	}
}

#define SELF "/pxechamp-screen"

static int domain(const char *type) {
	char now[128] = "";
	int f = open("/proc/self/attr/current", O_RDONLY | O_CLOEXEC);
	read(f, now, sizeof now - 1);
	close(f);
	return strstr(now, type) != 0;
}

// again starts this program once more when the system has loaded a policy of SELinux since its start. What was there
// before is kernel_t then, and that may start nothing that is in our root. The policy has a way out: a file with the
// label of systemd starts as init_t, and that may become unconfined_t, as somebody who logs in (unconfined).
static void again(const char *what, char **env) {
	static const char label[] = "system_u:object_r:init_exec_t:s0";
	if (domain(":kernel_t:") && !setxattr(SELF, "security.selinux", label, sizeof label, 0))
		execve(SELF, (char *[]){"@pxechamp-screen", "-c", (char *)what, 0}, env);
}

static void unconfined(char **argv, char **env) {
	static const char user[] = "unconfined_u:unconfined_r:unconfined_t:s0-s0:c0.c1023";
	if (!domain(":init_t:"))
		return;
	int f = open("/proc/self/attr/exec", O_WRONLY | O_CLOEXEC);
	if (write(f, user, sizeof user) > 0)
		execve(SELF, argv, env);
	write(f, "", 0); // not for the next program either
	close(f);
}

// stream is the shell of PXEChamp: rows or the tiles of a picture go out as they change, keys come in.
static int stream(void) {
	signal(SIGCHLD, SIG_IGN); // the helper of picture.c may end by itself, see main
	int all = 1;
	if (chdir("/dev"))
		return 1;
	int vcsa = open("vcsa", O_RDONLY | O_CLOEXEC), vcsu = open("vcsu", O_RDONLY | O_CLOEXEC);
	for (int64_t next = 0, last = 0;;) {
		struct pollfd p[] = {{0, POLLIN}, {vcsa, POLLPRI}};
		int64_t start = usec(), before = cpu(), left = next - start;
		if (left <= 0) {
			static time_t looked;
			if (looked != uptime())
				looked = uptime(), again(looking ? "looking" : "stream", environ);
			if (send_screen(1, vcsa, vcsu, all))
				return 0;
			all = 0;
			int show = looking && shown.graphics;
			if (show) {
				open_input();
				if (send_picture(1, fresh))
					return 0;
			}
			fresh = !show;
			// at most 25 screens a second and 5% of a CPU: in the text mode of a VM a screen takes 8 ms.
			// A picture: 10 a second and 10%, 2 a second while nothing changes; 25 and 30% while somebody uses it
			int busy = start - used < 2000000;
			int64_t rest = !show ? 20 * (usec() - start) : (busy ? 3 : 10) * (cpu() - before), least = !show || busy ? 40000 : still < 20 ? 100000 : 500000;
			next = start + (rest < least ? least : rest > 2000000 ? 2000000 : rest);
			last = start;
			poll(p, show ? 1 : 2, show ? 0 : 1000);
		} else
			poll(p, 1, left / 1000 + 1);
		if (p[0].revents) {
			uint8_t b[256];
			int n = read(0, b, sizeof b);
			if (n <= 0)
				return 0;
			take_keys(b, n);
			if (used > last && next > last + 40000) // it waits as if nobody were there
				next = last + 40000, still = 0;
		}
	}
}

// term_or_xterm: the system may not know a new terminal.
static const char *term_or_xterm(const char *term) {
	static const char *const dirs[] = {"/usr/share/terminfo", "/lib/terminfo", "/etc/terminfo"};
	for (int i = 0; i < 3; i++) {
		char name[128];
		snprintf(name, sizeof name, "%s/%c/%s", dirs[i], *term, term);
		if (!access(name, F_OK))
			return term;
	}
	return "xterm";
}

static void login_shell(const char *slave, const char *term) {
	struct passwd *root = getpwnam("root");
	const char *sh = root && *root->pw_shell ? root->pw_shell : "/bin/sh", *home = root ? root->pw_dir : "/";
	char vars[4][128], name[64];
	setsid();
	int tty = open(slave, O_RDWR); // it becomes the terminal of the new session
	struct termios t;
	if (tty < 0 || tcgetattr(tty, &t))
		_exit(1);
	t.c_iflag |= IUTF8;
	tcsetattr(tty, TCSANOW, &t);
	for (int fd = 0; fd < 3; fd++)
		dup2(tty, fd);
	if (tty > 2)
		close(tty);
	if (chdir(home))
		chdir("/");
	snprintf(vars[0], 128, "HOME=%s", home);
	snprintf(vars[1], 128, "SHELL=%s", sh);
	snprintf(vars[2], 128, "TERM=%s", term_or_xterm(term));
	snprintf(name, sizeof name, "-%s", strrchr(sh, '/') ? strrchr(sh, '/') + 1 : sh);
	char *env[] = {SEARCH, vars[0], vars[1], vars[2], "USER=root", "LOGNAME=root", "LANG=C.UTF-8", 0};
	execle(sh, name, (char *)0, env);
	execle("/bin/sh", "-sh", (char *)0, env);
	dprintf(2, "This system has no shell yet.\r\n");
	_exit(1);
}

// shell is a shell for somebody, as root in the root that init has now. how: TERM COLS ROWS. What is typed
// comes in parts, each after its length, a byte; 0 is a new size, two numbers of 2 bytes.
static int shell(const char *how) {
	struct winsize size = {0};
	char term[64] = "";
	sscanf(how, "%63s %hu %hu", term, &size.ws_col, &size.ws_row);
	int master;
	if (setns(open("/proc/1/ns/mnt", O_RDONLY | O_CLOEXEC), CLONE_NEWNS) // its / is that of init from then on
	    || (master = posix_openpt(O_RDWR | O_NOCTTY | O_CLOEXEC)) < 0 || unlockpt(master)) {
		dprintf(1, "This system has no terminals yet, try again in a moment.\r\n");
		return 1;
	}
	ioctl(master, TIOCSWINSZ, &size);
	pid_t sh = fork();
	if (!sh)
		login_shell(ptsname(master), term);
	pid_t in = fork();
	if (!in) {
		uint8_t b[255];
		prctl(PR_SET_PDEATHSIG, SIGKILL);
		for (int n; (n = getchar()) != EOF;) {
			if (fread(b, 1, n ? n : 4, stdin) != (n ? n : 4))
				break;
			if (n) {
				if (send_all(master, b, n))
					break;
				continue;
			}
			size.ws_col = b[0] | b[1] << 8, size.ws_row = b[2] | b[3] << 8;
			ioctl(master, TIOCSWINSZ, &size);
		}
		_exit(0);
	}
	if (!fork()) {
		static uint8_t b[1 << 14];
		prctl(PR_SET_PDEATHSIG, SIGKILL);
		for (int n; (n = read(master, b, sizeof b)) > 0 && !send_all(1, b, n);)
			;
		_exit(0);
	}
	close(master);
	// the first that ends ends all: the shell, or the connection. The kernel hangs up the shell when nobody has master
	int status = 0;
	pid_t first = wait(&status);
	if (first != in)
		usleep(100000); // for the last words, or the shell itself
	if (first != sh && waitpid(sh, &status, WNOHANG) != sh)
		return 1;
	return WIFEXITED(status) ? WEXITSTATUS(status) : 1;
}

// place goes where a file is found: to the desktop of who is logged in at the screen, as that user, else to the
// home of root.
static void place(void) {
	int mode = KD_TEXT;
	uid_t uid = 0;
	char line[512], desktop[256] = "Desktop";
	ioctl(open("/dev/tty0", O_RDWR | O_NOCTTY | O_CLOEXEC), KDGETMODE, &mode);
	FILE *f = fopen("/run/systemd/seats/seat0", "re");
	while (f && fgets(line, sizeof line, f))
		sscanf(line, "ACTIVE_UID=%u", &uid);
	struct passwd *user = uid < 1000 ? 0 : getpwuid(uid); // below: the login screen
	if (!user || initgroups(user->pw_name, user->pw_gid) || setgid(user->pw_gid) || setuid(uid))
		user = getpwnam("root");
	if (chdir("/") || (user && chdir(user->pw_dir)) || mode == KD_TEXT)
		return;
	f = fopen(".config/user-dirs.dirs", "re"); // it has another name in other languages
	while (f && fgets(line, sizeof line, f))
		sscanf(line, "XDG_DESKTOP_DIR=\"$HOME/%255[^\"]", desktop);
	chdir(desktop);
}

// room is how many bytes a file may have here. The system is in RAM, and 100 MB stay free for it.
static int64_t room(void) {
	char line[128];
	long long kb = 0;
	struct statvfs fs;
	FILE *f = fopen("/proc/meminfo", "re");
	while (f && fgets(line, sizeof line, f))
		sscanf(line, "MemAvailable: %lld", &kb);
	int64_t ram = kb * 1024 - 100000000, disk = !statvfs(".", &fs) && fs.f_blocks ? (int64_t)fs.f_bavail * fs.f_frsize : INT64_MAX;
	return ram < 0 ? 0 : ram < disk ? ram : disk;
}

// file takes a file. In: its size, 8 bytes, the length of its name, a byte, its name, and after "go" what is in it.
// Out: "full BYTES", "error WHY" or "go", then "done PATH". It gets its name at the end, so no half one stays, and
// a new name when there is one already.
static int file(void) {
	static uint8_t b[1 << 16];
	char name[256] = "", as[300], temp[] = ".pxechamp-XXXXXX", dir[512] = "";
	int64_t size = 0;
	uint8_t len = 0;
	signal(SIGPIPE, SIG_IGN);
	dprintf(1, "file\n"); // one from before an update of PXEChamp says something else and gets nothing
	if (fread(&size, 8, 1, stdin) != 1 || fread(&len, 1, 1, stdin) != 1 || fread(name, 1, len, stdin) != len || !*name || strchr(name, '/'))
		return 1;
	setns(open("/proc/1/ns/mnt", O_RDONLY | O_CLOEXEC), CLONE_NEWNS);
	place();
	int64_t most = room();
	if (size > most)
		return dprintf(1, "full %lld\n", (long long)most), 1;
	int f = mkostemp(temp, O_CLOEXEC);
	if (f < 0)
		return dprintf(1, "error %s\n", strerror(errno)), 1;
	dprintf(1, "go\n");
	for (ssize_t n; size > 0; size -= n) {
		n = fread(b, 1, size < sizeof b ? size : sizeof b, stdin);
		if (n <= 0 || send_all(f, b, n)) {
			dprintf(1, "error %s\n", strerror(errno));
			unlink(temp);
			return 1;
		}
	}
	char *end = strrchr(name, '.');
	if (!end || end == name)
		end = name + strlen(name);
	snprintf(as, sizeof as, "%s", name);
	int bad = close(f);
	for (int i = 2; !bad && (bad = link(temp, as)) && errno == EEXIST; bad = 0, i++)
		snprintf(as, sizeof as, "%.*s-%d%s", (int)(end - name), name, i, end);
	if (bad)
		dprintf(1, "error %s\n", strerror(errno));
	unlink(temp);
	return bad || dprintf(1, "done %s/%s\n", getcwd(dir, sizeof dir) && dir[1] ? dir : "", as) < 0;
}

#define EFI_GLOBAL "-8be4df61-93ca-11d2-aa0d-00e098032b8c"

// boot_next makes the firmware start once more from what it started now, the network. The order of its
// entries stays. It returns what decides after the restart.
static const char *boot_next(void) {
	uint8_t entry[6]; // 4 bytes of attributes, then the number
	mkdir("/efi", 0700);
	mount("efivarfs", "/efi", "efivarfs", 0, 0);
	int from = open("/efi/BootCurrent" EFI_GLOBAL, O_RDONLY | O_CLOEXEC);
	if (from < 0 || read(from, entry, 6) != 6)
		return "order";
	entry[0] = 7, entry[1] = entry[2] = entry[3] = 0; // it is kept, also for the time after the start of a system
	int to = open("/efi/BootNext" EFI_GLOBAL, O_WRONLY | O_CREAT | O_CLOEXEC, 0644);
	return write(to, entry, 6) == 6 ? "network" : "order";
}

// restart answers what boot_next says, then a process of its own restarts the machine: by its init, and hard
// after 20 seconds, or at once when init is a script. That does nothing on a signal, or bash ends and the
// kernel with it. The kernel puts the shell before the name of a script.
static int restart(void) {
	dprintf(1, "restart %s\n", boot_next());
	if (fork())
		return 0;
	setsid();
	for (int fd = 0; fd < 3; fd++)
		close(fd);
	char name[16] = "", program[256] = "";
	read(open("/proc/1/comm", O_RDONLY | O_CLOEXEC), name, sizeof name - 1);
	read(open("/proc/1/cmdline", O_RDONLY | O_CLOEXEC), program, sizeof program - 1);
	int left = 20, len = strlen(program);
	if (!strncmp(name, "systemd", 7))
		kill(1, 34 + 5); // SIGRTMIN+5 of glibc: reboot.target
	else if (len > 1 && !strcmp(program + len - 2, "sh"))
		left = 1; // for the answer
	else {
		kill(1, SIGINT); // as Ctrl+Alt+Del
		left -= 4, sleep(4);
		kill(1, SIGTERM); // busybox: restart
	}
	sleep(left);
	kill(-1, SIGTERM); // ours, too: so the page sees at once that the machine is gone
	usleep(500000);
	if (!fork()) { // in case the disks or a driver hang
		sleep(10);
		int trigger = open("/proc/sysrq-trigger", O_WRONLY);
		write(trigger, "b", 1);
		_exit(0);
	}
	sync();
	reboot(RB_AUTOBOOT);
	_exit(1);
}

#define WAIT 5 // seconds that a system which had an address has for the next one
#define LIFE 60 // seconds that our address stays without us

struct nl {
	struct nlmsghdr h;
	union {
		struct ifaddrmsg a;
		struct rtmsg r;
	};
	char attrs[128];
};

static void attr(struct nl *m, int type, const void *data, int len) {
	struct rtattr *a = (void *)((char *)m + NLMSG_ALIGN(m->h.nlmsg_len));
	a->rta_type = type, a->rta_len = RTA_LENGTH(len);
	memcpy(RTA_DATA(a), data, len);
	m->h.nlmsg_len = NLMSG_ALIGN(m->h.nlmsg_len) + RTA_ALIGN(a->rta_len);
}

static void ask(int s, struct nl *m) {
	char answer[1024];
	m->h.nlmsg_flags |= NLM_F_REQUEST | NLM_F_ACK;
	send(s, m, m->h.nlmsg_len, 0);
	recv(s, answer, sizeof answer, 0);
}

// address adds, renews (RTM_NEWADDR) or removes our address. As a /32 it is an entry of its own beside
// those of the system, also when it is the same one, and it is no primary address of a net.
static void address(int s, int type, int card, in_addr_t ip) {
	struct nl m = {{NLMSG_LENGTH(sizeof m.a), type, type == RTM_NEWADDR ? NLM_F_CREATE | NLM_F_REPLACE : 0}, .a = {AF_INET, 32, 0, RT_SCOPE_UNIVERSE, card}};
	struct ifa_cacheinfo life = {LIFE, LIFE};
	attr(&m, IFA_LOCAL, &ip, 4);
	attr(&m, IFA_ADDRESS, &ip, 4);
	if (type == RTM_NEWADDR)
		attr(&m, IFA_CACHEINFO, &life, sizeof life);
	ask(s, &m);
}

// route leads to PXEChamp only. It goes with our address.
static void route(int s, int card, in_addr_t ip, in_addr_t to, in_addr_t gateway) {
	struct nl m = {{NLMSG_LENGTH(sizeof m.r), RTM_NEWROUTE, NLM_F_CREATE | NLM_F_REPLACE},
		.r = {AF_INET, 32, .rtm_table = RT_TABLE_MAIN, .rtm_protocol = RTPROT_STATIC, .rtm_scope = gateway ? RT_SCOPE_UNIVERSE : RT_SCOPE_LINK, .rtm_type = RTN_UNICAST, .rtm_flags = gateway ? RTNH_F_ONLINK : 0}};
	attr(&m, RTA_DST, &to, 4);
	attr(&m, RTA_OIF, &card, 4);
	attr(&m, RTA_PREFSRC, &ip, 4);
	if (gateway)
		attr(&m, RTA_GATEWAY, &gateway, 4);
	ask(s, &m);
}

// addresses looks for our address, and tells whether the system has one of its own.
static int addresses(int s, int card, in_addr_t ip, int *ours) {
	struct nl m = {{NLMSG_LENGTH(sizeof m.a), RTM_GETADDR, NLM_F_REQUEST | NLM_F_DUMP}, .a = {AF_INET}};
	static char b[32768];
	int others = 0;
	*ours = 0;
	send(s, &m, m.h.nlmsg_len, 0);
	for (;;) {
		int n = recv(s, b, sizeof b, 0);
		if (n <= 0)
			return 1; // rather nothing than a wrong step
		for (struct nlmsghdr *h = (void *)b; NLMSG_OK(h, n); h = NLMSG_NEXT(h, n)) {
			if (h->nlmsg_type != RTM_NEWADDR)
				return others; // NLMSG_DONE
			struct ifaddrmsg *a = NLMSG_DATA(h);
			int len = IFA_PAYLOAD(h), same = 0, brief = 0;
			for (struct rtattr *r = IFA_RTA(a); RTA_OK(r, len); r = RTA_NEXT(r, len)) {
				if (r->rta_type == IFA_LOCAL)
					same = !memcmp(RTA_DATA(r), &ip, 4);
				if (r->rta_type == IFA_CACHEINFO)
					brief = ((struct ifa_cacheinfo *)RTA_DATA(r))->ifa_valid <= LIFE;
			}
			if (same && brief && a->ifa_prefixlen == 32 && a->ifa_index == card)
				*ours = 1;
			else if (a->ifa_scope != RT_SCOPE_HOST)
				others = 1;
		}
	}
}

// find returns the network card with this MAC, 0 = there is none (yet).
static int find(int s, const char *mac, struct ifreq *card) {
	struct if_nameindex *all = if_nameindex();
	int found = 0;
	for (struct if_nameindex *i = all; i && i->if_index && !found; i++) {
		char text[18];
		strcpy(card->ifr_name, i->if_name);
		if (ioctl(s, SIOCGIFHWADDR, card))
			continue;
		uint8_t *m = (void *)card->ifr_hwaddr.sa_data;
		snprintf(text, sizeof text, "%02x:%02x:%02x:%02x:%02x:%02x", m[0], m[1], m[2], m[3], m[4], m[5]);
		if (!strcmp(text, mac))
			found = i->if_index;
	}
	if_freenameindex(all);
	return found;
}

// network lends the card the address that iPXE had, while the system has none: for an installer that
// asks before it sets up its network, or a system without one. No DHCP client: it ends with the lease.
static void network(const char *server, const char *mac, const char *address_, const char *gateway, int lease) {
	int s = socket(AF_NETLINK, SOCK_RAW | SOCK_CLOEXEC, NETLINK_ROUTE), u = socket(AF_INET, SOCK_DGRAM | SOCK_CLOEXEC, 0);
	struct timeval limit = {2};
	setsockopt(s, SOL_SOCKET, SO_RCVTIMEO, &limit, sizeof limit);
	in_addr_t ip = inet_addr(address_);
	time_t quiet = -WAIT; // since when the card has no address any more
	for (int had = 0; uptime() < lease; usleep(had || uptime() > 60 ? 1000000 : 200000)) {
		struct ifreq card = {0};
		int ours = 0, i = find(u, mac, &card);
		if (!i || addresses(s, i, ip, &ours) || had != ours) {
			if (ours)
				address(s, RTM_DELADDR, i, ip);
			had = 0;
			if (i)
				quiet = uptime();
			continue;
		}
		if (!ours && uptime() - quiet < WAIT)
			continue;
		if (!ioctl(u, SIOCGIFFLAGS, &card) && !(card.ifr_flags & IFF_UP)) {
			card.ifr_flags |= IFF_UP;
			ioctl(u, SIOCSIFFLAGS, &card);
		}
		address(s, RTM_NEWADDR, i, ip);
		route(s, i, ip, inet_addr(server), inet_addr(gateway));
		had = 1;
	}
}

static void put(const char *name, const char *text) {
	int f = open(name, O_WRONLY | O_CREAT, 0600);
	write(f, text, strlen(text));
	close(f);
}

static void take(int from, const char *name, int size, int mode) {
	int f = open(name, O_WRONLY | O_CREAT, mode);
	for (ssize_t n; size > 0 && (n = sendfile(f, from, 0, size)) > 0; size -= n)
		;
	close(f);
}

// own_root moves this process into a root of its own with what is in the file self.
static int own_root(int self, const char *sizes) {
	int program = 0, bear = 0, key = 0;
	sscanf(sizes, "%d/%d/%d", &program, &bear, &key);
	mkdir("/dev", 0755); // only a place for the mount, which moves on to /
	if (unshare(CLONE_NEWNS) || mount("pxechamp", "/dev", "tmpfs", 0, "mode=0700,size=4m") || chdir("/dev"))
		return -1;
	mkdir("dev", 0755), mkdir("proc", 0755), mkdir("etc", 0755), mkdir("own", 0700);
	lseek(self, 0, SEEK_SET);
	take(self, "pxechamp-screen", program, 0700);
	take(self, "dropbear", bear, 0700);
	take(self, "own/authorized_keys", key, 0600);
	put("etc/passwd", "root:x:0:0::/:/pxechamp-screen\n");
	put("etc/shells", "/pxechamp-screen\n");
	if (mount(".", "/", 0, MS_MOVE, 0) || chroot(".") || chdir("/"))
		return -1;
	return mount("dev", "/dev", "devtmpfs", 0, 0) || mount("proc", "/proc", "proc", 0, 0);
}

// how: IP PORT SECONDS TOKEN
static void watch(const char *how) {
	char ip[16], port[6], token[65], env[128];
	int seconds;
	if (sscanf(how, "%15s %5s %d %64s", ip, port, &seconds, token) != 4)
		return;
	snprintf(env, sizeof env, "PXECHAMP=%s", how); // others may read the arguments of a program
	signal(SIGPIPE, SIG_IGN);
	int null = open("/dev/null", O_RDWR | O_CLOEXEC), ready = 0;
	for (int fd = 0; fd < 3; fd++)
		dup2(null, fd);
	dropbear = open("/dropbear", O_RDONLY | O_CLOEXEC);
	for (time_t last = uptime(); uptime() - last < seconds; usleep(ready || uptime() > 60 ? 2000000 : 200000)) { // the start is worth seeing
		again("watch", (char *[]){env, 0});
		int s = connect_server(ip, port, token);
		if (s == -2)
			return;
		if (s < 0)
			continue;
		if (!ready++) { // the host key of this boot; not earlier, the kernel has more random numbers now
			pid_t maker = fork();
			if (!maker)
				run((char *[]){"@pxechamp-ssh", "dropbearkey", "-t", "ed25519", "-f", "/host", 0});
			waitpid(maker, 0, 0);
		}
		pid_t child = fork();
		if (!child) {
			setsid();
			signal(SIGPIPE, SIG_DFL);
			dup2(s, 0);
			dup2(s, 1);
			run((char *[]){"@pxechamp-ssh", "dropbear", "-i", "-s", "-j", "-k", "-W", "262144", "-r", "/host", "-D", "/own", 0});
		}
		close(s);
		waitpid(child, 0, 0);
		last = uptime();
	}
}

#define KEEP (256 << 10) // bytes of the start, in RAM
#define JOURNAL "/run/systemd/journal/socket"

// read_text reads the lines of the first console down to the cursor, returns the line of the cursor.
static int read_text(int vcsu, int vcsa, int tty, char text[][1504]) {
	static uint32_t cells[CELLS];
	struct winsize ws = {0};
	uint8_t at[4] = {0}; // lines, cols, x, y
	ioctl(tty, TIOCGWINSZ, &ws);
	int n = ws.ws_row * ws.ws_col * 4;
	if (ws.ws_row > 200 || ws.ws_col > 500 || pread(vcsa, at, 4, 0) != 4 || pread(vcsu, cells, n, 0) != n || at[3] >= ws.ws_row)
		return 0;
	for (int y = 0; y <= at[3]; y++) {
		char *p = text[y], *end = p;
		for (int x = 0; x < ws.ws_col; x++) {
			uint32_t c = cells[y * ws.ws_col + x];
			if (c < 0x80)
				*p++ = c < ' ' ? ' ' : c;
			else if (c < 0x800)
				*p++ = 0xc0 | c >> 6, *p++ = 0x80 | (c & 0x3f);
			else
				*p++ = 0xe0 | (c >> 12 & 0xf), *p++ = 0x80 | (c >> 6 & 0x3f), *p++ = 0x80 | (c & 0x3f);
			if (c > ' ')
				end = p;
		}
		*end = 0;
	}
	return at[3];
}

// keep writes what is and was on the first console into /start, until the system has a log of its own: what an
// initramfs says is nowhere else.
static void keep(void) {
	static char a[200][1504], b[200][1504];
	char (*old)[1504] = a, (*new)[1504] = b;
	int tty = open("/dev/tty1", O_RDWR | O_NOCTTY | O_NONBLOCK | O_CLOEXEC), vcsa = open("/dev/vcsa1", O_RDONLY | O_CLOEXEC);
	int vcsu = open("/dev/vcsu1", O_RDONLY | O_CLOEXEC), last = 0;
	long left = 0; // bytes of the lines that left; what is on the screen now comes after them
	FILE *f = fopen("/start", "we");
	if (vcsu < 0 || !f)
		return;
	for (int end = 0; !end;) {
		struct pollfd p = {vcsu, POLLPRI};
		poll(&p, 1, 1000);
		usleep(40000);
		end = uptime() > 300 || left > KEEP || !access("/proc/1/root" JOURNAL, F_OK) || !access("/proc/1/root/var/log/syslog", F_OK);
		int line = read_text(vcsu, vcsa, tty, new), gone = 0;
		for (int i = 0; gone < last && i < last - gone;) // how far it went up
			if (i <= line && !strcmp(old[gone + i], new[i]))
				i++;
			else
				gone++, i = 0;
		fseek(f, left, SEEK_SET);
		for (int i = 0; i < gone; i++)
			fprintf(f, "%s\n", old[i]);
		if (gone == last && strncmp(old[last], new[0], strlen(old[last])))
			fprintf(f, "%s\n", old[last]);
		left = ftell(f);
		for (int i = 0; i <= line; i++)
			fprintf(f, "%s\n", new[i]);
		fflush(f);
		ftruncate(fileno(f), ftell(f));
		char (*t)[1504] = old;
		old = new, new = t, last = line;
	}
}

// messages prints what the system has said since its start: what keep has, then its journal, which has the
// kernel, too. A system without one has the buffer of the kernel, and maybe a log.
static int messages(void) {
	static char b[1 << 20];
	int n, start = open("/start", O_RDONLY | O_CLOEXEC), status = 1;
	if ((n = read(start, b, sizeof b)) > 0) {
		dprintf(1, "== On its screen, before it had a log ==\n");
		send_all(1, (uint8_t *)b, n);
		dprintf(1, "\n== Its log ==\n");
	}
	setns(open("/proc/1/ns/mnt", O_RDONLY | O_CLOEXEC), CLONE_NEWNS);
	chdir("/");
	pid_t child = access(JOURNAL, F_OK) ? -1 : fork(); // the installer of Proxmox VE has journalctl and no journal
	if (!child) {
		clearenv();
		setenv("PATH", "/run/current-system/sw/bin:/usr/bin:/bin", 1); // the first one is NixOS
		dup2(open("/dev/null", O_WRONLY), 2);
		execlp("journalctl", "journalctl", "-b", "-q", "--no-pager", "-n", "30000", (char *)0);
		_exit(1);
	}
	if (child > 0)
		waitpid(child, &status, 0);
	if (!status)
		return 0;
	n = klogctl(3 /* read all */, b, sizeof b);
	for (char *p = b, *end; p < b + n; p = end) {
		end = memchr(p, '\n', b + n - p);
		end = end ? end + 1 : b + n;
		char *text = *p == '<' ? memchr(p, '>', end - p) : 0; // <6> is how important it is
		text = text ? text + 1 : p;
		send_all(1, (uint8_t *)text, end - text);
	}
	FILE *log = fopen("/var/log/syslog", "r"); // of the Debian installer
	if (!log)
		log = fopen("/var/log/messages", "r"); // of Alpine
	while (log && fgets(b, sizeof b, log))
		if (!strstr(b, " kernel: ["))
			send_all(1, (uint8_t *)b, strlen(b));
	return 0;
}

int main(int argc, char **argv, char **envp) {
	if (getpid() != 1) {
		unconfined(argv, envp);
		if (argc > 2 && !strcmp(argv[2], "watch")) {
			char *how = getenv("PXECHAMP");
			if (how)
				watch(how);
			return 0;
		}
		if (argc > 2 && !strcmp(argv[2], "messages"))
			return messages();
		if (argc > 2 && !strcmp(argv[2], "file"))
			return file();
		int login = argv[0][0] == '-';
		argv[0][0] = '@';
		looking = argc > 2 && !strcmp(argv[2], "looking");
		if (login || argc < 3 || looking || !strcmp(argv[2], "stream"))
			return stream();
		return strcmp(argv[2], "restart") ? shell(argv[2]) : restart(); // dropbear: sh -c COMMAND
	}
	static char config[CONFIG + 1];
	int self = open(argv[0], O_RDONLY | O_CLOEXEC);
	lseek(self, -CONFIG, SEEK_END);
	read(self, config, CONFIG);
	unlink("/init"); // our program
	rename("/pxechamp-init", "/init"); // that of the image, see screenArchive in linuxscreen.go
	unlink("/pxechamp");
	pid_t child = fork();
	if (!child) {
		while (open("/", O_RDONLY) < 2) // the kernel leaves 0 to 2 free without a /dev/console
			;
		char *ip = strtok(config, " "), *port = strtok(0, " "), *seconds = strtok(0, " "), *token = strtok(0, " "), *sizes = strtok(0, " ");
		char *mac = strtok(0, " "), *address = strtok(0, " "), *gateway = strtok(0, " "), *lease = strtok(0, " ");
		// a second fork: init is its parent and has no child it does not know
		if (sizes && !own_root(self, sizes) && !fork()) {
			setsid();
			argv[0][0] = '@'; // systemd leaves such processes alone, when it changes to the real root and at the end
			// but not one that has ended and that nobody has asked for: it has no name, and systemd waits for it
			// for minutes at the end. So the kernel clears them away
			signal(SIGCHLD, SIG_IGN);
			if (lease && !fork()) {
				prctl(PR_SET_PDEATHSIG, SIGKILL);
				network(ip, mac, address, gateway, atoi(lease));
				_exit(0);
			}
			if (!fork()) {
				prctl(PR_SET_PDEATHSIG, SIGKILL);
				monitor();
			}
			if (!fork()) {
				prctl(PR_SET_PDEATHSIG, SIGKILL);
				keep();
				_exit(0);
			}
			char how[128];
			snprintf(how, sizeof how, "%s %s %s %s", ip, port, seconds, token);
			watch(how);
		}
		_exit(0);
	}
	waitpid(child, 0, 0);
	argv[0] = "/init";
	execve(argv[0], argv, envp);
	return 1;
}
