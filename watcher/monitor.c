// A monitor where there is none (F163): a server has none often, and then its graphics card draws nothing.
// The kernel can be told that a connector is in use, before a desktop looks for one.
#include <dirent.h>
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <unistd.h>
#include "picture.h"

// what the monitor says about itself: 1024x768, 60 Hz. Without it DisplayPort gets 640x480
static const uint8_t edid[128] = {
	0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00, 0x43, 0x05, 0x01, 0x00, 0x01, 0x00, 0x00, 0x00,
	0x00, 0x24, 0x01, 0x04, 0xa5, 0x22, 0x1a, 0x78, 0x02, 0xee, 0x91, 0xa3, 0x54, 0x4c, 0x99, 0x26,
	0x0f, 0x50, 0x54, 0x21, 0x08, 0x00, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x64, 0x19, 0x00, 0x40, 0x41, 0x00, 0x26, 0x30, 0x18, 0x88,
	0x36, 0x00, 0x54, 0xff, 0x10, 0x00, 0x00, 0x18, 0x00, 0x00, 0x00, 0xfc, 0x00, 0x50, 0x58, 0x45,
	0x43, 0x68, 0x61, 0x6d, 0x70, 0x0a, 0x20, 0x20, 0x20, 0x20, 0x00, 0x00, 0x00, 0x10, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10,
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xaa,
};

static int put(const char *directory, const char *connector, const char *file, const void *data, size_t size) {
	char path[400];
	snprintf(path, sizeof path, "%s/%s/%s", directory, connector, file);
	int f = open(path, O_WRONLY | O_CLOEXEC);
	int ok = f >= 0 && write(f, data, size) == (ssize_t)size;
	close(f);
	return ok;
}

// set pretends a monitor at the connector, or stops that. debugfs is closed with Secure Boot: it goes
// without, only with fewer modes. trigger_hotplug is for amdgpu, the others notice it by themselves.
static int set(const char *connector, int on) {
	char debug[40];
	int card = 0, name = 0;
	sscanf(connector, "card%d-%n", &card, &name);
	snprintf(debug, sizeof debug, "/debug/dri/%d", card);
	if (on)
		put(debug, connector + name, "edid_override", edid, sizeof edid);
	else
		put(debug, connector + name, "edid_override", "reset", 5);
	int ok = put("/sys/class/drm", connector, "status", on ? "on" : "detect", on ? 2 : 6);
	put(debug, connector + name, "trigger_hotplug", "1", 1);
	return ok;
}

// rank: which connector to take, the lowest is best. DisplayPort without a monitor is picky.
static int rank(const char *connector) {
	static const char *kinds[] = {"-HDMI", "-DVI", "-VGA", "-Virtual", "-DP"};
	int i = 0;
	while (i < 5 && !strstr(connector, kinds[i]))
		i++;
	return i;
}

void monitor(void) {
	char ours[64] = "";
	mkdir("/sys", 0755), mkdir("/debug", 0700);
	mount("sys", "/sys", "sysfs", 0, 0), mount("debug", "/debug", "debugfs", 0, 0);
	for (int calm = 0, real = 0;; usleep(real || *ours ? 1000000 : 250000)) {
		char best[64] = "";
		int there = 0;
		real = 0;
		DIR *d = opendir("/sys/class/drm");
		for (struct dirent *e; d && (e = readdir(d));) {
			char path[300], state[16] = "";
			snprintf(path, sizeof path, "/sys/class/drm/%s/status", e->d_name);
			int f = open(path, O_RDONLY | O_CLOEXEC);
			if (f < 0)
				continue;
			read(f, state, sizeof state - 1);
			close(f);
			if (!strcmp(e->d_name, ours))
				there = 1;
			else if (strstr(e->d_name, "Writeback"))
				;
			else if (strncmp(state, "disconnected", 12)) // unknown: maybe there is one
				real = 1;
			else if (strlen(e->d_name) < sizeof best && (!*best || rank(e->d_name) < rank(best)))
				strcpy(best, e->d_name);
		}
		if (d)
			closedir(d);
		if (*ours && (real || !there)) { // one was plugged in, or another driver took over
			if (there)
				set(ours, 0);
			*ours = calm = 0;
		} else if (!*ours && !real && *best && ++calm > 3) { // the driver had a second to look; X of Proxmox VE looks after three
			if (set(best, 1))
				strcpy(ours, best);
			calm = 0;
		} else if (real || !*best)
			calm = 0;
	}
}
