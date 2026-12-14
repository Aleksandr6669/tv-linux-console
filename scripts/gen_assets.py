#!/usr/bin/env python3
"""Generate clean terminal-themed Android TV icon (512x512) and Leanback banner (320x180)."""
import os
import struct
import zlib

OUT_DIR = os.path.join(os.path.dirname(__file__), "..", "res", "drawable")
os.makedirs(OUT_DIR, exist_ok=True)


def write_png(path, width, height, pixels):
    def chunk(tag, data):
        return struct.pack("!I", len(data)) + tag + data + struct.pack("!I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    raw = bytearray()
    for y in range(height):
        raw.append(0)
        raw.extend(pixels[y * width * 4 : (y + 1) * width * 4])

    ihdr = struct.pack("!IIBBBBB", width, height, 8, 6, 0, 0, 0)
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw), 9)) + chunk(b"IEND", b"")
    with open(path, "wb") as f:
        f.write(png)


def make_canvas(w, h, bg_top, bg_bot):
    buf = bytearray(w * h * 4)
    for y in range(h):
        t = y / max(1, h - 1)
        r = int(bg_top[0] * (1 - t) + bg_bot[0] * t)
        g = int(bg_top[1] * (1 - t) + bg_bot[1] * t)
        b = int(bg_top[2] * (1 - t) + bg_bot[2] * t)
        for x in range(w):
            idx = (y * w + x) * 4
            buf[idx] = r
            buf[idx + 1] = g
            buf[idx + 2] = b
            buf[idx + 3] = 255
    return buf


def fill_rect(buf, w, h, x0, y0, x1, y1, color):
    for y in range(max(0, y0), min(h, y1)):
        for x in range(max(0, x0), min(w, x1)):
            idx = (y * w + x) * 4
            buf[idx : idx + 4] = bytes(color)


def draw_chevron(buf, w, h, cx, cy, size, thick, color):
    for i in range(size):
        # Upper diagonal: (cx + i, cy - size + i)
        fill_rect(buf, w, h, cx + i - thick // 2, cy - size + i - thick // 2, cx + i + thick // 2, cy - size + i + thick // 2, color)
        # Lower diagonal: (cx + i, cy + size - i)
        fill_rect(buf, w, h, cx + i - thick // 2, cy + size - i - thick // 2, cx + i + thick // 2, cy + size - i + thick // 2, color)


def draw_icon():
    w, h = 512, 512
    buf = make_canvas(w, h, (14, 20, 34), (8, 11, 18))
    # Subtle inner border
    border = (45, 98, 214, 255)
    fill_rect(buf, w, h, 36, 36, w - 36, 48, border)
    fill_rect(buf, w, h, 36, h - 48, w - 36, h - 36, border)
    fill_rect(buf, w, h, 36, 36, 48, h - 36, border)
    fill_rect(buf, w, h, w - 48, 36, w - 36, h - 36, border)
    # Prompt chevron ">_"
    draw_chevron(buf, w, h, 115, 256, 95, 26, (59, 130, 246, 255))
    fill_rect(buf, w, h, 245, 326, 385, 356, (34, 197, 94, 255))
    write_png(os.path.join(OUT_DIR, "ic_launcher.png"), w, h, buf)


# 5x7 bitmap font for TV banner text "TV LINUX"
FONT = {
    "T": ["11111", "00100", "00100", "00100", "00100", "00100", "00100"],
    "V": ["10001", "10001", "10001", "10001", "10001", "01010", "00100"],
    "L": ["10000", "10000", "10000", "10000", "10000", "10000", "11111"],
    "I": ["11111", "00100", "00100", "00100", "00100", "00100", "11111"],
    "N": ["10001", "11001", "10101", "10011", "10001", "10001", "10001"],
    "U": ["10001", "10001", "10001", "10001", "10001", "10001", "01110"],
    "X": ["10001", "10001", "01010", "00100", "01010", "10001", "10001"],
    " ": ["00000", "00000", "00000", "00000", "00000", "00000", "00000"],
}


def draw_text(buf, w, h, text, x0, y0, scale, color):
    x = x0
    for ch in text:
        glyph = FONT.get(ch, FONT[" "])
        for row_i, row in enumerate(glyph):
            for col_i, bit in enumerate(row):
                if bit == "1":
                    fill_rect(buf, w, h, x + col_i * scale, y0 + row_i * scale, x + (col_i + 1) * scale, y0 + (row_i + 1) * scale, color)
        x += 6 * scale


def draw_banner():
    w, h = 320, 180
    buf = make_canvas(w, h, (16, 24, 42), (9, 12, 19))
    # Left accent bar
    fill_rect(buf, w, h, 0, 0, 8, h, (59, 130, 246, 255))
    # Prompt symbol ">_"
    draw_chevron(buf, w, h, 30, 90, 24, 8, (59, 130, 246, 255))
    fill_rect(buf, w, h, 64, 108, 92, 117, (34, 197, 94, 255))
    # Title "TV LINUX"
    draw_text(buf, w, h, "TV LINUX", 112, 72, 4, (230, 237, 243, 255))
    write_png(os.path.join(OUT_DIR, "tv_banner.png"), w, h, buf)


if __name__ == "__main__":
    draw_icon()
    draw_banner()
    print("Generated ic_launcher.png and tv_banner.png")
