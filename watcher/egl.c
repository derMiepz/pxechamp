// Unpacks the picture of a graphics card (F161). Cards keep it in tiles and compressed, and only their
// driver knows how. A graphical system has that driver: Mesa, behind libEGL. This helper is part of our
// program (picture.c), which starts it in the running system when it meets such a picture. It gets the
// buffer, lets the card draw it into a plain one and writes the pixels into memory that both share.
//
// Called with the card (/dev/dri/card0), 3: a socket for struct packed, 4: the shared memory.
#define _GNU_SOURCE
#include <dlfcn.h>
#include <drm/drm.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/syscall.h>
#include <unistd.h>
#include "picture.h"

// the few names of EGL and GLES that it needs, so that it builds without their headers
typedef void *P;
typedef int32_t I;
typedef uint32_t U;
enum { EGL_NONE = 0x3038, EGL_WIDTH = 0x3057, EGL_HEIGHT = 0x3056, EGL_ES_API = 0x30A0, EGL_CLIENT_VERSION = 0x3098, EGL_PLATFORM_DEVICE = 0x313F,
	EGL_DRM_DEVICE_FILE = 0x3233, EGL_LINUX_DMA_BUF = 0x3270, EGL_LINUX_DRM_FOURCC = 0x3271, GL_TEXTURE_2D = 0x0DE1, GL_TEXTURE_EXTERNAL = 0x8D65, GL_RGBA = 0x1908,
	GL_UNSIGNED_BYTE = 0x1401, GL_FRAMEBUFFER = 0x8D40, GL_COLOR_ATTACHMENT0 = 0x8CE0, GL_MIN_FILTER = 0x2801, GL_MAG_FILTER = 0x2800, GL_NEAREST = 0x2600,
	GL_VERTEX_SHADER = 0x8B31, GL_FRAGMENT_SHADER = 0x8B30, GL_FLOAT = 0x1406, GL_TRIANGLE_STRIP = 5 };
#define FUNCTIONS(F) \
	F(P, eglGetPlatformDisplayEXT, (U, P, const I *)) F(U, eglInitialize, (P, I *, I *)) F(U, eglBindAPI, (U)) F(P, eglCreateContext, (P, P, P, const I *)) \
	F(U, eglMakeCurrent, (P, P, P, P)) F(U, eglQueryDevicesEXT, (I, P *, I *)) F(const char *, eglQueryDeviceStringEXT, (P, I)) \
	F(P, eglCreateImageKHR, (P, P, U, P, const I *)) F(U, eglDestroyImageKHR, (P, P)) F(void, glEGLImageTargetTexture2DOES, (U, P)) \
	F(void, glGenTextures, (I, U *)) F(void, glBindTexture, (U, U)) F(void, glDeleteTextures, (I, const U *)) F(void, glTexParameteri, (U, U, I)) \
	F(void, glTexImage2D, (U, I, I, I, I, I, U, U, const void *)) F(void, glGenFramebuffers, (I, U *)) F(void, glBindFramebuffer, (U, U)) \
	F(void, glFramebufferTexture2D, (U, U, U, U, I)) F(void, glViewport, (I, I, I, I)) F(U, glCreateShader, (U)) F(void, glCompileShader, (U)) \
	F(void, glShaderSource, (U, I, const char *const *, const I *)) F(U, glCreateProgram, (void)) F(void, glAttachShader, (U, U)) F(void, glLinkProgram, (U)) \
	F(void, glUseProgram, (U)) F(void, glBindAttribLocation, (U, U, const char *)) F(void, glVertexAttribPointer, (U, I, U, uint8_t, I, const void *)) \
	F(void, glEnableVertexAttribArray, (U)) F(void, glDrawArrays, (U, I, I)) F(void, glReadPixels, (I, I, I, I, U, U, void *)) F(U, glGetError, (void))
#define DECLARE(type, name, args) static type(*name) args;
FUNCTIONS(DECLARE)

// Mesa opens the card with these, as they are in the program itself. Who opens it while no desktop runs
// becomes its master, and the desktop that starts then gets "busy": so give that back at once.
int open64(const char *path, int flags, ...) {
	va_list more;
	va_start(more, flags);
	int fd = syscall(SYS_openat, AT_FDCWD, path, flags, va_arg(more, int));
	va_end(more);
	if (fd >= 0 && !strncmp(path, "/dev/dri/card", 13))
		ioctl(fd, DRM_IOCTL_DROP_MASTER, 0);
	return fd;
}
int open(const char *path, int flags, ...) __attribute__((alias("open64")));

static P start(const char *card) {
	static const I args[] = {EGL_CLIENT_VERSION, 2, EGL_NONE};
	P egl = dlopen("libEGL.so.1", RTLD_NOW), gl = dlopen("libGLESv2.so.2", RTLD_NOW), devices[16], display = 0, context;
	I n = 0;
	if (!egl || !gl)
		return 0;
	P (*get)(const char *) = (P(*)(const char *))dlsym(egl, "eglGetProcAddress");
#define LOAD(type, name, args) \
	if (!(name = dlsym(egl, #name)) && !(name = dlsym(gl, #name)) && !(name = get(#name))) \
		return 0;
	FUNCTIONS(LOAD)
	eglQueryDevicesEXT(16, devices, &n);
	for (int i = 0; i < n && !display; i++) {
		const char *file = eglQueryDeviceStringEXT(devices[i], EGL_DRM_DEVICE_FILE);
		if (file && !strcmp(file, card))
			display = eglGetPlatformDisplayEXT(EGL_PLATFORM_DEVICE, devices[i], 0);
	}
	if (!display || !eglInitialize(display, 0, 0) || !eglBindAPI(EGL_ES_API) || !(context = eglCreateContext(display, 0, 0, args)) || !eglMakeCurrent(display, 0, 0, context))
		return 0;
	return display;
}

static U shader(U kind, const char *text) {
	U s = glCreateShader(kind);
	glShaderSource(s, 1, &text, 0);
	glCompileShader(s);
	return s;
}

// texture makes one that is read or drawn pixel by pixel.
static U texture(U kind) {
	U t;
	glGenTextures(1, &t);
	glBindTexture(kind, t);
	glTexParameteri(kind, GL_MIN_FILTER, GL_NEAREST);
	glTexParameteri(kind, GL_MAG_FILTER, GL_NEAREST);
	return t;
}

// setup draws from now on over the whole of a texture, what is bound as external.
static void setup(void) {
	static const float corners[] = {-1, -1, 1, -1, -1, 1, 1, 1};
	U p = glCreateProgram(), f;
	glAttachShader(p, shader(GL_VERTEX_SHADER, "attribute vec2 p; varying vec2 t; void main() { t = p * 0.5 + 0.5; gl_Position = vec4(p, 0.0, 1.0); }"));
	glAttachShader(p, shader(GL_FRAGMENT_SHADER, "#extension GL_OES_EGL_image_external : require\n"
		"precision highp float; varying vec2 t; uniform samplerExternalOES s; void main() { gl_FragColor = vec4(texture2D(s, t).rgb, 1.0); }"));
	glBindAttribLocation(p, 0, "p");
	glLinkProgram(p);
	glUseProgram(p);
	glVertexAttribPointer(0, 2, GL_FLOAT, 0, 0, corners);
	glEnableVertexAttribArray(0);
	glGenFramebuffers(1, &f);
	glBindFramebuffer(GL_FRAMEBUFFER, f);
}

// unpack writes the pixels of b, R G B A from the top, to out.
static int unpack(P display, const struct packed *b, const int *fd, void *out) {
	static const I plane[4] = {0x3272, 0x3275, 0x3278, 0x3440}, modifier[4] = {0x3443, 0x3445, 0x3447, 0x3449}; // PLANEn_FD, _OFFSET, _PITCH; _MODIFIER_LO, _HI
	static U plain, w, h;
	I a[64] = {EGL_WIDTH, b->w, EGL_HEIGHT, b->h, EGL_LINUX_DRM_FOURCC, b->format}, n = 6;
	for (U i = 0; i < b->planes; i++) {
		I more[] = {plane[i], fd[i], plane[i] + 1, b->offset[i], plane[i] + 2, b->pitch[i], modifier[i], (I)b->modifier, modifier[i] + 1, (I)(b->modifier >> 32)};
		memcpy(a + n, more, sizeof more);
		n += 10;
	}
	a[n] = EGL_NONE;
	P image = eglCreateImageKHR(display, 0, EGL_LINUX_DMA_BUF, 0, a);
	if (!image)
		return -1;
	if (w != b->w || h != b->h) {
		glDeleteTextures(1, &plain);
		plain = texture(GL_TEXTURE_2D);
		w = b->w, h = b->h;
		glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, 0);
		glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, plain, 0);
		glViewport(0, 0, w, h);
	}
	U from = texture(GL_TEXTURE_EXTERNAL);
	glEGLImageTargetTexture2DOES(GL_TEXTURE_EXTERNAL, image);
	glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
	glReadPixels(0, 0, w, h, GL_RGBA, GL_UNSIGNED_BYTE, out);
	glDeleteTextures(1, &from);
	eglDestroyImageKHR(display, image);
	return glGetError() ? -1 : 0;
}

int main(int argc, char **argv) {
	P display = argc == 2 ? start(argv[1]) : 0;
	if (!display)
		return 1;
	setup();
	for (;;) {
		struct packed b;
		union {
			struct cmsghdr head;
			char room[CMSG_SPACE(4 * sizeof(int))];
		} fds;
		struct iovec data = {&b, sizeof b};
		struct msghdr m = {.msg_iov = &data, .msg_iovlen = 1, .msg_control = &fds, .msg_controllen = sizeof fds};
		int fd[4];
		if (recvmsg(3, &m, MSG_CMSG_CLOEXEC) != sizeof b || !CMSG_FIRSTHDR(&m) || b.planes > 4)
			return 0;
		memcpy(fd, CMSG_DATA(CMSG_FIRSTHDR(&m)), b.planes * sizeof(int));
		size_t size = (size_t)b.w * b.h * 4;
		void *out = mmap(0, size, PROT_READ | PROT_WRITE, MAP_SHARED, 4, 0);
		int bad = out == MAP_FAILED || unpack(display, &b, fd, out);
		if (out != MAP_FAILED)
			munmap(out, size);
		for (U i = 0; i < b.planes; i++)
			close(fd[i]);
		if (write(3, &bad, sizeof bad) != sizeof bad || bad)
			return 1;
	}
}
