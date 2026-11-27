#!/usr/bin/env python3
"""xwd2png.py IN.xwd OUT.png: an X window dump (xwd -root, ZPixmap, 24 or
32 bits per pixel, the VMs' Xvfb) as a PNG, standard library only: the
first-time-user gate's screenshots where ImageMagick is not installed."""

import struct
import sys
import zlib


def convert(data):
    header = struct.unpack(">25I", data[:100])
    size, version, form, depth, width, height = header[0], header[1], header[2], header[3], header[4], header[5]
    byte_order, bits_per_pixel, line_bytes = header[7], header[11], header[12]
    red_mask, green_mask, blue_mask = header[14], header[15], header[16]
    colours = header[19]
    if version != 7 or form != 2 or bits_per_pixel not in (24, 32):
        raise ValueError(f"unsupported xwd: version {version}, format {form}, {bits_per_pixel} bits per pixel")
    offset = size + colours * 12
    step = bits_per_pixel // 8

    def shift(mask):
        n = 0
        while mask and not mask & 1:
            mask >>= 1
            n += 1
        return n
    rs, gs, bs = shift(red_mask), shift(green_mask), shift(blue_mask)
    order = "<" if byte_order == 0 else ">"
    rows = []
    for y in range(height):
        line = data[offset + y * line_bytes: offset + y * line_bytes + width * step]
        out = bytearray(b"\x00")
        for x in range(width):
            chunk = line[x * step:(x + 1) * step]
            value = int.from_bytes(chunk, "little" if order == "<" else "big")
            out += bytes(((value & red_mask) >> rs, (value & green_mask) >> gs, (value & blue_mask) >> bs))
        rows.append(bytes(out))

    def chunk(kind, body):
        return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body) & 0xFFFFFFFF)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(b"".join(rows), 6)) + chunk(b"IEND", b""))


if __name__ == "__main__":
    with open(sys.argv[1], "rb") as source:
        png = convert(source.read())
    with open(sys.argv[2], "wb") as target:
        target.write(png)
