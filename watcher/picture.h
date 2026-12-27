#include <stddef.h>
#include <stdint.h>

struct frame { // S: then rows times: uint16_t row, uint32_t cells[cols] (Unicode, the VGA colors in the top byte)
	uint8_t type, tty, graphics, rows; // P: tile x, y of a picture of cols x lines, then uint32_t size and pack(); rows 0: it is complete. J: the same with jpeg()
	uint16_t cols, lines, x, y; // E: why there is no picture, cols bytes of text
};

struct packed { // a buffer that only the driver can read, for egl.c
	uint32_t w, h, format, planes, pitch[4], offset[4];
	uint64_t modifier;
};

int send_all(int s, const uint8_t *b, size_t n);
int send_picture(int s, int all);
uint8_t *jpeg(const uint32_t *p, int w, int h, int stride, uint8_t *o);
extern int still;
int open_input(void);
void close_input(void);
void close_egl(void);
void input(int what, uint16_t a, uint16_t b);
void monitor(void);
