// The picture of a graphical screen (F140): reads what the graphics card shows, without becoming its
// master and without changing anything, and sends the tiles that changed. Mouse and keys go in by uinput.
#define _GNU_SOURCE
#include <drm/drm.h>
#include <drm/drm_fourcc.h>
#include <fcntl.h>
#include <linux/dma-buf.h>
#include <linux/fb.h>
#include <linux/uinput.h>
#include <poll.h>
#include <sched.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/prctl.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/sysmacros.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>
#include "picture.h"

#define TILE 64
#define PHOTO 1024 // bytes of pack() from which on a tile may be a photo
#define MAXPIXELS (3840 * 2160) // PXEChamp takes no more (picture.go)

#ifdef TEST_EGL // everything goes through egl.c: a VM has no packed pictures
#define PACKED(f) (f.width > 256) // not the cursor
#else
#define PACKED(f) (f.flags & DRM_MODE_FB_MODIFIERS && f.modifier[0] != DRM_FORMAT_MOD_LINEAR && f.modifier[0] != DRM_FORMAT_MOD_INVALID)
#endif

enum { PRIMARY = 1, CURSOR }; // the property "type" of a plane

struct image { // a buffer as it lies in memory; x, y: where it is on the screen
	uint8_t *map;
	size_t size, start;
	uint32_t format, pitch, sx, sy, w, h;
	int x, y;
};

static struct image screen, cursor;
int still; // pictures in a row without a change
static char problem[64];

static void release(struct image *i) {
	if (i->map)
		munmap(i->map, i->size);
	memset(i, 0, sizeof *i);
}

static uint64_t prop(int card, uint32_t plane, const char *name, uint64_t none) {
	uint32_t ids[64] = {0};
	uint64_t values[64];
	struct drm_mode_obj_get_properties o = {(uintptr_t)ids, (uintptr_t)values, 64, plane, DRM_MODE_OBJECT_PLANE};
	ioctl(card, DRM_IOCTL_MODE_OBJ_GETPROPERTIES, &o); // when one fails (pointer of virtio_gpu, Ubuntu 26.10), those before it are there
	for (uint32_t i = 0; i < 64 && ids[i]; i++) {
		struct drm_mode_get_property p = {.prop_id = ids[i]};
		if (!ioctl(card, DRM_IOCTL_MODE_GETPROPERTY, &p) && !strcmp(p.name, name))
			return values[i];
	}
	return none;
}

// egl.c, built by build.sh
__asm__(".section .rodata\n.global helper, helper_end\nhelper: .incbin \"pxechamp-egl\"\nhelper_end:\n.previous");
extern const uint8_t helper[], helper_end[];
static int egl = -1, pixels = -1, egl_card, egl_broken;
static pid_t egl_pid;

void close_egl(void) {
	if (egl >= 0) {
		if (!waitpid(egl_pid, 0, WNOHANG)) // else it has ended, and its number may be that of another one
			kill(egl_pid, SIGKILL), waitpid(egl_pid, 0, 0);
		close(egl), close(pixels);
	}
	egl = pixels = -1, egl_broken = 0;
}

// open_egl starts the helper in the system as it is now: there is its libEGL.
static void open_egl(int card) {
	int s[2], program = syscall(SYS_memfd_create, "pxechamp-egl", 1 /* close on exec */);
	pixels = syscall(SYS_memfd_create, "pixels", 1);
	write(program, helper, helper_end - helper);
	socketpair(AF_UNIX, SOCK_SEQPACKET | SOCK_CLOEXEC, 0, s);
	egl_card = card;
	if (!(egl_pid = fork())) {
		char name[32], *argv[] = {"@pxechamp-egl", name, 0}, *env[] = {"PATH=/usr/bin:/bin", "MESA_SHADER_CACHE_DISABLE=true", 0};
		snprintf(name, sizeof name, "/dev/dri/card%d", card);
		prctl(PR_SET_PDEATHSIG, SIGKILL), signal(SIGCHLD, SIG_DFL);
		int null = open("/dev/null", O_RDWR), high = fcntl(s[1], F_DUPFD, 10), shared = fcntl(pixels, F_DUPFD, 10), self = fcntl(program, F_DUPFD_CLOEXEC, 10);
		for (int fd = 0; fd < 3; fd++) // 1 is the way to PXEChamp
			dup2(null, fd);
		if (setns(open("/proc/1/ns/mnt", O_RDONLY | O_CLOEXEC), CLONE_NEWNS) || chdir("/"))
			_exit(1);
		dup2(high, 3), dup2(shared, 4);
		for (int fd = 5; fd < 64; fd++)
			if (fd != self)
				close(fd);
		syscall(SYS_execveat, self, "", argv, env, AT_EMPTY_PATH);
		_exit(1);
	}
	close(s[1]), close(program);
	egl = s[0];
}

// unpack has the helper write what is in the buffer f into plain memory.
static void *unpack(int card, int number, const struct drm_mode_fb_cmd2 *f, size_t size) {
	struct packed b = {.w = f->width, .h = f->height, .format = f->pixel_format, .modifier = f->modifier[0]};
	int fd[4], bad = 1, first = egl < 0;
	if (egl_broken && time(0) - egl_broken < 20) // the system may still be starting
		return MAP_FAILED;
	if (first || egl_card != number)
		close_egl(), open_egl(number);
	for (; b.planes < 4 && f->handles[b.planes]; b.planes++) {
		struct drm_prime_handle h = {f->handles[b.planes], O_CLOEXEC, -1};
		ioctl(card, DRM_IOCTL_PRIME_HANDLE_TO_FD, &h);
		fd[b.planes] = h.fd, b.pitch[b.planes] = f->pitches[b.planes], b.offset[b.planes] = f->offsets[b.planes];
	}
	union {
		struct cmsghdr head;
		char room[CMSG_SPACE(sizeof fd)];
	} fds = {.head = {CMSG_LEN(b.planes * sizeof(int)), .cmsg_level = SOL_SOCKET, .cmsg_type = SCM_RIGHTS}};
	memcpy(CMSG_DATA(&fds.head), fd, b.planes * sizeof(int));
	struct iovec data = {&b, sizeof b};
	struct msghdr m = {.msg_iov = &data, .msg_iovlen = 1, .msg_control = &fds, .msg_controllen = CMSG_SPACE(b.planes * sizeof(int))};
	struct pollfd p = {egl, POLLIN};
	void *map = MAP_FAILED;
	if (!ftruncate(pixels, size) && sendmsg(egl, &m, MSG_NOSIGNAL) > 0 && poll(&p, 1, first ? 15000 : 3000) > 0 && read(egl, &bad, sizeof bad) == sizeof bad && !bad)
		map = mmap(0, size, PROT_READ, MAP_SHARED, pixels, 0);
	for (uint32_t i = 0; i < b.planes; i++)
		close(fd[i]);
	if (map == MAP_FAILED)
		close_egl(), egl_broken = time(0);
	return map;
}

// map_fb maps the framebuffer fb. The handle is only for root or the master.
static int map_fb(int card, int number, uint32_t fb, struct image *i) {
	struct drm_mode_fb_cmd2 f = {.fb_id = fb};
	if (ioctl(card, DRM_IOCTL_MODE_GETFB2, &f)) {
		struct drm_mode_fb_cmd old = {.fb_id = fb}; // before Linux 5.7
		if (ioctl(card, DRM_IOCTL_MODE_GETFB, &old))
			return -1;
		f.width = old.width, f.height = old.height, f.pitches[0] = old.pitch, f.handles[0] = old.handle;
		f.pixel_format = old.bpp == 16 ? DRM_FORMAT_RGB565 : old.depth == 30 ? DRM_FORMAT_XRGB2101010 : DRM_FORMAT_XRGB8888;
	}
	if (!f.handles[0])
		return -1;
	i->format = f.pixel_format, i->pitch = f.pitches[0], i->start = f.offsets[0], i->w = f.width, i->h = f.height;
	i->size = f.offsets[0] + (size_t)f.pitches[0] * f.height;
	void *m = MAP_FAILED;
	if (PACKED(f) && (uint64_t)f.width * f.height <= MAXPIXELS) {
		size_t size = (size_t)f.width * f.height * 4;
		if ((m = unpack(card, number, &f, size)) == MAP_FAILED)
			snprintf(problem, sizeof problem, "packed by the graphics card, and no libEGL to unpack it");
		else
			i->format = DRM_FORMAT_XBGR8888, i->pitch = f.width * 4, i->start = 0, i->size = size;
	} else if (!PACKED(f)) {
		struct drm_prime_handle h = {f.handles[0], O_CLOEXEC, -1};
		struct dma_buf_sync sync = {DMA_BUF_SYNC_START | DMA_BUF_SYNC_READ};
		if (!ioctl(card, DRM_IOCTL_PRIME_HANDLE_TO_FD, &h)) {
			ioctl(h.fd, DMA_BUF_IOCTL_SYNC, &sync);
			m = mmap(0, i->size, PROT_READ, MAP_SHARED, h.fd, 0);
			sync.flags = DMA_BUF_SYNC_END | DMA_BUF_SYNC_READ;
			ioctl(h.fd, DMA_BUF_IOCTL_SYNC, &sync);
			close(h.fd);
		}
		struct drm_mode_map_dumb d = {.handle = f.handles[0]};
		if (m == MAP_FAILED && !ioctl(card, DRM_IOCTL_MODE_MAP_DUMB, &d))
			m = mmap(0, i->size, PROT_READ, MAP_SHARED, card, d.offset);
		if (m == MAP_FAILED)
			snprintf(problem, sizeof problem, "%.4s, no way to map it", (char *)&f.pixel_format);
	}
	for (int k = 0; k < 4; k++) { // the same one can be there twice
		struct drm_gem_close c = {f.handles[k]};
		if (c.handle)
			ioctl(card, DRM_IOCTL_GEM_CLOSE, &c);
	}
	i->map = m == MAP_FAILED ? 0 : m;
	return i->map ? 0 : -1;
}

// find_drm maps what the first active card shows. The card is open only for that moment: who has it
// open last, brings back the text console on closing.
static int find_drm(void) {
	for (int n = 0; n < 8; n++) {
		char name[32];
		snprintf(name, sizeof name, "/dev/dri/card%d", n);
		int card = open(name, O_RDWR | O_CLOEXEC);
		if (card < 0)
			continue;
		ioctl(card, DRM_IOCTL_DROP_MASTER, 0); // the first one to open it is the master
		struct drm_set_client_cap caps[] = {{DRM_CLIENT_CAP_UNIVERSAL_PLANES, 1}, {DRM_CLIENT_CAP_ATOMIC, 1}, {DRM_CLIENT_CAP_CURSOR_PLANE_HOTSPOT, 1}};
		for (int i = 0; i < 3; i++)
			ioctl(card, DRM_IOCTL_SET_CLIENT_CAP, &caps[i]);
		uint32_t planes[64], crtc = 0;
		struct drm_mode_get_plane_res r = {(uintptr_t)planes, 64};
		if (ioctl(card, DRM_IOCTL_MODE_GETPLANERESOURCES, &r) || r.count_planes > 64)
			r.count_planes = 0;
		for (uint32_t want = PRIMARY; want <= CURSOR; want++)
			for (uint32_t i = 0; i < r.count_planes; i++) {
				struct drm_mode_get_plane p = {.plane_id = planes[i]};
				struct image *to = want == PRIMARY ? &screen : &cursor;
				if (to->map || ioctl(card, DRM_IOCTL_MODE_GETPLANE, &p) || !p.fb_id || !p.crtc_id || (crtc && p.crtc_id != crtc) ||
					prop(card, p.plane_id, "type", 0) != want || map_fb(card, n, p.fb_id, to))
					continue;
				crtc = p.crtc_id;
				to->x = (int)prop(card, p.plane_id, "CRTC_X", 0), to->y = (int)prop(card, p.plane_id, "CRTC_Y", 0);
				uint32_t sx = prop(card, p.plane_id, "SRC_X", 0) >> 16, sy = prop(card, p.plane_id, "SRC_Y", 0) >> 16;
				uint32_t w = prop(card, p.plane_id, "SRC_W", 0) >> 16, h = prop(card, p.plane_id, "SRC_H", 0) >> 16;
				if (w && h && sx + w <= to->w && sy + h <= to->h)
					to->sx = sx, to->sy = sy, to->w = w, to->h = h;
			}
		close(card);
		if (screen.map)
			return 0;
	}
	return -1;
}

static int find_fb0(void) {
	struct fb_var_screeninfo v;
	struct fb_fix_screeninfo f;
	int fb = open("/dev/fb0", O_RDONLY | O_CLOEXEC);
	if (fb < 0)
		return -1;
	if (!ioctl(fb, FBIOGET_VSCREENINFO, &v) && !ioctl(fb, FBIOGET_FSCREENINFO, &f)) {
		screen = (struct image){.size = f.smem_len, .pitch = f.line_length, .w = v.xres, .h = v.yres, .sx = v.xoffset, .sy = v.yoffset};
		screen.format = v.bits_per_pixel == 16 ? DRM_FORMAT_RGB565 : v.bits_per_pixel == 24 ? DRM_FORMAT_RGB888 :
			v.bits_per_pixel != 32 ? 0 : v.red.offset ? DRM_FORMAT_XRGB8888 : DRM_FORMAT_XBGR8888;
		screen.map = mmap(0, screen.size, PROT_READ, MAP_SHARED, fb, 0);
		if (screen.map == MAP_FAILED || (size_t)screen.pitch * (screen.sy + screen.h) > screen.size)
			screen.map = 0;
	}
	close(fb);
	return screen.map ? 0 : -1;
}

// row reads n pixels of line y as 0xAARRGGBB. -1: a format it does not know.
__attribute__((optimize("O3"))) static int row(const struct image *i, uint32_t y, uint32_t *restrict to, uint32_t n) {
	const uint8_t *line = i->map + i->start + (size_t)i->pitch * (i->sy + y);
	const uint32_t *p = (const uint32_t *)line + i->sx;
	switch (i->format) {
	case DRM_FORMAT_XRGB8888:
	case DRM_FORMAT_ARGB8888:
		memcpy(to, p, n * 4);
		return 0;
	case DRM_FORMAT_XBGR8888:
	case DRM_FORMAT_ABGR8888:
		for (uint32_t x = 0; x < n; x++)
			to[x] = (p[x] & 0xff00ff00) | (p[x] >> 16 & 0xff) | (p[x] & 0xff) << 16;
		return 0;
	case DRM_FORMAT_XRGB2101010:
	case DRM_FORMAT_ARGB2101010:
		for (uint32_t x = 0; x < n; x++)
			to[x] = (p[x] >> 6 & 0xff0000) | (p[x] >> 4 & 0xff00) | (p[x] >> 2 & 0xff);
		return 0;
	case DRM_FORMAT_XBGR2101010:
	case DRM_FORMAT_ABGR2101010:
		for (uint32_t x = 0; x < n; x++)
			to[x] = (p[x] << 14 & 0xff0000) | (p[x] >> 4 & 0xff00) | (p[x] >> 22 & 0xff);
		return 0;
	case DRM_FORMAT_BGRX8888: // KDE on bochs
	case DRM_FORMAT_BGRA8888:
		for (uint32_t x = 0; x < n; x++)
			to[x] = __builtin_bswap32(p[x]);
		return 0;
	case DRM_FORMAT_RGBX8888:
	case DRM_FORMAT_RGBA8888:
		for (uint32_t x = 0; x < n; x++)
			to[x] = p[x] >> 8 | p[x] << 24;
		return 0;
	case DRM_FORMAT_RGB565:
		for (uint32_t x = 0; x < n; x++) {
			uint32_t v = ((const uint16_t *)line)[i->sx + x];
			to[x] = (v & 0xf800) << 8 | (v & 0x7e0) << 5 | (v & 0x1f) << 3;
		}
		return 0;
	case DRM_FORMAT_RGB888:
		for (uint32_t x = 0; x < n; x++) {
			const uint8_t *b = line + (i->sx + x) * 3;
			to[x] = b[0] | b[1] << 8 | b[2] << 16;
		}
		return 0;
	}
	return -1;
}

// draw_cursor puts line y of the screen under the cursor; its colors are multiplied with alpha.
static void draw_cursor(uint32_t y, uint32_t *line) {
	uint32_t c[256];
	int cy = (int)y - cursor.y;
	if (!cursor.map || cy < 0 || cy >= (int)cursor.h || cursor.w > 256 || (cursor.format != DRM_FORMAT_ARGB8888 && cursor.format != DRM_FORMAT_XRGB8888)) // virtio_gpu says X and means A
		return;
	row(&cursor, cy, c, cursor.w);
	for (int x = 0; x < (int)cursor.w; x++) {
		int at = cursor.x + x;
		uint32_t a = 255 - (c[x] >> 24), under;
		if (at < 0 || at >= (int)screen.w || a == 255)
			continue;
		under = line[at];
		line[at] = c[x] + ((under & 0xff00ff) * a / 255 & 0xff00ff) + ((under >> 8 & 0xff) * a / 255 << 8);
	}
}

// pack writes w times h pixels, 0: they need more room than up to end (it writes 4 bytes more at most):
//   000nnnnn  n+1 pixels as those above          n = 31: the number follows, 2 bytes
//   01nnnnnn  n+1 pixels as the one before       n = 63: the same
//   10iiiiii  one of the last colors, by its hash
//   001ggggg  RRRRBBBB  a small step from the one before: green -16 to 15, red and blue -8 to 7 from that
//   11rrggbb  a tiny step, -2 to 1 each; 0, 0, 0 (0xea): a color follows, 3 bytes
static uint8_t *pack(const uint32_t *p, int w, int h, int stride, uint8_t *o, const uint8_t *end) {
	uint32_t seen[64] = {0}, last = 0;
	for (int n = 0, all = w * h, k; n < all; n += k) {
#define AT(i) (p[(i) / w * stride + (i) % w] & 0xffffff)
		if (o > end)
			return 0;
		uint32_t v = AT(n);
		int up = 0, same = 0;
		while (n >= w && n + up < all && up < 65535 && AT(n + up) == AT(n + up - w))
			up++;
		while (n + same < all && same < 65535 && AT(n + same) == last)
			same++;
		k = up > same ? up : same;
		if (k) {
			int most = up > same ? 31 : 63, code = up > same ? 0 : 0x40;
			if (k - 1 < most)
				*o++ = code | (k - 1);
			else
				*o++ = code | most, *o++ = k, *o++ = k >> 8;
			last = AT(n + k - 1);
			continue;
		}
		k = 1;
		int hash = (v * 0x9e3779b1u) >> 26;
		int8_t r = (v >> 16) - (last >> 16), g = (v >> 8) - (last >> 8), b = v - last;
		int8_t rg = r - g, bg = b - g;
		if (seen[hash] == v)
			*o++ = 0x80 | hash;
		else if (r >= -2 && r < 2 && g >= -2 && g < 2 && b >= -2 && b < 2)
			*o++ = 0xc0 | (r + 2) << 4 | (g + 2) << 2 | (b + 2);
		else if (g >= -16 && g < 16 && rg >= -8 && rg < 8 && bg >= -8 && bg < 8)
			*o++ = 0x20 | (g + 16), *o++ = (rg + 8) << 4 | (bg + 8);
		else
			*o++ = 0xea, *o++ = v >> 16, *o++ = v >> 8, *o++ = v;
		seen[hash] = last = v;
	}
	return o > end ? 0 : o;
}

__attribute__((optimize("O3"))) static uint64_t hash(const uint32_t *p, int w, int h, int stride) {
	uint64_t a = 1;
	for (int y = 0; y < h; y++)
		for (int x = 0; x < w; x += 2) // the buffer has room for one more
			a = (a ^ (p[y * stride + x] & 0xffffff) ^ (uint64_t)(p[y * stride + x + 1] & 0xffffff) << 32) * 0x9e3779b97f4a7c15u, a ^= a >> 29;
	return a;
}

static int complain(int s) {
	struct frame f = {'E', .cols = sizeof problem};
	return send_all(s, (void *)&f, sizeof f) || send_all(s, (void *)problem, sizeof problem);
}

// send_picture sends what changed since the last one. all: everything.
int send_picture(int s, int all) {
	static uint64_t *known;
	static uint32_t *lines, w, h;
	static uint8_t *out;
	int err = 0;
	memset(problem, 0, sizeof problem); // all of it is sent
	still++;
	if (find_drm() && (*problem || find_fb0())) {
		if (!*problem)
			strcpy(problem, "nothing to read");
		err = complain(s);
		goto done;
	}
	if ((uint64_t)screen.w * screen.h > MAXPIXELS) {
		snprintf(problem, sizeof problem, "%ux%u is too large", screen.w, screen.h);
		err = complain(s);
		goto done;
	}
	int stride = (screen.w + TILE - 1) / TILE * TILE + 2, across = (screen.w + TILE - 1) / TILE, down = (screen.h + TILE - 1) / TILE;
	if (w != screen.w || h != screen.h || !known) {
		w = screen.w, h = screen.h, all = 1;
		free(known), free(lines), free(out);
		known = calloc(across * down, 8), lines = calloc(stride * TILE, 4), out = malloc(sizeof(struct frame) + 4 + stride * TILE * 4);
		if (!known || !lines || !out) {
			free(known), known = 0;
			goto done;
		}
	}
	for (int ty = 0; ty < down && !err; ty++) {
		int high = h - ty * TILE < TILE ? h - ty * TILE : TILE;
		for (int y = 0; y < high; y++) {
			if (row(&screen, ty * TILE + y, lines + y * stride, w)) {
				snprintf(problem, sizeof problem, "format %.4s", (char *)&screen.format);
				err = complain(s);
				goto done;
			}
			draw_cursor(ty * TILE + y, lines + y * stride);
		}
		for (int tx = 0; tx < across && !err; tx++) {
			const uint32_t *p = lines + tx * TILE;
			uint64_t is = hash(p, TILE, high, stride), *was = &known[ty * across + tx];
			if (!all && is == *was)
				continue;
			*was = is, still = 0;
			struct frame f = {'P', .rows = 1, .cols = w, .lines = h, .x = tx, .y = ty};
			int wide = w - tx * TILE < TILE ? w - tx * TILE : TILE;
			uint8_t *body = out + sizeof f + 4, *end = pack(p, wide, high, stride, body, body + PHOTO);
			if (!end) { // maybe a photo: as JPEG when that is less than a quarter
				static uint8_t photo[1 << 15];
				int size = jpeg(p, wide, high, stride, photo) - photo;
				if (!(end = pack(p, wide, high, stride, body, body + 4 * size)))
					f.type = 'J', end = memcpy(body, photo, size) + size;
			}
			uint32_t n = end - body;
			memcpy(out, &f, sizeof f);
			memcpy(out + sizeof f, &n, 4);
			err = send_all(s, out, sizeof f + 4 + n);
		}
	}
	struct frame end = {'P', .cols = w, .lines = h};
	err = err || send_all(s, (void *)&end, sizeof end);
done:
	release(&screen);
	release(&cursor);
	return err;
}

static int mouse = -1, keyboard = -1;

static void emit(int fd, int type, int code, int value) {
	struct input_event e = {.type = type, .code = code, .value = value};
	write(fd, &e, sizeof e);
}

static int device(const char *name, int pointer) {
	struct uinput_setup s = {{BUS_VIRTUAL, 1, pointer + 1, 1}};
	int fd = open("/uinput", O_WRONLY | O_CLOEXEC); // opening it loads the module
	if (fd < 0)
		return -1;
	strcpy(s.name, name);
	ioctl(fd, UI_SET_EVBIT, EV_KEY);
	if (pointer) {
		ioctl(fd, UI_SET_EVBIT, EV_ABS);
		ioctl(fd, UI_SET_EVBIT, EV_REL);
		ioctl(fd, UI_SET_RELBIT, REL_WHEEL);
		for (int a = ABS_X; a <= ABS_Y; a++) {
			struct uinput_abs_setup abs = {a, {.maximum = 65535}};
			ioctl(fd, UI_ABS_SETUP, &abs);
		}
		for (int b = BTN_LEFT; b <= BTN_MIDDLE; b++)
			ioctl(fd, UI_SET_KEYBIT, b);
	} else
		for (int k = 1; k < 248; k++)
			ioctl(fd, UI_SET_KEYBIT, k);
	if (ioctl(fd, UI_DEV_SETUP, &s) || ioctl(fd, UI_DEV_CREATE)) {
		close(fd);
		return -1;
	}
	return fd;
}

// open_input makes the mouse and the keyboard. -1: this Linux has no uinput.
int open_input(void) {
	if (mouse < 0) {
		mknod("/uinput", S_IFCHR | 0600, makedev(10, 223));
		mouse = device("PXEChamp mouse", 1);
		keyboard = device("PXEChamp keyboard", 0);
	}
	return keyboard < 0 ? -1 : 0;
}

// close_input takes them away, and with them every key that is still down.
void close_input(void) {
	close(mouse), close(keyboard);
	mouse = keyboard = -1;
}

// input: k key down, p x y, b button down (0 left, 1 right, 2 middle), w steps
void input(int what, uint16_t a, uint16_t b) {
	int fd = what == 'k' ? keyboard : mouse;
	if (fd < 0)
		return;
	if (what == 'k' && a < 248)
		emit(fd, EV_KEY, a, b), usleep(1000); // a pasted text: the system has room for 64 events
	else if (what == 'p')
		emit(fd, EV_ABS, ABS_X, a), emit(fd, EV_ABS, ABS_Y, b);
	else if (what == 'b' && a < 3)
		emit(fd, EV_KEY, BTN_LEFT + a, b);
	else if (what == 'w')
		emit(fd, EV_REL, REL_WHEEL, (int16_t)a);
	emit(fd, EV_SYN, SYN_REPORT, 0);
}
