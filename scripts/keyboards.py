#!/usr/bin/env python3
# Writes web/src/lib/keyboards.js: what each key types in the layouts of keymaps.js, for the button Paste.
# Needs libxkbcommon0 and xkb-data. Run it from the root of the repo.
import ctypes, json, re

x = ctypes.CDLL('libxkbcommon.so.0')
for name in 'xkb_context_new', 'xkb_keymap_new_from_names':
    getattr(x, name).restype = ctypes.c_void_p
names = re.findall(r"(\w+): '", open('web/src/lib/keymaps.js').read())
keys = [41, *range(2, 14), *range(16, 28), *range(30, 41), 43, 86, *range(44, 54), 89, 57]  # as Linux numbers them
SHIFT, ALTGR = 1, 128
# a dead key is written as its combining character
dead = {0xfe50: 0x300, 0xfe51: 0x301, 0xfe52: 0x302, 0xfe53: 0x303, 0xfe57: 0x308, 0xfe58: 0x30a, 0xfe59: 0x30b, 0xfe5a: 0x30c, 0xfe5b: 0x327, 0xfe5c: 0x328}


class Names(ctypes.Structure):
    _fields_ = [(n, ctypes.c_char_p) for n in ('rules', 'model', 'layout', 'variant', 'options')]


def symbol(keymap, key, level):
    syms = ctypes.POINTER(ctypes.c_uint32)()
    if x.xkb_keymap_key_get_syms_by_level(keymap, key + 8, 0, level, ctypes.byref(syms)) != 1:
        return 0
    return syms[0]


def layout(name):
    keymap = ctypes.c_void_p(x.xkb_keymap_new_from_names(context, ctypes.byref(Names(b'evdev', b'pc105', name.encode(), b'', b'')), 0))
    altgr = symbol(keymap, 100, 0) == 0xfe03
    rows = [[' '] * len(keys) for _ in range(4)]
    for at, key in enumerate(keys):
        for level in range(x.xkb_keymap_num_levels_for_key(keymap, key + 8, 0)):
            masks = (ctypes.c_uint32 * 16)()
            count = x.xkb_keymap_key_get_mods_for_level(keymap, key + 8, 0, level, masks, 16)
            sym = symbol(keymap, key, level)
            code = dead.get(sym) or x.xkb_keysym_to_utf32(sym)
            for row, mask in enumerate((0, SHIFT, ALTGR, SHIFT | ALTGR)):
                if mask in masks[:count] and (altgr or row < 2) and code > 32 and code != 127:
                    rows[row][at] = chr(code)
    return [''.join(r).rstrip() for r in rows]


def escape(text):
    return ''.join(f'\\u{ord(c):04x}' if 0x300 <= ord(c) < 0x370 or 0x80 <= ord(c) < 0xa1 or ord(c) == 0xad else c for c in text)


context = ctypes.c_void_p(x.xkb_context_new(0))
with open('web/src/lib/keyboards.js', 'w') as f:
    print('// Made by scripts/keyboards.py from xkb-data: for each layout what the keys type alone, with Shift, AltGr and both.', file=f)
    print('// A combining character is a dead key, a space is nothing to type.', file=f)
    print(f'export const keys = {keys};', file=f)
    print('export const keyboards = {', file=f)
    for n in names:
        print(f'\t{n}: {escape(json.dumps(layout(n), ensure_ascii=False))},', file=f)
    print('};', file=f)
