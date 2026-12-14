#!/usr/bin/env python3
"""
Generalized VA39 & faccessat2 patch for the Linux ARM64 Antigravity CLI (agy)
binary on Android ARM64 kernels exposing a 39-bit userspace virtual address space.
"""
import shutil
import struct
import sys
from pathlib import Path


def main() -> int:
    if len(sys.argv) < 2:
        print("Usage: patch_agy_va39.py <input_binary> [output_binary]", file=sys.stderr)
        return 2

    src = Path(sys.argv[1])
    dst = Path(sys.argv[2]) if len(sys.argv) > 2 else Path(str(src) + ".va39")
    if not src.exists():
        print(f"Input binary does not exist: {src}", file=sys.stderr)
        return 1

    shutil.copyfile(src, dst)
    data = bytearray(dst.read_bytes())

    def get(off: int) -> int:
        return struct.unpack_from("<I", data, off)[0]

    def put(off: int, word: int) -> None:
        struct.pack_into("<I", data, off, word)

    lo, hi = 0, len(data)
    if data[:4] == b"\x7fELF":
        e_shoff = struct.unpack_from("<Q", data, 40)[0]
        e_shentsize = struct.unpack_from("<H", data, 58)[0]
        e_shnum = struct.unpack_from("<H", data, 60)[0]
        e_shstrndx = struct.unpack_from("<H", data, 62)[0]
        if e_shoff and e_shnum and e_shstrndx < e_shnum:
            shstr_base = e_shoff + e_shstrndx * e_shentsize
            shstr_off = struct.unpack_from("<Q", data, shstr_base + 24)[0]
            for i in range(e_shnum):
                base = e_shoff + i * e_shentsize
                sh_name = struct.unpack_from("<I", data, base)[0]
                sh_offset = struct.unpack_from("<Q", data, base + 24)[0]
                sh_size = struct.unpack_from("<Q", data, base + 32)[0]
                nend = data.find(b"\x00", shstr_off + sh_name)
                if nend != -1:
                    name = data[shstr_off + sh_name : nend].decode("utf-8", errors="replace")
                    if name == "google_malloc":
                        lo, hi = sh_offset, sh_offset + sh_size
                        break

    ubfx_count = 0
    lsl_count = 0
    for off in range(lo, hi, 4):
        w = get(off)
        if (w & 0x7F800000) == 0x53000000:
            immr = (w >> 16) & 0x3F
            imms = (w >> 10) & 0x3F
            if immr == 42 and imms == 44:
                put(off, (w & ~((0x3F << 16) | (0x3F << 10))) | (35 << 16) | (37 << 10))
                ubfx_count += 1
            elif immr == 22 and imms == 21:
                put(off, (w & ~((0x3F << 16) | (0x3F << 10))) | (29 << 16) | (28 << 10))
                lsl_count += 1

    mask_count = 0
    for off in range(lo, hi - 4, 4):
        if get(off) == 0x92D3800A and get(off + 4) == 0xF2E0000A:
            put(off, 0x9280000A)
            put(off + 4, 0xD35DFD4A)
            mask_count += 1

    mmap_count = 0
    for off in range(lo, hi, 4):
        if get(off) == 0xF2E00029:
            put(off, 0xD3596129)
            mmap_count += 1

    word_rewrites = {
        0xD2C20009: 0xD2C00409,
        0xD2C2000A: 0xD2C0040A,
        0xF2C20008: 0xF2DFF408,
        0xF2C20009: 0xF2DFF409,
        0xD2C10009: 0xD2C00209,
        0xD2C1000A: 0xD2C0020A,
        0xF2C38008: 0xF2DFF708,
        0xF2C38009: 0xF2DFF709,
        0x92560A6C: 0x925D0A6C,
        0x92560A6A: 0x925D0A6A,
        0xD2C3000D: 0xD2C0060D,
        0xD2C3000C: 0xD2C0060C,
        0xD2C08008: 0xD2C00108,
    }
    tag_count = 0
    for off in range(lo, hi, 4):
        w = get(off)
        if w in word_rewrites:
            put(off, word_rewrites[w])
            tag_count += 1

    faccessat2_count = 0
    for off in range(0, len(data) - 12, 4):
        if (
            get(off) == 0xAA1F03E5
            and get(off + 4) == 0xAA1F03E6
            and get(off + 8) == 0xD28036E0
            and (get(off + 12) & 0xFC000000) == 0x94000000
        ):
            put(off + 8, 0xD2800600)
            faccessat2_count += 1

    total = ubfx_count + lsl_count + mask_count + mmap_count + tag_count + faccessat2_count
    print(f"    VA39 patch counts: ubfx={ubfx_count} lsl={lsl_count} mask={mask_count} mmap={mmap_count} tags={tag_count} faccessat2={faccessat2_count}")
    if total == 0:
        return 1

    dst.write_bytes(data)
    dst.chmod(0o755)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
