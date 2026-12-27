// A tile of the picture as JPEG, for photos, of which pack() in picture.c makes too much. Only what differs
// between tiles goes out: the scan, always for 64x64 pixels, as quality 80 with the tables of the standard (ITU T.81,
// K.1 to K.3) and half the colors from left to right (4:2:2). web/src/lib/tiles.js has the head with the same tables and puts many tiles into one JPEG,
// one below the other: with half the colors from top to bottom, too, a browser would mix those of two tiles.
#include <stdint.h>
#include <string.h>

#define TILE 64

static const uint8_t zigzag[64] = {
	0, 1, 8, 16, 9, 2, 3, 10, 17, 24, 32, 25, 18, 11, 4, 5, 12, 19, 26, 33, 40, 48, 41, 34, 27, 20, 13, 6, 7, 14, 21, 28,
	35, 42, 49, 56, 57, 50, 43, 36, 29, 22, 15, 23, 30, 37, 44, 51, 58, 59, 52, 45, 38, 31, 39, 46, 53, 60, 61, 54, 47, 55, 62, 63};

// the steps of brightness and color for quality 80, in the order of zigzag
static const uint8_t steps[2][64] = {
	{6, 4, 5, 6, 5, 4, 6, 6, 5, 6, 7, 7, 6, 8, 10, 16, 10, 10, 9, 9, 10, 20, 14, 15, 12, 16, 23, 20, 24, 24, 23, 20,
		22, 22, 26, 29, 37, 31, 26, 27, 35, 28, 22, 22, 32, 44, 32, 35, 38, 39, 41, 42, 41, 25, 31, 45, 48, 45, 40, 48, 37, 40, 41, 40},
	{7, 7, 7, 10, 8, 10, 19, 10, 10, 19, 40, 26, 22, 26, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40,
		40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40, 40}};

// how many codes there are of 1 to 16 bits, and what they stand for: brightness DC, AC, color DC, AC
static const uint8_t counts[4][16] = {
	{0, 1, 5, 1, 1, 1, 1, 1, 1}, {0, 2, 1, 3, 3, 2, 4, 3, 5, 5, 4, 4, 0, 0, 1, 125},
	{0, 3, 1, 1, 1, 1, 1, 1, 1, 1, 1}, {0, 2, 1, 2, 4, 4, 3, 4, 7, 5, 4, 4, 0, 1, 2, 119}};
static const uint8_t meaning[4][162] = {
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
	{0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12, 0x21, 0x31, 0x41, 0x06, 0x13, 0x51, 0x61, 0x07, 0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08, 0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0,
		0x24, 0x33, 0x62, 0x72, 0x82, 0x09, 0x0a, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48, 0x49,
		0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59, 0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79, 0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
		0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6, 0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5,
		0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2, 0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xf1, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8, 0xf9, 0xfa},
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
	{0x00, 0x01, 0x02, 0x03, 0x11, 0x04, 0x05, 0x21, 0x31, 0x06, 0x12, 0x41, 0x51, 0x07, 0x61, 0x71, 0x13, 0x22, 0x32, 0x81, 0x08, 0x14, 0x42, 0x91, 0xa1, 0xb1, 0xc1, 0x09, 0x23, 0x33, 0x52, 0xf0,
		0x15, 0x62, 0x72, 0xd1, 0x0a, 0x16, 0x24, 0x34, 0xe1, 0x25, 0xf1, 0x17, 0x18, 0x19, 0x1a, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48,
		0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59, 0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79, 0x7a, 0x82, 0x83, 0x84, 0x85, 0x86, 0x87,
		0x88, 0x89, 0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3, 0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6, 0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3,
		0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe2, 0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xf2, 0xf3, 0xf4, 0xf5, 0xf6, 0xf7, 0xf8, 0xf9, 0xfa}};

static uint16_t code[4][256]; // for each meaning, and how many bits it has
static uint8_t length[4][256];
static float scale[2][64]; // of what dct() returns

static void tables(void) {
	static const float s[8] = {1, 1.387039845f, 1.306562965f, 1.175875602f, 1, 0.785694958f, 0.541196100f, 0.275899379f};
	for (int t = 0; t < 4; t++)
		for (int bits = 1, c = 0, k = 0; bits <= 16; bits++, c <<= 1)
			for (int i = 0; i < counts[t][bits - 1]; i++, k++)
				code[t][meaning[t][k]] = c++, length[t][meaning[t][k]] = bits;
	for (int t = 0; t < 2; t++)
		for (int i = 0; i < 64; i++)
			scale[t][zigzag[i]] = 1 / (8 * s[zigzag[i] / 8] * s[zigzag[i] % 8] * steps[t][i]);
}

// dct is that of Arai, Agui and Nakajima for all columns at once, twice, with the rows as columns in between.
__attribute__((optimize("O3"))) static void dct(float *restrict d) {
	for (int pass = 0; pass < 2; pass++) {
		float t[64];
		for (int i = 0; i < 8; i++) {
			float a0 = d[i] + d[i + 56], a7 = d[i] - d[i + 56], a1 = d[i + 8] + d[i + 48], a6 = d[i + 8] - d[i + 48];
			float a2 = d[i + 16] + d[i + 40], a5 = d[i + 16] - d[i + 40], a3 = d[i + 24] + d[i + 32], a4 = d[i + 24] - d[i + 32];
			float b0 = a0 + a3, b3 = a0 - a3, b1 = a1 + a2, b2 = a1 - a2, z1 = (b2 + b3) * 0.707106781f;
			t[i] = b0 + b1, t[i + 32] = b0 - b1, t[i + 16] = b3 + z1, t[i + 48] = b3 - z1;
			b0 = a4 + a5, b1 = a5 + a6, b2 = a6 + a7;
			float z5 = (b0 - b2) * 0.382683433f, z2 = 0.541196100f * b0 + z5, z4 = 1.306562965f * b2 + z5, z3 = b1 * 0.707106781f;
			float z11 = a7 + z3, z13 = a7 - z3;
			t[i + 40] = z13 + z2, t[i + 24] = z13 - z2, t[i + 8] = z11 + z4, t[i + 56] = z11 - z4;
		}
		for (int i = 0; i < 64; i++)
			d[i] = t[i % 8 * 8 + i / 8];
	}
}

struct bits {
	uint8_t *o;
	uint64_t all;
	int n;
};

static void put(struct bits *b, uint32_t v, int n) {
	b->all = b->all << n | v, b->n += n;
	while (b->n >= 8) {
		uint8_t c = b->all >> (b->n -= 8);
		*b->o++ = c;
		if (c == 0xff)
			*b->o++ = 0; // else it would be a marker
	}
}

// number writes v (not 0) after its code; zeros: how many were before it.
static void number(struct bits *b, int table, int zeros, int v) {
	int n = 32 - __builtin_clz(v < 0 ? -v : v), what = zeros << 4 | n;
	put(b, code[table][what] << n | ((v < 0 ? v - 1 : v) & ((1 << n) - 1)), length[table][what] + n);
}

// block writes 8x8 values from p on; dc is the mean of the one before.
__attribute__((optimize("O3"))) static void block(struct bits *b, const float *p, int stride, int color, int *dc) {
	float d[64];
	int16_t q[64];
	for (int y = 0; y < 8; y++)
		memcpy(d + y * 8, p + y * stride, 8 * sizeof *d);
	dct(d);
	for (int i = 0; i < 64; i++)
		q[i] = (int)(d[i] * scale[color][i] + 16384.5f) - 16384;
	int step = q[0] - *dc, zeros = 0;
	*dc = q[0];
	if (step)
		number(b, color * 2, 0, step);
	else
		put(b, code[color * 2][0], length[color * 2][0]);
	for (int i = 1; i < 64; i++) {
		int v = q[zigzag[i]];
		if (!v) {
			zeros++;
			continue;
		}
		for (; zeros > 15; zeros -= 16)
			put(b, code[color * 2 + 1][0xf0], length[color * 2 + 1][0xf0]);
		number(b, color * 2 + 1, zeros, v);
		zeros = 0;
	}
	if (zeros)
		put(b, code[color * 2 + 1][0], length[color * 2 + 1][0]);
}

// jpeg writes w times h pixels (at most 64x64, the last ones go on to the edge) to o, which has room for 32 kB,
// and returns the end.
__attribute__((optimize("O3"))) uint8_t *jpeg(const uint32_t *p, int w, int h, int stride, uint8_t *o) {
	static float light[TILE * TILE], full[2][TILE * TILE], half[2][TILE * TILE / 2];
	struct bits b = {o};
	int dc[3] = {0};
	if (!length[0][0])
		tables();
	for (int y = 0; y < TILE; y++) {
		uint32_t line[TILE];
		memcpy(line, p + (y < h ? y : h - 1) * stride, w * 4);
		for (int x = w; x < TILE; x++)
			line[x] = line[w - 1];
		for (int x = 0; x < TILE; x++) {
			float red = (int)(line[x] >> 16 & 255), green = (int)(line[x] >> 8 & 255), blue = (int)(line[x] & 255);
			light[y * TILE + x] = 0.299f * red + 0.587f * green + 0.114f * blue - 128;
			full[0][y * TILE + x] = -0.168735892f * red - 0.331264108f * green + 0.5f * blue;
			full[1][y * TILE + x] = 0.5f * red - 0.418687589f * green - 0.081312411f * blue;
		}
	}
	for (int c = 0; c < 2; c++)
		for (int i = 0; i < TILE * TILE / 2; i++)
			half[c][i] = (full[c][2 * i] + full[c][2 * i + 1]) / 2;
	for (int y = 0; y < TILE; y += 8)
		for (int x = 0; x < TILE; x += 16) {
			for (int i = 0; i < 16; i += 8)
				block(&b, light + y * TILE + x + i, TILE, 0, &dc[0]);
			for (int c = 0; c < 2; c++)
				block(&b, half[c] + y * TILE / 2 + x / 2, TILE / 2, 1, &dc[1 + c]);
		}
	if (b.n)
		put(&b, 0xff >> b.n, 8 - b.n);
	return b.o;
}
